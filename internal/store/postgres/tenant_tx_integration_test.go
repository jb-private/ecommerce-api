//go:build integration

package postgres

import (
	"context"
	"database/sql"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jb-private/ecommerce-api/internal/testsupport"
)

func TestTenantRLSIsolatesReadsAndWrites(t *testing.T) {
	adminDSN := testsupport.StartPostgres(t)
	adminDB, err := sql.Open("pgx", adminDSN)
	if err != nil {
		t.Fatalf("open admin database: %v", err)
	}
	t.Cleanup(func() { _ = adminDB.Close() })

	if err = goose.Up(adminDB, "../migrations"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	const runtimePassword = "runtime-password"
	if _, err = adminDB.Exec(`CREATE ROLE ecommerce_runtime LOGIN PASSWORD '` + runtimePassword + `' IN ROLE ecommerce_app`); err != nil {
		t.Fatalf("create runtime role: %v", err)
	}

	tenantA := uuid.New()
	tenantB := uuid.New()
	connectionA := uuid.New()
	connectionB := uuid.New()
	seedTenantProduct(t, adminDB, tenantA, connectionA, "a-product")
	seedTenantProduct(t, adminDB, tenantB, connectionB, "b-product")

	runtimeDSN := withCredentials(t, adminDSN, "ecommerce_runtime", runtimePassword)
	db, err := Open(t.Context(), runtimeDSN)
	if err != nil {
		t.Fatalf("open runtime database: %v", err)
	}
	t.Cleanup(db.Close)

	err = db.WithinTenant(t.Context(), tenantA, func(ctx context.Context, queryer Querier) error {
		var count int
		if queryErr := queryer.QueryRow(ctx, `SELECT count(*) FROM products`).Scan(&count); queryErr != nil {
			return queryErr
		}
		if count != 1 {
			t.Fatalf("tenant A product count = %d, want 1", count)
		}
		commandTag, queryErr := queryer.Exec(ctx, `UPDATE products SET title = 'forbidden' WHERE tenant_id = $1`, tenantB)
		if queryErr != nil {
			return queryErr
		}
		if commandTag.RowsAffected() != 0 {
			t.Fatalf("cross-tenant rows affected = %d, want 0", commandTag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		t.Fatalf("tenant transaction: %v", err)
	}

	if _, err = db.Pool().Exec(t.Context(), `SELECT count(*) FROM products`); err == nil {
		t.Fatal("query without tenant context succeeded")
	}
}

func TestWithinTenantRejectsZeroTenantID(t *testing.T) {
	db := new(DB)
	if err := db.WithinTenant(t.Context(), uuid.Nil, func(context.Context, Querier) error { return nil }); err == nil {
		t.Fatal("WithinTenant accepted zero tenant ID")
	}
}

func seedTenantProduct(t *testing.T, db *sql.DB, tenantID, connectionID uuid.UUID, externalID string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO tenants (id, name, status) VALUES ($1, $2, 'active')`, tenantID, externalID); err != nil {
		t.Fatalf("insert tenant: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO commerce_connections
		(id, tenant_id, provider, external_shop_id, shop_domain, status, granted_scopes)
		VALUES ($1, $2, 'shopify', $3, $3 || '.myshopify.com', 'active', ARRAY['read_products'])`,
		connectionID, tenantID, externalID); err != nil {
		t.Fatalf("insert connection: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO products
		(id, tenant_id, connection_id, external_id, title, status, provider_updated_at, synced_at)
		VALUES ($1, $2, $3, $4, $4, 'active', now(), now())`,
		uuid.New(), tenantID, connectionID, externalID); err != nil {
		t.Fatalf("insert product: %v", err)
	}
}

func withCredentials(t *testing.T, rawDSN, user, password string) string {
	t.Helper()
	parsed, err := url.Parse(rawDSN)
	if err != nil {
		t.Fatalf("parse DSN: %v", err)
	}
	parsed.User = url.UserPassword(user, password)
	return parsed.String()
}
