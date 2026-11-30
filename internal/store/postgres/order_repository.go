package postgres

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jb-private/ecommerce-api/internal/commerce"
)

// OrderRepository stores and queries normalized orders.
type OrderRepository struct{ db *DB }

// NewOrderRepository creates a PostgreSQL order repository.
func NewOrderRepository(db *DB) *OrderRepository { return &OrderRepository{db: db} }

// Upsert writes an order and atomically replaces its items for non-stale updates.
func (r *OrderRepository) Upsert(ctx context.Context, order commerce.Order) error {
	return r.db.WithinTenant(ctx, order.TenantID, func(ctx context.Context, q Querier) error {
		raw := order.RawPayload
		if len(raw) == 0 {
			raw = json.RawMessage(`{}`)
		}
		var orderID uuid.UUID
		err := q.QueryRow(ctx, `INSERT INTO orders
            (tenant_id,connection_id,external_id,order_number,status,financial_status,fulfillment_status,currency,
             subtotal,discount_total,tax_total,shipping_total,total,ordered_at,provider_updated_at,synced_at,deleted_at,raw_payload)
            VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
            ON CONFLICT (tenant_id,connection_id,external_id) DO UPDATE SET
              order_number=EXCLUDED.order_number,status=EXCLUDED.status,financial_status=EXCLUDED.financial_status,
              fulfillment_status=EXCLUDED.fulfillment_status,currency=EXCLUDED.currency,subtotal=EXCLUDED.subtotal,
              discount_total=EXCLUDED.discount_total,tax_total=EXCLUDED.tax_total,shipping_total=EXCLUDED.shipping_total,
              total=EXCLUDED.total,ordered_at=EXCLUDED.ordered_at,provider_updated_at=EXCLUDED.provider_updated_at,
              synced_at=EXCLUDED.synced_at,deleted_at=EXCLUDED.deleted_at,raw_payload=EXCLUDED.raw_payload,updated_at=now()
            WHERE EXCLUDED.provider_updated_at >= orders.provider_updated_at RETURNING id`,
			order.TenantID, order.ConnectionID, order.ExternalID, order.OrderNumber, order.Status, order.FinancialStatus,
			order.FulfillmentStatus, order.Currency, order.Subtotal.String(), order.DiscountTotal.String(),
			order.TaxTotal.String(), order.ShippingTotal.String(), order.Total.String(), order.OrderedAt,
			order.ProviderUpdatedAt, order.SyncedAt, order.DeletedAt, raw).Scan(&orderID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err = q.Exec(ctx, `DELETE FROM order_items WHERE order_id=$1`, orderID); err != nil {
			return err
		}
		for _, item := range order.Items {
			if _, err = q.Exec(ctx, `INSERT INTO order_items
                (tenant_id,order_id,external_id,product_external_id,variant_external_id,sku,title,quantity,unit_price,total_price)
                VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, order.TenantID, orderID, item.ExternalID,
				item.ProductExternalID, item.VariantExternalID, item.SKU, item.Title, item.Quantity,
				item.UnitPrice.String(), item.TotalPrice.String()); err != nil {
				return err
			}
		}
		return nil
	})
}

// GetByExternalID returns one non-deleted order and its items.
func (r *OrderRepository) GetByExternalID(ctx context.Context, tenantID, connectionID uuid.UUID, externalID string) (commerce.Order, error) {
	return r.getOne(ctx, tenantID, "connection_id=$1 AND external_id=$2", connectionID, externalID)
}

// Get returns one non-deleted order with its items by local ID.
func (r *OrderRepository) Get(ctx context.Context, tenantID, id uuid.UUID) (commerce.Order, error) {
	return r.getOne(ctx, tenantID, "id=$1", id)
}

func (r *OrderRepository) getOne(ctx context.Context, tenantID uuid.UUID, predicate string, args ...any) (commerce.Order, error) {
	var order commerce.Order
	err := r.db.WithinTenant(ctx, tenantID, func(ctx context.Context, q Querier) error {
		if err := scanOrder(q.QueryRow(ctx, orderSelect+` WHERE `+predicate+` AND deleted_at IS NULL`, args...), &order); err != nil {
			return err
		}
		rows, err := q.Query(ctx, `SELECT id,external_id,coalesce(product_external_id,''),coalesce(variant_external_id,''),
            coalesce(sku,''),title,quantity,unit_price,total_price FROM order_items WHERE order_id=$1 ORDER BY id`, order.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item commerce.OrderItem
			if err = rows.Scan(&item.ID, &item.ExternalID, &item.ProductExternalID, &item.VariantExternalID,
				&item.SKU, &item.Title, &item.Quantity, &item.UnitPrice, &item.TotalPrice); err != nil {
				return err
			}
			order.Items = append(order.Items, item)
		}
		return rows.Err()
	})
	return order, err
}

// List returns orders newest-first using keyset pagination.
func (r *OrderRepository) List(ctx context.Context, tenantID uuid.UUID, query commerce.OrderQuery) (commerce.Page[commerce.Order], error) {
	if query.Limit < 1 || query.Limit > 250 {
		return commerce.Page[commerce.Order]{}, fmt.Errorf("limit must be between 1 and 250")
	}
	cursorTime, cursorID, hasCursor, err := decodeOrderCursor(query.Cursor)
	if err != nil {
		return commerce.Page[commerce.Order]{}, err
	}
	page := commerce.Page[commerce.Order]{}
	err = r.db.WithinTenant(ctx, tenantID, func(ctx context.Context, q Querier) error {
		rows, queryErr := q.Query(ctx, orderSelect+` WHERE connection_id=$1 AND deleted_at IS NULL
            AND (NOT $2 OR (ordered_at,id) < ($3,$4)) ORDER BY ordered_at DESC,id DESC LIMIT $5`,
			query.ConnectionID, hasCursor, cursorTime, cursorID, query.Limit+1)
		if queryErr != nil {
			return queryErr
		}
		defer rows.Close()
		for rows.Next() {
			var order commerce.Order
			if scanErr := scanOrder(rows, &order); scanErr != nil {
				return scanErr
			}
			page.Items = append(page.Items, order)
		}
		return rows.Err()
	})
	if err != nil {
		return commerce.Page[commerce.Order]{}, err
	}
	if len(page.Items) > query.Limit {
		page.Items = page.Items[:query.Limit]
		last := page.Items[len(page.Items)-1]
		page.NextCursor = encodeOrderCursor(last.OrderedAt, last.ID)
	}
	return page, nil
}

const orderSelect = `SELECT id,tenant_id,connection_id,external_id,order_number,status,
    coalesce(financial_status,''),coalesce(fulfillment_status,''),currency,subtotal,discount_total,tax_total,
    shipping_total,total,ordered_at,provider_updated_at,synced_at,deleted_at,raw_payload FROM orders`

func scanOrder(row rowScanner, order *commerce.Order) error {
	return row.Scan(&order.ID, &order.TenantID, &order.ConnectionID, &order.ExternalID, &order.OrderNumber,
		&order.Status, &order.FinancialStatus, &order.FulfillmentStatus, &order.Currency, &order.Subtotal,
		&order.DiscountTotal, &order.TaxTotal, &order.ShippingTotal, &order.Total, &order.OrderedAt,
		&order.ProviderUpdatedAt, &order.SyncedAt, &order.DeletedAt, &order.RawPayload)
}

type orderCursor struct {
	OrderedAt time.Time `json:"t"`
	ID        uuid.UUID `json:"i"`
}

func encodeOrderCursor(orderedAt time.Time, id uuid.UUID) string {
	encoded, _ := json.Marshal(orderCursor{OrderedAt: orderedAt, ID: id})
	return base64.RawURLEncoding.EncodeToString(encoded)
}

func decodeOrderCursor(raw string) (time.Time, uuid.UUID, bool, error) {
	if raw == "" {
		return time.Time{}, uuid.Nil, false, nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return time.Time{}, uuid.Nil, false, fmt.Errorf("invalid cursor: %w", err)
	}
	var cursor orderCursor
	if err = json.Unmarshal(decoded, &cursor); err != nil || cursor.ID == uuid.Nil || cursor.OrderedAt.IsZero() {
		return time.Time{}, uuid.Nil, false, fmt.Errorf("invalid cursor")
	}
	return cursor.OrderedAt, cursor.ID, true, nil
}
