package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Prasad7007/aegisllm/services/gateway/internal/auth"
	"github.com/gin-gonic/gin"
)

type fakeTenantRepo struct {
	tenants map[string]auth.Tenant
	calls   int
}

func (f *fakeTenantRepo) FindByAPIKeyHash(_ context.Context, keyHash string) (auth.Tenant, error) {
	f.calls++
	t, ok := f.tenants[keyHash]
	if !ok {
		return auth.Tenant{}, auth.ErrInvalidAPIKey
	}
	return t, nil
}

func TestRequireAuthAndLRUCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	activeKey := "aegis_test_active"
	disabledKey := "aegis_test_disabled"

	repo := &fakeTenantRepo{
		tenants: map[string]auth.Tenant{
			auth.HashAPIKey(activeKey): {
				ID:       "tenant-1",
				Name:     "acme",
				RPMLimit: 60,
				TPMLimit: 10000,
				Enabled:  true,
			},
			auth.HashAPIKey(disabledKey): {
				ID:       "tenant-2",
				Name:     "disabled-org",
				RPMLimit: 10,
				TPMLimit: 1000,
				Enabled:  false,
			},
		},
	}

	authenticator := auth.NewAuthenticator(repo, 128, time.Minute)
	router := gin.New()
	router.Use(RequireAuth(authenticator))
	router.GET("/test", func(c *gin.Context) {
		tenant, ok := TenantFromContext(c)
		if !ok {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.String(http.StatusOK, tenant.ID)
	})

	reqMissing := httptest.NewRequest(http.MethodGet, "/test", nil)
	recMissing := httptest.NewRecorder()
	router.ServeHTTP(recMissing, reqMissing)
	if recMissing.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing header, got %d", recMissing.Code)
	}

	reqBad := httptest.NewRequest(http.MethodGet, "/test", nil)
	reqBad.Header.Set("Authorization", "Bearer wrong-key")
	recBad := httptest.NewRecorder()
	router.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid key, got %d", recBad.Code)
	}

	reqDisabled := httptest.NewRequest(http.MethodGet, "/test", nil)
	reqDisabled.Header.Set("Authorization", "Bearer "+disabledKey)
	recDisabled := httptest.NewRecorder()
	router.ServeHTTP(recDisabled, reqDisabled)
	if recDisabled.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for disabled tenant, got %d", recDisabled.Code)
	}

	for i := 0; i < 3; i++ {
		reqValid := httptest.NewRequest(http.MethodGet, "/test", nil)
		reqValid.Header.Set("Authorization", "Bearer "+activeKey)
		recValid := httptest.NewRecorder()
		router.ServeHTTP(recValid, reqValid)
		if recValid.Code != http.StatusOK || recValid.Body.String() != "tenant-1" {
			t.Fatalf("expected 200 tenant-1, got %d %q", recValid.Code, recValid.Body.String())
		}
	}

	if repo.calls != 3 {
		t.Fatalf("expected 3 repo calls (bad, disabled, and 1 cached active), got %d", repo.calls)
	}
}
