package shopify

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func TestRefreshOfflineToken(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil || r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "previous" || r.Form.Has("code") {
			t.Fatal("invalid refresh form")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"access_token":"access","refresh_token":"rotated","expires_in":3600,"refresh_token_expires_in":7200,"scope":"read_products"}`))}, nil
	})}
	token, err := RefreshOfflineToken(t.Context(), client, "example.myshopify.com", "id", "secret", "previous")
	if err != nil || token.RefreshToken != "rotated" {
		t.Fatalf("refresh failed: %v", err)
	}
}

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestExchangeCode(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.String() != "https://example.myshopify.com/admin/oauth/access_token" {
			t.Fatal("unexpected exchange request")
		}
		if err := r.ParseForm(); err != nil || r.Form.Get("code") != "code" || r.Form.Get("expiring") != "1" {
			t.Fatal("invalid exchange form")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"access_token":"access","refresh_token":"refresh","expires_in":3600,"refresh_token_expires_in":7200,"scope":"read_products,read_orders"}`))}, nil
	})}
	token, err := ExchangeCode(t.Context(), client, "example.myshopify.com", "id", "secret", "code")
	if err != nil || token.AccessToken != "access" || token.RefreshToken != "refresh" || token.ExpiresIn != 3600 {
		t.Fatalf("invalid token result: %v", err)
	}
}
