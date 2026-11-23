package config

import (
	"encoding/base64"
	"errors"
	"testing"
)

func setValidEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "test")
	t.Setenv("HTTP_ADDR", ":8080")
	t.Setenv("DATABASE_URL", "postgres://app:secret@localhost:5432/ecommerce?sslmode=disable")
	t.Setenv("PUBLIC_BASE_URL", "https://api.example.com")
	t.Setenv("JWT_HS256_SECRET", "01234567890123456789012345678901")
	t.Setenv("JWT_ISSUER", "test-issuer")
	t.Setenv("JWT_AUDIENCE", "test-audience")
	t.Setenv("TOKEN_KEK_BASE64", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("SHOPIFY_CLIENT_ID", "client-id")
	t.Setenv("SHOPIFY_CLIENT_SECRET", "client-secret")
}

func TestLoadRejectsMissingDatabaseURL(t *testing.T) {
	setValidEnv(t)
	t.Setenv("DATABASE_URL", "")

	_, err := Load()
	if !errors.Is(err, ErrMissingDatabaseURL) {
		t.Fatalf("Load() error = %v, want %v", err, ErrMissingDatabaseURL)
	}
}

func TestLoadRejectsInsecurePublicURLOutsideDevelopment(t *testing.T) {
	setValidEnv(t)
	t.Setenv("PUBLIC_BASE_URL", "http://api.example.com")

	_, err := Load()
	if !errors.Is(err, ErrInsecurePublicBaseURL) {
		t.Fatalf("Load() error = %v, want %v", err, ErrInsecurePublicBaseURL)
	}
}

func TestLoadRejectsMissingJWTIssuer(t *testing.T) {
	setValidEnv(t)
	t.Setenv("JWT_ISSUER", "")

	_, err := Load()
	if !errors.Is(err, ErrMissingJWTIssuer) {
		t.Fatalf("Load() error = %v, want %v", err, ErrMissingJWTIssuer)
	}
}

func TestLoadAcceptsCompleteConfiguration(t *testing.T) {
	setValidEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Shopify.APIVersion != "2026-10" {
		t.Fatalf("Shopify API version = %q, want %q", cfg.Shopify.APIVersion, "2026-10")
	}
	if len(cfg.TokenKEK) != 32 {
		t.Fatalf("TokenKEK length = %d, want 32", len(cfg.TokenKEK))
	}
	if cfg.JWTIssuer != "test-issuer" || cfg.JWTAudience != "test-audience" {
		t.Fatalf("JWT issuer/audience = %q/%q", cfg.JWTIssuer, cfg.JWTAudience)
	}
}
