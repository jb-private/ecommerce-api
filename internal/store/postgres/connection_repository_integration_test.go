//go:build integration

package postgres

import (
	"testing"

	"github.com/jb-private/ecommerce-api/internal/commerce"
)

func TestConnectionRepositoryReadsTenantConnectionAndCapabilities(t *testing.T) {
	db, tenantID, connectionID := setupRepositoryDB(t)
	repository := NewConnectionRepository(db)
	states := map[commerce.Capability]commerce.CapabilityState{
		commerce.ProductRead: {Enabled: true, Available: true},
		commerce.OrderRead:   {Enabled: true, Available: false, UnavailableReason: "missing scope"},
	}
	if err := repository.ReplaceCapabilities(t.Context(), tenantID, connectionID, states); err != nil {
		t.Fatalf("replace capabilities: %v", err)
	}
	connection, err := repository.Get(t.Context(), tenantID, connectionID)
	if err != nil {
		t.Fatalf("get connection: %v", err)
	}
	if connection.ShopDomain != "shop.myshopify.com" || connection.Provider != "shopify" {
		t.Fatalf("connection = %#v", connection)
	}
	capabilities, err := repository.ListCapabilities(t.Context(), tenantID, connectionID)
	if err != nil {
		t.Fatalf("list capabilities: %v", err)
	}
	if len(capabilities) != 2 || !capabilities[commerce.ProductRead].Available {
		t.Fatalf("capabilities = %#v", capabilities)
	}
}
