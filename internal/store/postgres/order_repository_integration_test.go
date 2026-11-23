//go:build integration

package postgres

import (
	"testing"
	"time"

	"github.com/jb-private/ecommerce-api/internal/commerce"
	"github.com/shopspring/decimal"
)

func TestOrderRepositoryUpsertDetailAndCursor(t *testing.T) {
	db, tenantID, connectionID := setupRepositoryDB(t)
	repository := NewOrderRepository(db)
	baseTime := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	first := commerce.Order{
		TenantID: tenantID, ConnectionID: connectionID, ExternalID: "order-1", OrderNumber: "1001",
		Status: "open", Currency: "USD", Total: decimal.RequireFromString("25.50"), OrderedAt: baseTime,
		ProviderUpdatedAt: baseTime, SyncedAt: baseTime,
		Items: []commerce.OrderItem{{ExternalID: "line-1", Title: "Alpha", Quantity: 2,
			UnitPrice: decimal.RequireFromString("12.75"), TotalPrice: decimal.RequireFromString("25.50")}},
	}
	if err := repository.Upsert(t.Context(), first); err != nil {
		t.Fatalf("upsert first order: %v", err)
	}
	second := first
	second.ExternalID, second.OrderNumber = "order-2", "1002"
	second.OrderedAt = baseTime.Add(time.Minute)
	second.ProviderUpdatedAt = second.OrderedAt
	second.SyncedAt = second.OrderedAt
	second.Items = []commerce.OrderItem{{ExternalID: "line-2", Title: "Beta", Quantity: 1,
		UnitPrice: decimal.RequireFromString("25.50"), TotalPrice: decimal.RequireFromString("25.50")}}
	if err := repository.Upsert(t.Context(), second); err != nil {
		t.Fatalf("upsert second order: %v", err)
	}

	stored, err := repository.GetByExternalID(t.Context(), tenantID, connectionID, "order-1")
	if err != nil {
		t.Fatalf("get order: %v", err)
	}
	if len(stored.Items) != 1 || stored.Items[0].ExternalID != "line-1" {
		t.Fatalf("items = %#v", stored.Items)
	}

	page, err := repository.List(t.Context(), tenantID, commerce.OrderQuery{ConnectionID: connectionID, Limit: 1})
	if err != nil || len(page.Items) != 1 || page.Items[0].ExternalID != "order-2" || page.NextCursor == "" {
		t.Fatalf("first page = %#v, cursor = %q, error = %v", page.Items, page.NextCursor, err)
	}
	next, err := repository.List(t.Context(), tenantID, commerce.OrderQuery{ConnectionID: connectionID, Limit: 1, Cursor: page.NextCursor})
	if err != nil || len(next.Items) != 1 || next.Items[0].ExternalID != "order-1" {
		t.Fatalf("next page = %#v, error = %v", next.Items, err)
	}
}

func TestOrderRepositoryRejectsStaleUpdateAndKeepsItems(t *testing.T) {
	db, tenantID, connectionID := setupRepositoryDB(t)
	repository := NewOrderRepository(db)
	current := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	order := commerce.Order{TenantID: tenantID, ConnectionID: connectionID, ExternalID: "order-1", OrderNumber: "1001",
		Status: "paid", Currency: "KRW", OrderedAt: current, ProviderUpdatedAt: current, SyncedAt: current,
		Items: []commerce.OrderItem{{ExternalID: "current-line", Title: "Current", Quantity: 1}}}
	if err := repository.Upsert(t.Context(), order); err != nil {
		t.Fatalf("upsert current order: %v", err)
	}
	order.Status = "stale"
	order.ProviderUpdatedAt = current.Add(-time.Minute)
	order.Items = []commerce.OrderItem{{ExternalID: "stale-line", Title: "Stale", Quantity: 1}}
	if err := repository.Upsert(t.Context(), order); err != nil {
		t.Fatalf("upsert stale order: %v", err)
	}
	stored, err := repository.GetByExternalID(t.Context(), tenantID, connectionID, "order-1")
	if err != nil {
		t.Fatalf("get order: %v", err)
	}
	if stored.Status != "paid" || len(stored.Items) != 1 || stored.Items[0].ExternalID != "current-line" {
		t.Fatalf("stored order = %#v", stored)
	}
}
