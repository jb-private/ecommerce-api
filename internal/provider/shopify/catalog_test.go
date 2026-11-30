package shopify

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jb-private/ecommerce-api/internal/commerce"
)

func TestCatalogReadsAllVariantPages(t *testing.T) {
	responses := []string{
		`{"data":{"products":{"nodes":[{"id":"p1","title":"Shirt","updatedAt":"2026-01-01T00:00:00Z"}],"pageInfo":{"hasNextPage":true,"endCursor":"p-next"}}}}`,
		`{"data":{"product":{"variants":{"nodes":[{"id":"v1","price":"1.25"}],"pageInfo":{"hasNextPage":true,"endCursor":"v-next"}}}}}`,
		`{"data":{"product":{"variants":{"nodes":[{"id":"v2","price":"2.50"}],"pageInfo":{"hasNextPage":false}}}}}`,
	}
	calls := 0
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if calls >= len(responses) || (calls == 2 && !strings.Contains(string(body), "v-next")) {
			t.Fatal("unexpected variant pagination")
		}
		response := responses[calls]
		calls++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}
	connection := commerce.Connection{ID: uuid.New(), TenantID: uuid.New()}
	page, err := (Catalog{HTTP: client, Shop: "example.myshopify.com", Version: "2026-10", Token: "test"}).Page(t.Context(), connection, "")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 3 || page.NextCursor != "p-next" || len(page.Items) != 1 {
		t.Fatal("incorrect product page")
	}
	product := page.Items[0]
	if product.TenantID != connection.TenantID || product.ConnectionID != connection.ID || len(product.Variants) != 2 || product.Variants[1].Price.String() != "2.5" {
		t.Fatal("incorrect product mapping")
	}
}
