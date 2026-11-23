package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testJWTSecret = "01234567890123456789012345678901"

func signedToken(t *testing.T, claims Claims, method jwt.SigningMethod) string {
	t.Helper()
	token := jwt.NewWithClaims(method, claims)
	signed, err := token.SignedString([]byte(testJWTSecret))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return signed
}

func validClaims() Claims {
	return Claims{
		TenantID: "11111111-1111-4111-8111-111111111111",
		Roles:    []string{"tenant_admin"},
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   "user-1",
			Issuer:    "test-issuer",
			Audience:  jwt.ClaimStrings{"test-audience"},
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
}

func TestMiddlewareAddsVerifiedPrincipal(t *testing.T) {
	verifier := NewVerifier([]byte(testJWTSecret), "test-issuer", "test-audience")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+signedToken(t, validClaims(), jwt.SigningMethodHS256))
	recorder := httptest.NewRecorder()

	verifier.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := PrincipalFromContext(r.Context())
		if !ok || principal.TenantID != validClaims().TenantID || principal.Subject != "user-1" {
			t.Fatalf("principal = %#v, ok = %v", principal, ok)
		}
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(recorder, req)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}
}

func TestMiddlewareRejectsInvalidTokens(t *testing.T) {
	verifier := NewVerifier([]byte(testJWTSecret), "test-issuer", "test-audience")
	tests := map[string]string{
		"missing tenant": func() string {
			claims := validClaims()
			claims.TenantID = ""
			return signedToken(t, claims, jwt.SigningMethodHS256)
		}(),
		"wrong issuer": func() string {
			claims := validClaims()
			claims.Issuer = "wrong"
			return signedToken(t, claims, jwt.SigningMethodHS256)
		}(),
		"wrong audience": func() string {
			claims := validClaims()
			claims.Audience = jwt.ClaimStrings{"wrong"}
			return signedToken(t, claims, jwt.SigningMethodHS256)
		}(),
		"expired": func() string {
			claims := validClaims()
			claims.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))
			return signedToken(t, claims, jwt.SigningMethodHS256)
		}(),
	}

	for name, token := range tests {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			recorder := httptest.NewRecorder()
			verifier.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("protected handler called")
			})).ServeHTTP(recorder, req)
			if recorder.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
			}
		})
	}
}

func TestMiddlewareRejectsUnsignedToken(t *testing.T) {
	verifier := NewVerifier([]byte(testJWTSecret), "test-issuer", "test-audience")
	token := jwt.NewWithClaims(jwt.SigningMethodNone, validClaims())
	raw, err := token.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatalf("create unsigned token: %v", err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	recorder := httptest.NewRecorder()

	verifier.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("protected handler called")
	})).ServeHTTP(recorder, req)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusUnauthorized)
	}
}

func TestRequireRoleRejectsNonAdmin(t *testing.T) {
	principal := Principal{Subject: "user-1", TenantID: validClaims().TenantID, Roles: []string{"viewer"}}
	req := httptest.NewRequestWithContext(ContextWithPrincipal(t.Context(), principal), http.MethodGet, "/", nil)
	recorder := httptest.NewRecorder()

	RequireRole("tenant_admin")(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("admin handler called")
	})).ServeHTTP(recorder, req)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusForbidden)
	}
}
