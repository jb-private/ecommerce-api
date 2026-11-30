package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jb-private/ecommerce-api/internal/provider/shopify"
	"github.com/jb-private/ecommerce-api/internal/secret"
)

// ReserveShopifyInstallation prevents another tenant from exchanging a code for this shop.
func (db *DB) ReserveShopifyInstallation(ctx context.Context, tenant uuid.UUID, shop string) error {
	return db.WithinTenant(ctx, tenant, func(ctx context.Context, q Querier) error {
		_, err := q.Exec(ctx, `INSERT INTO commerce_connections (tenant_id,provider,external_shop_id,shop_domain,status)
   VALUES ($1,'shopify',$2,$2,'pending') ON CONFLICT (tenant_id,provider,external_shop_id) DO NOTHING`, tenant, shop)
		return err
	})
}

// SaveShopifyInstallation commits encrypted credentials for a pending connection.
func (db *DB) SaveShopifyInstallation(ctx context.Context, tenant uuid.UUID, shop string, token shopify.OfflineToken, keys secret.Store) error {
	now := time.Now().UTC()
	payload, err := json.Marshal(struct {
		shopify.OfflineToken
		IssuedAt time.Time `json:"issued_at"`
	}{token, now})
	if err != nil {
		return err
	}
	defer clear(payload)
	return db.WithinTenant(ctx, tenant, func(ctx context.Context, q Querier) error {
		var id uuid.UUID
		err := q.QueryRow(ctx, `INSERT INTO commerce_connections
      (tenant_id,provider,external_shop_id,shop_domain,status)
      VALUES ($1,'shopify',$2,$2,'pending')
      ON CONFLICT (tenant_id,provider,external_shop_id)
      DO UPDATE SET updated_at=now() RETURNING id`, tenant, shop).Scan(&id)
		if err != nil {
			return err
		}
		encrypted, err := keys.EncryptToken(secret.Binding{Tenant: tenant.String(), Connection: id.String(), Provider: "shopify"}, string(payload))
		if err != nil {
			return err
		}
		_, err = q.Exec(ctx, `UPDATE commerce_connections SET access_token_ciphertext=$2, token_key_version=1,
   granted_scopes=$3, installed_at=$4, disconnected_at=NULL, status='pending' WHERE id=$1`,
			id, encrypted, strings.Split(token.Scope, ","), now)
		return err
	})
}
