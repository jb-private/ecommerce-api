package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jb-private/ecommerce-api/internal/provider/shopify"
)

func shopifyWebhook(secret string, store func(context.Context, string, string, string, json.RawMessage) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
			} else {
				w.WriteHeader(http.StatusBadRequest)
			}
			return
		}
		if !shopify.VerifyWebhook(raw, r.Header.Get("X-Shopify-Hmac-Sha256"), []byte(secret)) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		shop, topic, eventID := r.Header.Get("X-Shopify-Shop-Domain"), r.Header.Get("X-Shopify-Topic"), r.Header.Get("X-Shopify-Event-Id")
		if eventID == "" {
			eventID = r.Header.Get("X-Shopify-Webhook-Id")
		}
		if eventID == "" || len(eventID) > 128 || len(shop) > 255 || shop == "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch topic {
		case "products/create", "products/update", "products/delete", "orders/create", "orders/updated", "orders/cancelled", "app/uninstalled":
		default:
			w.WriteHeader(http.StatusNoContent)
			return
		}
		var payload struct {
			ID                json.RawMessage `json:"id,omitempty"`
			AdminGraphQLAPIID string          `json:"admin_graphql_api_id,omitempty"`
		}
		if err = json.Unmarshal(raw, &payload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		safe, err := json.Marshal(payload)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		err = store(r.Context(), shop, topic, eventID, safe)
		if errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}
}
