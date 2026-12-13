package cache

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	indexName     = "idx:semantic_cache"
	keyPrefix     = "cache:"
	vectorDims    = 384
)

/*
LookupResult holds the matched cached response and its cosine similarity score.
*/
type LookupResult struct {
	Hit        bool
	Response   string
	Similarity float64
}

/*
SemanticCache manages HNSW vector similarity lookups and upserts in Redis Stack.
*/
type SemanticCache struct {
	client     *redis.Client
	threshold  float64
	ttl        time.Duration
}

/*
NewSemanticCache constructs a SemanticCache backed by the given Redis Stack client.

Inputs:
  - client: Connected go-redis Client pointing to Redis Stack.
  - threshold: Minimum cosine similarity in [0, 1] required for a cache hit.
  - ttlSeconds: Expiration duration in seconds for cached entries.

Outputs:
  - *SemanticCache: Initialized semantic cache instance.
*/
func NewSemanticCache(client *redis.Client, threshold float64, ttlSeconds int) *SemanticCache {
	return &SemanticCache{
		client:    client,
		threshold: threshold,
		ttl:       time.Duration(ttlSeconds) * time.Second,
	}
}

/*
EnsureIndex creates the RediSearch HNSW vector index if it does not already exist.

Inputs:
  - ctx: Context for cancellation and deadlines.

Outputs:
  - error: Non-nil if index creation fails for a reason other than already existing.
*/
func (c *SemanticCache) EnsureIndex(ctx context.Context) error {
	err := c.client.Do(
		ctx,
		"FT.CREATE", indexName,
		"ON", "HASH",
		"PREFIX", "1", keyPrefix,
		"SCHEMA",
		"tenant_id", "TAG",
		"model", "TAG",
		"response", "TEXT", "NOINDEX",
		"vector", "VECTOR", "HNSW", "6",
		"TYPE", "FLOAT32",
		"DIM", strconv.Itoa(vectorDims),
		"DISTANCE_METRIC", "COSINE",
	).Err()
	if err != nil && strings.Contains(err.Error(), "Index already exists") {
		return nil
	}
	return err
}

/*
Search queries the Redis HNSW index for the nearest cached response scoped by tenant and model.

Inputs:
  - ctx: Context for cancellation and deadlines.
  - tenantID: Tenant identifier used to isolate cache entries.
  - model: LLM model identifier.
  - vector: 384-dimensional float32 embedding of the prompt.

Outputs:
  - LookupResult: Match status, cached JSON response body, and similarity score.
  - error: Non-nil if the Redis search command fails.
*/
func (c *SemanticCache) Search(ctx context.Context, tenantID, model string, vector []float32) (LookupResult, error) {
	query := fmt.Sprintf(
		"(@tenant_id:{%s} @model:{%s})=>[KNN 1 @vector $vec AS score]",
		escapeTag(tenantID),
		escapeTag(model),
	)
	vecBytes := encodeFloat32Vector(vector)

	raw, err := c.client.Do(
		ctx,
		"FT.SEARCH", indexName,
		query,
		"PARAMS", "2", "vec", vecBytes,
		"RETURN", "2", "response", "score",
		"SORTBY", "score", "ASC",
		"DIALECT", "2",
	).Result()
	if err != nil {
		return LookupResult{}, fmt.Errorf("ft.search failed: %w", err)
	}

	return c.parseSearchResult(raw)
}

/*
Store upserts a prompt embedding and raw JSON response into Redis Stack with TTL.

Inputs:
  - ctx: Context for cancellation and deadlines.
  - tenantID: Tenant identifier owning the cached entry.
  - model: LLM model identifier.
  - vector: 384-dimensional float32 embedding of the prompt.
  - response: Raw OpenAI-compatible JSON response payload.

Outputs:
  - error: Non-nil if the Redis HSET or EXPIRE command fails.
*/
func (c *SemanticCache) Store(ctx context.Context, tenantID, model string, vector []float32, response string) error {
	key := keyPrefix + tenantID + ":" + uuid.NewString()
	vecBytes := encodeFloat32Vector(vector)

	pipe := c.client.Pipeline()
	pipe.HSet(ctx, key, map[string]any{
		"tenant_id": tenantID,
		"model":     model,
		"response":  response,
		"vector":    vecBytes,
	})
	pipe.Expire(ctx, key, c.ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return fmt.Errorf("cache store failed: %w", err)
	}
	return nil
}

func (c *SemanticCache) parseSearchResult(raw any) (LookupResult, error) {
	if resp3Map, ok := raw.(map[any]any); ok {
		return c.parseRESP3Map(resp3Map)
	}

	slice, ok := raw.([]any)
	if !ok || len(slice) < 3 {
		return LookupResult{Hit: false}, nil
	}

	fieldsRaw, ok := slice[2].([]any)
	if !ok {
		return LookupResult{Hit: false}, nil
	}

	var response string
	var scoreStr string
	for i := 0; i+1 < len(fieldsRaw); i += 2 {
		k, _ := fieldsRaw[i].(string)
		v, _ := fieldsRaw[i+1].(string)
		switch k {
		case "response":
			response = v
		case "score":
			scoreStr = v
		}
	}

	return c.evaluateMatch(response, scoreStr)
}

func (c *SemanticCache) parseRESP3Map(m map[any]any) (LookupResult, error) {
	resultsRaw, ok := m["results"].([]any)
	if !ok || len(resultsRaw) == 0 {
		return LookupResult{Hit: false}, nil
	}
	first, ok := resultsRaw[0].(map[any]any)
	if !ok {
		return LookupResult{Hit: false}, nil
	}
	attrs, ok := first["extra_attributes"].(map[any]any)
	if !ok {
		return LookupResult{Hit: false}, nil
	}
	response, _ := attrs["response"].(string)
	scoreStr, _ := attrs["score"].(string)
	return c.evaluateMatch(response, scoreStr)
}

func (c *SemanticCache) evaluateMatch(response, scoreStr string) (LookupResult, error) {
	if response == "" || scoreStr == "" {
		return LookupResult{Hit: false}, nil
	}

	distance, err := strconv.ParseFloat(scoreStr, 64)
	if err != nil {
		return LookupResult{}, fmt.Errorf("invalid score %q: %w", scoreStr, err)
	}

	similarity := 1.0 - distance
	if similarity >= c.threshold {
		return LookupResult{
			Hit:        true,
			Response:   response,
			Similarity: similarity,
		}, nil
	}

	return LookupResult{
		Hit:        false,
		Similarity: similarity,
	}, nil
}

func encodeFloat32Vector(vec []float32) []byte {
	buf := make([]byte, len(vec)*4)
	for i, v := range vec {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	return buf
}

func escapeTag(val string) string {
	replacer := strings.NewReplacer(
		"-", `\-`,
		".", `\.`,
		"/", `\/`,
		":", `\:`,
		"@", `\@`,
		" ", `\ `,
	)
	return replacer.Replace(val)
}
