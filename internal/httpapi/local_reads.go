package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jb-private/ecommerce-api/internal/commerce"
	"github.com/jb-private/ecommerce-api/internal/store/postgres"
)

// LocalReads supplies the tenant-scoped catalog and order query repositories.
type LocalReads struct {
	Catalog           *postgres.CatalogRepository
	Orders            *postgres.OrderRepository
	ProductStaleAfter time.Duration
	OrderStaleAfter   time.Duration
}

func (l LocalReads) mount(r chi.Router, oauth ShopifyOAuth) {
	r.Group(func(r chi.Router) {
		r.Use(oauth.Verifier.Middleware)
		r.Get("/v1/products", l.list(oauth.Connections, true))
		r.Get("/v1/orders", l.list(oauth.Connections, false))
		r.Get("/v1/products/{id}", l.detail(oauth.Connections, true))
		r.Get("/v1/orders/{id}", l.detail(oauth.Connections, false))
	})
}

func (l LocalReads) detail(connections *postgres.ConnectionRepository, product bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenant, ok := requestTenant(w, r)
		if !ok {
			return
		}
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil || id == uuid.Nil {
			WriteError(w, r, &commerce.Error{Code: commerce.CodeInvalidRequest, Message: "리소스 ID가 유효하지 않습니다."})
			return
		}
		var data map[string]any
		var connection uuid.UUID
		var synced time.Time
		capability, threshold := commerce.OrderRead, l.OrderStaleAfter
		if product {
			capability, threshold = commerce.ProductRead, l.ProductStaleAfter
			var p commerce.Product
			p, err = l.Catalog.Get(r.Context(), tenant, id)
			connection, synced = p.ConnectionID, p.SyncedAt
			variants := make([]map[string]any, 0, len(p.Variants))
			for _, v := range p.Variants {
				variants = append(variants, map[string]any{"id": v.ID, "external_id": v.ExternalID, "sku": v.SKU, "barcode": v.Barcode, "price": v.Price.String(), "compare_at_price": v.CompareAtPrice, "inventory_quantity": v.InventoryQuantity})
			}
			data = map[string]any{"id": p.ID, "connection_id": connection, "external_id": p.ExternalID, "title": p.Title, "status": p.Status, "vendor": p.Vendor, "product_type": p.ProductType, "handle": p.Handle, "synced_at": synced, "variants": variants}
		} else {
			var o commerce.Order
			o, err = l.Orders.Get(r.Context(), tenant, id)
			connection, synced = o.ConnectionID, o.SyncedAt
			items := make([]map[string]any, 0, len(o.Items))
			for _, i := range o.Items {
				items = append(items, map[string]any{"id": i.ID, "external_id": i.ExternalID, "sku": i.SKU, "title": i.Title, "quantity": i.Quantity, "unit_price": i.UnitPrice.String(), "total_price": i.TotalPrice.String()})
			}
			data = map[string]any{"id": o.ID, "connection_id": connection, "external_id": o.ExternalID, "order_number": o.OrderNumber, "status": o.Status, "currency": o.Currency, "total": o.Total.String(), "ordered_at": o.OrderedAt, "synced_at": synced, "items": items}
		}
		if errors.Is(err, pgx.ErrNoRows) {
			err = &commerce.Error{Code: commerce.CodeResourceNotFound, Message: "리소스를 찾을 수 없습니다."}
		}
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if !allowLocalRead(w, r, connections, tenant, connection, capability) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "meta": map[string]any{"source": "local", "synced_at": synced, "stale": synced.IsZero() || time.Since(synced) > threshold}})
	}
}

func allowLocalRead(w http.ResponseWriter, r *http.Request, connections *postgres.ConnectionRepository, tenant, id uuid.UUID, capability commerce.Capability) bool {
	states, err := connections.ListCapabilities(r.Context(), tenant, id)
	if err != nil {
		WriteError(w, r, err)
		return false
	}
	state := states[capability]
	if !state.Enabled {
		WriteError(w, r, &commerce.Error{Code: commerce.CodeCapabilityDisabled, Message: "조회 기능이 비활성화되었습니다."})
		return false
	}
	if !state.Available {
		WriteError(w, r, &commerce.Error{Code: commerce.CodeCapabilityUnavailable, Message: "조회 기능을 사용할 수 없습니다."})
		return false
	}
	return true
}

func (l LocalReads) list(connections *postgres.ConnectionRepository, products bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenant, ok := requestTenant(w, r)
		if !ok {
			return
		}
		query := r.URL.Query()
		id, err := uuid.Parse(query.Get("connection_id"))
		limit := 50
		var limitErr error
		if value := query.Get("limit"); value != "" {
			limit, limitErr = strconv.Atoi(value)
		}
		if err != nil || id == uuid.Nil || limitErr != nil || limit < 1 || limit > 250 || len(query.Get("q")) > 200 || len(query.Get("cursor")) > 2048 {
			WriteError(w, r, &commerce.Error{Code: commerce.CodeInvalidRequest, Message: "조회 조건이 유효하지 않습니다."})
			return
		}
		if _, err = connections.Get(r.Context(), tenant, id); err != nil {
			connectionError(w, r, err)
			return
		}
		capability := commerce.OrderRead
		if products {
			capability = commerce.ProductRead
			if query.Get("q") != "" {
				capability = commerce.ProductSearch
			}
		}
		if !allowLocalRead(w, r, connections, tenant, id, capability) {
			return
		}
		data := make([]map[string]any, 0)
		var oldest time.Time
		remember := func(t time.Time) {
			if oldest.IsZero() || t.Before(oldest) {
				oldest = t
			}
		}
		threshold := l.OrderStaleAfter
		var next string
		if products {
			threshold = l.ProductStaleAfter
			page, err := l.Catalog.List(r.Context(), tenant, commerce.ProductQuery{ConnectionID: id, Search: query.Get("q"), Cursor: query.Get("cursor"), Limit: limit})
			if err != nil {
				WriteError(w, r, err)
				return
			}
			next = page.NextCursor
			for _, p := range page.Items {
				remember(p.SyncedAt)
				data = append(data, map[string]any{"id": p.ID, "connection_id": p.ConnectionID, "external_id": p.ExternalID, "title": p.Title, "status": p.Status, "synced_at": p.SyncedAt, "variants": []any{}})
			}
		} else {
			page, err := l.Orders.List(r.Context(), tenant, commerce.OrderQuery{ConnectionID: id, Cursor: query.Get("cursor"), Limit: limit})
			if err != nil {
				WriteError(w, r, err)
				return
			}
			next = page.NextCursor
			for _, o := range page.Items {
				remember(o.SyncedAt)
				data = append(data, map[string]any{"id": o.ID, "connection_id": o.ConnectionID, "external_id": o.ExternalID, "order_number": o.OrderNumber, "status": o.Status, "currency": o.Currency, "total": o.Total.String(), "ordered_at": o.OrderedAt, "synced_at": o.SyncedAt, "items": []any{}})
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "meta": map[string]any{"source": "local", "synced_at": oldest, "stale": oldest.IsZero() || time.Since(oldest) > threshold, "next_cursor": next}})
	}
}
