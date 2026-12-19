package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Prasad7007/aegisllm/services/gateway/internal/auth"
	"github.com/gin-gonic/gin"
)

const tenantContextKey = "aegis_tenant"

/*
RequireAuth returns a Gin middleware that enforces Bearer API key authentication.

Inputs:
  - authenticator: Initialized auth.Authenticator for validating tenant keys.

Outputs:
  - gin.HandlerFunc: Middleware handler that populates tenant context or aborts with 401/403.
*/
func RequireAuth(authenticator *auth.Authenticator) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		rawKey, ok := extractBearerToken(header)
		if !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": gin.H{
					"message": "missing or malformed Authorization Bearer token",
					"type":    "invalid_request_error",
					"code":    "invalid_api_key",
				},
			})
			return
		}

		tenant, err := authenticator.Authenticate(c.Request.Context(), rawKey)
		if err != nil {
			if errors.Is(err, auth.ErrTenantDisabled) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
					"error": gin.H{
						"message": "tenant API key is disabled",
						"type":    "permission_error",
						"code":    "tenant_disabled",
					},
				})
				return
			}
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"error": gin.H{
					"message": "invalid API key",
					"type":    "invalid_request_error",
					"code":    "invalid_api_key",
				},
			})
			return
		}

		c.Set(tenantContextKey, tenant)
		c.Next()
	}
}

/*
TenantFromContext retrieves the authenticated auth.Tenant stored by RequireAuth.

Inputs:
  - c: Gin request context.

Outputs:
  - auth.Tenant: Authenticated tenant record.
  - bool: True if a tenant was present in the context.
*/
func TenantFromContext(c *gin.Context) (auth.Tenant, bool) {
	val, exists := c.Get(tenantContextKey)
	if !exists {
		return auth.Tenant{}, false
	}
	tenant, ok := val.(auth.Tenant)
	return tenant, ok
}

func extractBearerToken(header string) (string, bool) {
	parts := strings.SplitN(strings.TrimSpace(header), " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(parts[1])
	if token == "" {
		return "", false
	}
	return token, true
}
