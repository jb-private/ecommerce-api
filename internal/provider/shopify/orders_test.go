package shopify

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jb-private/ecommerce-api/internal/commerce"
)

func TestOrdersPageMapsShopCurrencyAndItems(t *testing.T) {
	money := `{"shopMoney":{"amount":"12.35","currencyCode":"JPY"}}`
	responses := []string{
		`{"data":{"orders":{"nodes":[{"id":"o1","name":"#1001","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T01:00:00Z","displayFinancialStatus":"PAID","currentSubtotalPriceSet":` + money +
			`,"currentTotalDiscountsSet":` + money + `,"currentTotalTaxSet":` + money + `,"currentShippingPriceSet":` + money + `,"currentTotalPriceSet":` + money + `}],"pageInfo":{}}}}`,
		`{"data":{"order":{"lineItems":{"nodes":[{"id":"l1","title":"item","quantity":1,"product":null,"variant":null,"originalUnitPriceSet":` + money + `,"discountedTotalSet":` + money + `}],"pageInfo":{}}}}}`,
	}
	client := &http.Client{Transport: transportFunc(func(_ *http.Request) (*http.Response, error) {
		if len(responses) == 0 {
			t.Fatal("unexpected request")
		}
		response := responses[0]
		responses = responses[1:]
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}
	connection := commerce.Connection{ID: uuid.New(), TenantID: uuid.New()}
	page, err := (Catalog{HTTP: client, Shop: "example.myshopify.com", Version: "2026-10", Token: "test"}).OrdersPage(t.Context(), connection, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || len(responses) != 0 {
		t.Fatal("wrong result count")
	}
	o := page.Items[0]
	if o.ConnectionID != connection.ID || o.TenantID != connection.TenantID || o.Currency != "JPY" || o.Total.String() != "12.35" || o.FinancialStatus != "PAID" || len(o.Items) != 1 || o.Items[0].ExternalID != "l1" || o.Items[0].TotalPrice.String() != "12.35" {
		t.Fatal("incorrect order mapping")
	}
}
