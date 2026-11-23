// Package config loads and validates process configuration.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"
)

var (
	// ErrMissingDatabaseURL indicates that DATABASE_URL was not configured.
	ErrMissingDatabaseURL = errors.New("DATABASE_URL is required")
	// ErrMissingPublicBaseURL indicates that PUBLIC_BASE_URL was not configured.
	ErrMissingPublicBaseURL = errors.New("PUBLIC_BASE_URL is required")
	// ErrInsecurePublicBaseURL indicates that a non-development public URL is not HTTPS.
	ErrInsecurePublicBaseURL = errors.New("PUBLIC_BASE_URL must use https outside development")
	// ErrMissingJWTSecret indicates that the JWT signing secret is absent or too short.
	ErrMissingJWTSecret = errors.New("JWT_HS256_SECRET is required")
	// ErrMissingJWTIssuer indicates that the expected token issuer was not configured.
	ErrMissingJWTIssuer = errors.New("JWT_ISSUER is required")
	// ErrMissingJWTAudience indicates that the expected token audience was not configured.
	ErrMissingJWTAudience = errors.New("JWT_AUDIENCE is required")
	// ErrInvalidTokenKEK indicates that the token key-encryption key is not 32 bytes.
	ErrInvalidTokenKEK = errors.New("TOKEN_KEK_BASE64 must decode to 32 bytes")
	// ErrMissingShopifyClientID indicates that the Shopify client ID was not configured.
	ErrMissingShopifyClientID = errors.New("SHOPIFY_CLIENT_ID is required")
	// ErrMissingShopifySecret indicates that the Shopify client secret was not configured.
	ErrMissingShopifySecret = errors.New("SHOPIFY_CLIENT_SECRET is required")
)

// ShopifyConfig contains the immutable Shopify application configuration.
type ShopifyConfig struct {
	ClientID     string
	ClientSecret string
	APIVersion   string
}

// Config contains validated settings shared by the API and worker processes.
type Config struct {
	Environment       string
	HTTPAddr          string
	DatabaseURL       string
	PublicBaseURL     string
	JWTSecret         []byte
	JWTIssuer         string
	JWTAudience       string
	TokenKEK          []byte
	Shopify           ShopifyConfig
	WorkerConcurrency int
	JobPollInterval   time.Duration
	ProductStaleAfter time.Duration
	OrderStaleAfter   time.Duration
}

// Load reads environment variables, applies defaults, and validates the result.
func Load() (Config, error) {
	cfg := Config{
		Environment:       valueOrDefault("APP_ENV", "development"),
		HTTPAddr:          valueOrDefault("HTTP_ADDR", ":8080"),
		DatabaseURL:       os.Getenv("DATABASE_URL"),
		PublicBaseURL:     os.Getenv("PUBLIC_BASE_URL"),
		JWTSecret:         []byte(os.Getenv("JWT_HS256_SECRET")),
		JWTIssuer:         os.Getenv("JWT_ISSUER"),
		JWTAudience:       os.Getenv("JWT_AUDIENCE"),
		WorkerConcurrency: intOrDefault("WORKER_CONCURRENCY", 4),
		JobPollInterval:   durationOrDefault("JOB_POLL_INTERVAL", time.Second),
		ProductStaleAfter: durationOrDefault("PRODUCT_STALE_AFTER", 15*time.Minute),
		OrderStaleAfter:   durationOrDefault("ORDER_STALE_AFTER", 5*time.Minute),
		Shopify: ShopifyConfig{
			ClientID:     os.Getenv("SHOPIFY_CLIENT_ID"),
			ClientSecret: os.Getenv("SHOPIFY_CLIENT_SECRET"),
			APIVersion:   "2026-10",
		},
	}

	if cfg.DatabaseURL == "" {
		return Config{}, ErrMissingDatabaseURL
	}
	if cfg.PublicBaseURL == "" {
		return Config{}, ErrMissingPublicBaseURL
	}
	parsedURL, err := url.Parse(cfg.PublicBaseURL)
	if err != nil || parsedURL.Host == "" {
		return Config{}, fmt.Errorf("invalid PUBLIC_BASE_URL: %w", err)
	}
	if cfg.Environment != "development" && parsedURL.Scheme != "https" {
		return Config{}, ErrInsecurePublicBaseURL
	}
	if len(cfg.JWTSecret) < 32 {
		return Config{}, ErrMissingJWTSecret
	}
	if cfg.JWTIssuer == "" {
		return Config{}, ErrMissingJWTIssuer
	}
	if cfg.JWTAudience == "" {
		return Config{}, ErrMissingJWTAudience
	}
	kek, err := base64.StdEncoding.DecodeString(os.Getenv("TOKEN_KEK_BASE64"))
	if err != nil || len(kek) != 32 {
		return Config{}, ErrInvalidTokenKEK
	}
	cfg.TokenKEK = kek
	if cfg.Shopify.ClientID == "" {
		return Config{}, ErrMissingShopifyClientID
	}
	if cfg.Shopify.ClientSecret == "" {
		return Config{}, ErrMissingShopifySecret
	}
	if cfg.WorkerConcurrency < 1 {
		return Config{}, fmt.Errorf("WORKER_CONCURRENCY must be positive")
	}
	return cfg, nil
}

func valueOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func intOrDefault(key string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(key))
	if err != nil {
		return fallback
	}
	return value
}

func durationOrDefault(key string, fallback time.Duration) time.Duration {
	value, err := time.ParseDuration(os.Getenv(key))
	if err != nil {
		return fallback
	}
	return value
}
