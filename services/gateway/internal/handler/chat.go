package handler

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Prasad7007/aegisllm/services/gateway/internal/cache"
	"github.com/Prasad7007/aegisllm/services/gateway/internal/embedclient"
	"github.com/Prasad7007/aegisllm/services/gateway/internal/middleware"
	"github.com/Prasad7007/aegisllm/services/gateway/internal/models"
	"github.com/Prasad7007/aegisllm/services/gateway/internal/proxy"
	"github.com/gin-gonic/gin"
)

/*
ChatHandler handles OpenAI-compatible POST /v1/chat/completions requests.
*/
type ChatHandler struct {
	embedder       *embedclient.Client
	semanticCache  *cache.SemanticCache
	upstream       *proxy.UpstreamClient
	maxTemperature float64
	logger         *slog.Logger
}

/*
NewChatHandler constructs a ChatHandler with its required dependencies.

Inputs:
  - embedder: gRPC client for computing prompt embeddings.
  - semanticCache: Redis Stack HNSW vector cache.
  - upstream: HTTP proxy client for Groq/OpenAI-compatible upstream.
  - maxTemperature: Maximum request temperature eligible for semantic caching.
  - logger: Structured slog.Logger instance.

Outputs:
  - *ChatHandler: Initialized Gin request handler.
*/
func NewChatHandler(
	embedder *embedclient.Client,
	semanticCache *cache.SemanticCache,
	upstream *proxy.UpstreamClient,
	maxTemperature float64,
	logger *slog.Logger,
) *ChatHandler {
	return &ChatHandler{
		embedder:       embedder,
		semanticCache:  semanticCache,
		upstream:       upstream,
		maxTemperature: maxTemperature,
		logger:         logger,
	}
}

/*
HandleChatCompletions processes POST /v1/chat/completions for both streaming and non-streaming requests.

Inputs:
  - c: Gin request context containing the OpenAI-compatible JSON payload.

Outputs:
  - None (writes HTTP status, headers, and JSON or SSE response directly to c).
*/
func (h *ChatHandler) HandleChatCompletions(c *gin.Context) {
	start := time.Now()
	rawBody, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "failed to read request body"})
		return
	}

	var req models.ChatCompletionRequest
	if err := json.Unmarshal(rawBody, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request payload: " + err.Error()})
		return
	}

	tenantID := "default"
	if tenant, ok := middleware.TenantFromContext(c); ok {
		tenantID = tenant.ID
	}
	cacheEligible := req.EffectiveTemperature() <= h.maxTemperature
	var promptVector []float32

	if cacheEligible {
		prompt := req.NormalizedPrompt()
		if prompt != "" {
			vec, embedErr := h.embedder.Embed(c.Request.Context(), prompt)
			if embedErr != nil {
				h.logger.Warn("embedder failed, bypassing semantic cache", "error", embedErr)
			} else {
				promptVector = vec
				lookup, searchErr := h.semanticCache.Search(c.Request.Context(), tenantID, req.Model, promptVector)
				if searchErr != nil {
					h.logger.Warn("semantic cache search failed", "error", searchErr)
				} else if lookup.Hit {
					h.logger.Info("semantic cache hit",
						"tenant_id", tenantID,
						"model", req.Model,
						"similarity", lookup.Similarity,
						"latency_ms", time.Since(start).Milliseconds(),
					)
					c.Header("X-Cache", "HIT")
					c.Header("X-Cache-Similarity", fmt.Sprintf("%.4f", lookup.Similarity))
					if req.Stream {
						h.writeCachedSSE(c, lookup.Response)
						return
					}
					c.Data(http.StatusOK, "application/json", []byte(lookup.Response))
					return
				}
			}
		}
	}

	resp, err := h.upstream.ForwardChatCompletion(c.Request.Context(), rawBody)
	if err != nil {
		h.logger.Error("upstream request failed", "error", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "upstream provider error"})
		return
	}

	c.Header("X-Cache", "MISS")

	if req.Stream && resp.StatusCode == http.StatusOK {
		h.handleStreamingMiss(c, resp, tenantID, req.Model, promptVector, cacheEligible, start)
		return
	}

	bodyBytes, readErr := proxy.ReadAllAndClose(resp)
	if readErr != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "failed to read upstream response"})
		return
	}

	if resp.StatusCode == http.StatusOK && cacheEligible && len(promptVector) > 0 {
		if storeErr := h.semanticCache.Store(c.Request.Context(), tenantID, req.Model, promptVector, string(bodyBytes)); storeErr != nil {
			h.logger.Warn("failed to store semantic cache entry", "error", storeErr)
		}
	}

	h.logger.Info("proxied chat completion",
		"tenant_id", tenantID,
		"model", req.Model,
		"status", resp.StatusCode,
		"cache_hit", false,
		"latency_ms", time.Since(start).Milliseconds(),
	)
	c.Data(resp.StatusCode, "application/json", bodyBytes)
}

func (h *ChatHandler) handleStreamingMiss(
	c *gin.Context,
	resp *http.Response,
	tenantID string,
	model string,
	promptVector []float32,
	cacheEligible bool,
	start time.Time,
) {
	defer resp.Body.Close()
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Status(http.StatusOK)

	flusher, canFlush := c.Writer.(http.Flusher)
	reader := bufio.NewReader(resp.Body)
	var contentBuilder strings.Builder
	var lastChunkID string

	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			_, _ = c.Writer.Write([]byte(line))
			if canFlush {
				flusher.Flush()
			}
			if strings.HasPrefix(line, "data: ") {
				payload := strings.TrimSpace(strings.TrimPrefix(line, "data: "))
				if payload != "" && payload != "[DONE]" {
					var chunk struct {
						ID      string `json:"id"`
						Choices []struct {
							Delta struct {
								Content string `json:"content"`
							} `json:"delta"`
						} `json:"choices"`
					}
					if json.Unmarshal([]byte(payload), &chunk) == nil {
						if chunk.ID != "" {
							lastChunkID = chunk.ID
						}
						if len(chunk.Choices) > 0 {
							contentBuilder.WriteString(chunk.Choices[0].Delta.Content)
						}
					}
				}
			}
		}
		if err != nil {
			break
		}
	}

	if cacheEligible && len(promptVector) > 0 && contentBuilder.Len() > 0 {
		synthetic := map[string]any{
			"id":     lastChunkID,
			"object": "chat.completion",
			"model":  model,
			"choices": []map[string]any{
				{
					"index": 0,
					"message": map[string]any{
						"role":    "assistant",
						"content": contentBuilder.String(),
					},
					"finish_reason": "stop",
				},
			},
		}
		if encoded, err := json.Marshal(synthetic); err == nil {
			if storeErr := h.semanticCache.Store(c.Request.Context(), tenantID, model, promptVector, string(encoded)); storeErr != nil {
				h.logger.Warn("failed to store streamed semantic cache entry", "error", storeErr)
			}
		}
	}

	h.logger.Info("proxied streaming chat completion",
		"tenant_id", tenantID,
		"model", model,
		"cache_hit", false,
		"latency_ms", time.Since(start).Milliseconds(),
	)
}

func (h *ChatHandler) writeCachedSSE(c *gin.Context, cachedJSON string) {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Status(http.StatusOK)

	var parsed struct {
		ID      string `json:"id"`
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	content := ""
	if json.Unmarshal([]byte(cachedJSON), &parsed) == nil && len(parsed.Choices) > 0 {
		content = parsed.Choices[0].Message.Content
	}

	chunk := map[string]any{
		"id":     parsed.ID,
		"object": "chat.completion.chunk",
		"model":  parsed.Model,
		"choices": []map[string]any{
			{
				"index": 0,
				"delta": map[string]any{
					"role":    "assistant",
					"content": content,
				},
				"finish_reason": "stop",
			},
		},
	}
	encoded, _ := json.Marshal(chunk)
	_, _ = c.Writer.Write([]byte("data: " + string(encoded) + "\n\ndata: [DONE]\n\n"))
	if flusher, ok := c.Writer.(http.Flusher); ok {
		flusher.Flush()
	}
}
