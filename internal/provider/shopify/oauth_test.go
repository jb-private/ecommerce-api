package shopify

import (
	"net/url"
	"testing"
)

func TestAuthorizationURL(t *testing.T) {
	raw, err := AuthorizationURL("example.myshopify.com", "app", "https://api.example.com/v1/oauth/shopify/callback", "state")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host != "example.myshopify.com" || u.Path != "/admin/oauth/authorize" || u.Query().Get("scope") != "read_products,read_orders" || u.Query().Get("state") != "state" {
		t.Fatal("invalid authorization URL")
	}
}

func TestRejectInvalidShop(t *testing.T) {
	for _, shop := range []string{"example.myshopify.com.example.org", "example.myshopify.com:443", "example.myshopify.com/path", "user@example.myshopify.com"} {
		if _, err := AuthorizationURL(shop, "app", "https://api.example.com/callback", "state"); err == nil {
			t.Errorf("accepted %q", shop)
		}
	}
}
