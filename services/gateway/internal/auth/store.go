package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/hashicorp/golang-lru/v2/expirable"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInvalidAPIKey  = errors.New("invalid api key")
	ErrTenantDisabled = errors.New("tenant account is disabled")
)

/*
Tenant represents an authenticated multi-tenant API consumer and its quota limits.
*/
type Tenant struct {
	ID       string
	Name     string
	RPMLimit int
	TPMLimit int
	Enabled  bool
}

/*
TenantRepository defines the persistence contract for looking up tenants by hashed API key.
*/
type TenantRepository interface {
	FindByAPIKeyHash(ctx context.Context, keyHash string) (Tenant, error)
}

/*
PostgresTenantRepo implements TenantRepository backed by a pgxpool.Pool.
*/
type PostgresTenantRepo struct {
	pool *pgxpool.Pool
}

/*
NewPostgresTenantRepo constructs a PostgresTenantRepo using the provided pgx connection pool.

Inputs:
  - pool: Initialized PostgreSQL pgxpool.Pool.

Outputs:
  - *PostgresTenantRepo: Repository instance ready for queries.
*/
func NewPostgresTenantRepo(pool *pgxpool.Pool) *PostgresTenantRepo {
	return &PostgresTenantRepo{pool: pool}
}

/*
FindByAPIKeyHash fetches a tenant record matching the SHA-256 hex digest of its API key.

Inputs:
  - ctx: Context for cancellation and query deadlines.
  - keyHash: Lowercase hex-encoded SHA-256 digest of the raw Bearer token.

Outputs:
  - Tenant: Hydrated tenant record.
  - error: ErrInvalidAPIKey if no row matches, or a wrapped database error.
*/
func (r *PostgresTenantRepo) FindByAPIKeyHash(ctx context.Context, keyHash string) (Tenant, error) {
	const query = `
		SELECT id::text, name, rpm_limit, tpm_limit, enabled
		FROM tenants
		WHERE api_key_hash = $1
		LIMIT 1
	`
	var t Tenant
	err := r.pool.QueryRow(ctx, query, keyHash).Scan(&t.ID, &t.Name, &t.RPMLimit, &t.TPMLimit, &t.Enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, ErrInvalidAPIKey
	}
	if err != nil {
		return Tenant{}, fmt.Errorf("query tenant by key hash: %w", err)
	}
	return t, nil
}

/*
Authenticator validates raw Bearer API keys using an in-memory expirable LRU cache
backed by a TenantRepository.
*/
type Authenticator struct {
	repo  TenantRepository
	cache *expirable.LRU[string, Tenant]
}

/*
NewAuthenticator constructs an Authenticator with an in-memory expirable LRU cache.

Inputs:
  - repo: Backing TenantRepository (e.g., PostgresTenantRepo).
  - cacheSize: Maximum number of tenant records retained in memory.
  - ttl: Time-to-live for cached tenant entries before re-validating against repo.

Outputs:
  - *Authenticator: Configured authenticator instance.
*/
func NewAuthenticator(repo TenantRepository, cacheSize int, ttl time.Duration) *Authenticator {
	if cacheSize <= 0 {
		cacheSize = 1024
	}
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	lru := expirable.NewLRU[string, Tenant](cacheSize, nil, ttl)
	return &Authenticator{
		repo:  repo,
		cache: lru,
	}
}

/*
Authenticate hashes the raw API key, checks the LRU cache, and falls back to the repository.

Inputs:
  - ctx: Context for cancellation and database deadlines.
  - rawKey: Plaintext Bearer token presented by the client.

Outputs:
  - Tenant: Authenticated and enabled tenant metadata.
  - error: ErrInvalidAPIKey, ErrTenantDisabled, or a repository error.
*/
func (a *Authenticator) Authenticate(ctx context.Context, rawKey string) (Tenant, error) {
	if rawKey == "" {
		return Tenant{}, ErrInvalidAPIKey
	}
	keyHash := HashAPIKey(rawKey)

	if cached, ok := a.cache.Get(keyHash); ok {
		if !cached.Enabled {
			return Tenant{}, ErrTenantDisabled
		}
		return cached, nil
	}

	tenant, err := a.repo.FindByAPIKeyHash(ctx, keyHash)
	if err != nil {
		return Tenant{}, err
	}

	a.cache.Add(keyHash, tenant)
	if !tenant.Enabled {
		return Tenant{}, ErrTenantDisabled
	}
	return tenant, nil
}

/*
HashAPIKey returns the lowercase hex-encoded SHA-256 digest of a raw API key.

Inputs:
  - rawKey: Plaintext API key string.

Outputs:
  - string: 64-character lowercase hexadecimal SHA-256 hash.
*/
func HashAPIKey(rawKey string) string {
	sum := sha256.Sum256([]byte(rawKey))
	return hex.EncodeToString(sum[:])
}
