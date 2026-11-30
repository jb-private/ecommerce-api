package postgres

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

// StoreShopifyWebhook durably inserts one verified event per connection and event ID.
func (db *DB) StoreShopifyWebhook(ctx context.Context, shop, topic, eventID string, body json.RawMessage) error {
	var tenant, connection uuid.UUID
	if err := db.pool.QueryRow(ctx, `SELECT tenant_id,connection_id FROM public.lookup_shopify_webhook_connection($1)`, shop).Scan(&tenant, &connection); err != nil {
		return err
	}
	return db.WithinTenant(ctx, tenant, func(ctx context.Context, q Querier) error {
		_, err := q.Exec(ctx, `INSERT INTO webhook_inbox (tenant_id,connection_id,provider,topic,deduplication_key,payload)
  SELECT tenant_id,id,'shopify',$2,$3,$4 FROM commerce_connections WHERE id=$1 AND status IN ('pending','active','degraded')
  ON CONFLICT (tenant_id,connection_id,deduplication_key) DO NOTHING`, connection, topic, eventID, body)
		return err
	})
}
