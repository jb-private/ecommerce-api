//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestOAuthStateConsumption(t *testing.T) {
	db, tenant, _ := setupRepositoryDB(t)
	const shop = "shop.myshopify.com"
	if err := db.SaveOAuthState(t.Context(), tenant, "actor", shop, "pending", time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	for _, attempt := range []struct {
		tenant uuid.UUID
		shop   string
	}{{uuid.New(), shop}, {tenant, "other.myshopify.com"}} {
		if _, err := db.ConsumeOAuthState(t.Context(), attempt.tenant, attempt.shop, "pending"); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("invalid attempt: %v", err)
		}
	}
	if actor, err := db.ConsumeOAuthState(t.Context(), tenant, shop, "pending"); err != nil || actor != "actor" {
		t.Fatalf("consume state: %v", err)
	}
	if _, err := db.ConsumeOAuthState(t.Context(), tenant, shop, "pending"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("replay: %v", err)
	}
	if err := db.SaveOAuthState(t.Context(), tenant, "actor", shop, "expired", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ConsumeOAuthState(t.Context(), tenant, shop, "expired"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expired state: %v", err)
	}
}
