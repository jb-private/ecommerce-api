// Package httpapi exposes the public REST API.
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jb-private/ecommerce-api/internal/auth"
)

type requestIDContextKey struct{}

// NewRouter creates the service HTTP router.
func NewRouter(oauth ...ShopifyOAuth) http.Handler {
	router := chi.NewRouter()
	router.Use(requestIDMiddleware)
	router.Get("/health/live", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	for _, flow := range oauth {
		router.With(flow.Verifier.Middleware, auth.RequireRole("tenant_admin")).Get("/v1/oauth/shopify/install", flow.install)
		router.Get("/v1/oauth/shopify/callback", flow.callback)
		if flow.StoreWebhook != nil {
			router.Post("/v1/webhooks/shopify", shopifyWebhook(flow.ClientSecret, flow.StoreWebhook))
		}
		if flow.Connections != nil {
			connectionRoutes(router, flow.Verifier, flow.Connections)
			if flow.Reads != nil {
				flow.Reads.mount(router, flow)
			}
		}
	}
	return router
}

// RequestIDFromContext returns the request correlation identifier.
func RequestIDFromContext(ctx context.Context) string {
	requestID, _ := ctx.Value(requestIDContextKey{}).(string)
	return requestID
}

func contextWithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDContextKey{}, requestID)
}

func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if requestID == "" || len(requestID) > 128 {
			requestID = newRequestID()
		}
		w.Header().Set("X-Request-ID", requestID)
		next.ServeHTTP(w, r.WithContext(contextWithRequestID(r.Context(), requestID)))
	})
}

func newRequestID() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "request-id-unavailable"
	}
	return hex.EncodeToString(value[:])
}
