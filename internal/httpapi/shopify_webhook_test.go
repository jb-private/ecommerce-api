package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestShopifyWebhookStoresOnlyVerifiedIdentifiers(t *testing.T) {
	const secret = "test-secret"
	const body = `{"id":123,"email":"private@example.com"}`
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(body))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	calls := 0
	h := shopifyWebhook(secret, func(_ context.Context, shop, topic, id string, payload json.RawMessage) error {
		calls++
		if shop != "test.myshopify.com" || topic != "orders/create" || id != "event" || string(payload) != `{"id":123}` {
			t.Fatal("incorrect stored event")
		}
		return nil
	})
	for _, tc := range []struct {
		sig    string
		status int
	}{{"invalid", http.StatusUnauthorized}, {signature, http.StatusAccepted}} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/webhooks/shopify", strings.NewReader(body))
		r.Header.Set("X-Shopify-Hmac-Sha256", tc.sig)
		r.Header.Set("X-Shopify-Shop-Domain", "test.myshopify.com")
		r.Header.Set("X-Shopify-Topic", "orders/create")
		r.Header.Set("X-Shopify-Event-Id", "event")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status %d, want %d", w.Code, tc.status)
		}
	}
	if calls != 1 {
		t.Fatalf("stored %d events", calls)
	}
}
