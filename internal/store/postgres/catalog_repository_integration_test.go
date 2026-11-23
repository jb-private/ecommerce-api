//go:build integration

package postgres

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"
	"github.com/shopspring/decimal"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jb-private/ecommerce-api/internal/commerce"
	"github.com/jb-private/ecommerce-api/internal/testsupport"
)

func TestCatalogRepositoryUpsertSearchAndCursor(t *testing.T) {
	db, tenantID, connectionID := setupRepositoryDB(t)
	repository := NewCatalogRepository(db)
	baseTime := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)

	first := commerce.Product{
		TenantID: tenantID, ConnectionID: connectionID, ExternalID: "gid://shopify/Product/1",
		Title: "Alpha Shirt", Status: "active", ProviderUpdatedAt: baseTime, SyncedAt: baseTime,
		Variants: []commerce.Variant{{ExternalID: "variant-1", SKU: "ALPHA-SKU", Price: decimal.RequireFromString("12.30")}},
	}
	if err := repository.Upsert(t.Context(), first); err != nil {
		t.Fatalf("upsert first product: %v", err)
	}
	second := first
	second.ExternalID = "gid://shopify/Product/2"
	second.Title = "Beta Shirt"
	second.Variants = []commerce.Variant{{ExternalID: "variant-2", SKU: "BETA-SKU", Price: decimal.RequireFromString("20.00")}}
	if err := repository.Upsert(t.Context(), second); err != nil {
		t.Fatalf("upsert second product: %v", err)
	}

	page, err := repository.List(t.Context(), tenantID, commerce.ProductQuery{ConnectionID: connectionID, Search: "alpha", Limit: 1})
	if err != nil {
		t.Fatalf("search products: %v", err)
	}
	if len(page.Items) != 1 || page.Items[0].Title != "Alpha Shirt" {
		t.Fatalf("search results = %#v", page.Items)
	}

	page, err = repository.List(t.Context(), tenantID, commerce.ProductQuery{ConnectionID: connectionID, Limit: 1})
	if err != nil || len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatalf("first page = %#v, cursor = %q, error = %v", page.Items, page.NextCursor, err)
	}
	next, err := repository.List(t.Context(), tenantID, commerce.ProductQuery{ConnectionID: connectionID, Limit: 1, Cursor: page.NextCursor})
	if err != nil || len(next.Items) != 1 || next.Items[0].ID == page.Items[0].ID {
		t.Fatalf("next page = %#v, error = %v", next.Items, err)
	}
}

func TestCatalogRepositoryRejectsStaleProviderUpdate(t *testing.T) {
	db, tenantID, connectionID := setupRepositoryDB(t)
	repository := NewCatalogRepository(db)
	current := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	product := commerce.Product{TenantID: tenantID, ConnectionID: connectionID, ExternalID: "product-1", Title: "Current", Status: "active", ProviderUpdatedAt: current, SyncedAt: current}
	if err := repository.Upsert(t.Context(), product); err != nil {
		t.Fatalf("upsert current: %v", err)
	}
	product.Title = "Stale"
	product.ProviderUpdatedAt = current.Add(-time.Minute)
	if err := repository.Upsert(t.Context(), product); err != nil {
		t.Fatalf("upsert stale: %v", err)
	}
	stored, err := repository.GetByExternalID(t.Context(), tenantID, connectionID, "product-1")
	if err != nil {
		t.Fatalf("get product: %v", err)
	}
	if stored.Title != "Current" {
		t.Fatalf("title = %q, want Current", stored.Title)
	}
}

func setupRepositoryDB(t *testing.T) (*DB, uuid.UUID, uuid.UUID) {
	t.Helper()
	adminDSN := testsupport.StartPostgres(t)
	adminDB, err := sql.Open("pgx", adminDSN)
	if err != nil {
		t.Fatalf("open admin DB: %v", err)
	}
	t.Cleanup(func() { _ = adminDB.Close() })
	if err = goose.Up(adminDB, "../migrations"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err = adminDB.Exec(`CREATE ROLE ecommerce_runtime LOGIN PASSWORD 'runtime-password' IN ROLE ecommerce_app`); err != nil {
		t.Fatalf("create role: %v", err)
	}
	tenantID, connectionID := uuid.New(), uuid.New()
	if _, err = adminDB.Exec(`INSERT INTO tenants(id,name,status) VALUES($1,'test','active')`, tenantID); err != nil {
		t.Fatalf("tenant: %v", err)
	}
	if _, err = adminDB.Exec(`INSERT INTO commerce_connections(id,tenant_id,provider,external_shop_id,shop_domain,status) VALUES($1,$2,'shopify','shop','shop.myshopify.com','active')`, connectionID, tenantID); err != nil {
		t.Fatalf("connection: %v", err)
	}
	runtimeDB, err := Open(context.Background(), withCredentials(t, adminDSN, "ecommerce_runtime", "runtime-password"))
	if err != nil {
		t.Fatalf("open runtime DB: %v", err)
	}
	t.Cleanup(runtimeDB.Close)
	return runtimeDB, tenantID, connectionID
}
