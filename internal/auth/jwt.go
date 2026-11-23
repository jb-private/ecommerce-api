// Package auth authenticates API callers and exposes verified tenant principals.
package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

type principalContextKey struct{}

// Claims are the JWT claims required by the commerce API.
type Claims struct {
	TenantID string   `json:"tenant_id"`
	Roles    []string `json:"roles"`
	jwt.RegisteredClaims
}

// Principal is the authenticated tenant-scoped caller.
type Principal struct {
	Subject  string
	TenantID string
	Roles    []string
}

// Verifier validates HS256 bearer tokens.
type Verifier struct {
	secret   []byte
	issuer   string
	audience string
}

// NewVerifier creates a verifier for one issuer and audience.
func NewVerifier(secret []byte, issuer, audience string) *Verifier {
	return &Verifier{secret: append([]byte(nil), secret...), issuer: issuer, audience: audience}
}

// Middleware rejects invalid tokens and stores the verified principal in context.
func (v *Verifier) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if raw == "" || raw == r.Header.Get("Authorization") {
			writeAuthError(w, http.StatusUnauthorized, "UNAUTHORIZED")
			return
		}

		claims := new(Claims)
		token, err := jwt.ParseWithClaims(raw, claims, func(_ *jwt.Token) (any, error) {
			return v.secret, nil
		}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer(v.issuer),
			jwt.WithAudience(v.audience), jwt.WithExpirationRequired())
		if err != nil || !token.Valid || claims.Subject == "" || claims.TenantID == "" {
			writeAuthError(w, http.StatusUnauthorized, "UNAUTHORIZED")
			return
		}

		principal := Principal{Subject: claims.Subject, TenantID: claims.TenantID, Roles: append([]string(nil), claims.Roles...)}
		next.ServeHTTP(w, r.WithContext(ContextWithPrincipal(r.Context(), principal)))
	})
}

// RequireRole allows only principals containing role.
func RequireRole(role string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := PrincipalFromContext(r.Context())
			if !ok || !hasRole(principal.Roles, role) {
				writeAuthError(w, http.StatusForbidden, "FORBIDDEN")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ContextWithPrincipal returns a context containing a verified principal.
func ContextWithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, principal)
}

// PrincipalFromContext retrieves the verified principal.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalContextKey{}).(Principal)
	return principal, ok
}

func hasRole(roles []string, required string) bool {
	for _, role := range roles {
		if role == required {
			return true
		}
	}
	return false
}

func writeAuthError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{
		"code": code, "message": http.StatusText(status), "retryable": false,
	}})
}
