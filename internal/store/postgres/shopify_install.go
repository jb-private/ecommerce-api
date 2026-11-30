package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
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
   granted_scopes=$3, installed_at=now(), disconnected_at=NULL, status='pending' WHERE id=$1`,
			id, encrypted, strings.Split(token.Scope, ","))
		if err != nil {
			return err
		}
		if _, err = q.Exec(ctx, `UPDATE sync_jobs SET status='cancelled',completed_at=now(),
		 lease_owner=NULL,lease_expires_at=NULL,updated_at=now()
		 WHERE connection_id=$1 AND status IN ('pending','running')`, id); err != nil {
			return err
		}
		if _, err = q.Exec(ctx, `UPDATE provider_capabilities SET available=false,unavailable_reason='initial synchronization pending',updated_at=now()
		  WHERE connection_id=$1`, id); err != nil {
			return err
		}
		for _, pair := range []struct{ scope, resource string }{{"read_products", "product"}, {"read_orders", "order"}} {
			if !slices.Contains(strings.Split(token.Scope, ","), pair.scope) {
				continue
			}
			if _, err = q.Exec(ctx, `INSERT INTO sync_jobs (tenant_id,connection_id,resource_type,sync_type)
			 VALUES ($1,$2,$3,'initial') ON CONFLICT DO NOTHING`, tenant, id, pair.resource); err != nil {
				return err
			}
		}
		return nil
	})
}

// WorkerShopifyToken obtains current credentials and serializes refresh token rotation.
func (db *DB) WorkerShopifyToken(ctx context.Context, job WorkerJob, keys secret.Store, clientID, clientSecret string) (shop, token string, err error) {
	err = db.WithinTenant(ctx, job.Tenant, func(ctx context.Context, q Querier) error {
		var ciphertext []byte
		if err := q.QueryRow(ctx, `SELECT shop_domain,access_token_ciphertext FROM commerce_connections
   WHERE id=$1 AND provider='shopify' AND status IN ('pending','active','degraded') FOR UPDATE`, job.Connection).Scan(&shop, &ciphertext); err != nil {
			return err
		}
		binding := secret.Binding{Tenant: job.Tenant.String(), Connection: job.Connection.String(), Provider: "shopify"}
		raw, err := keys.DecryptToken(binding, ciphertext)
		if err != nil {
			return err
		}
		var saved struct {
			shopify.OfflineToken
			IssuedAt time.Time `json:"issued_at"`
		}
		if err = json.Unmarshal([]byte(raw), &saved); err != nil {
			return err
		}
		now := time.Now().UTC()
		if !now.Add(time.Minute).Before(saved.IssuedAt.Add(time.Duration(saved.ExpiresIn) * time.Second)) {
			if !now.Before(saved.IssuedAt.Add(time.Duration(saved.RefreshTokenExpiresIn) * time.Second)) {
				return errors.New("offline credential expired")
			}
			saved.OfflineToken, err = shopify.RefreshOfflineToken(ctx, nil, shop, clientID, clientSecret, saved.RefreshToken)
			if err != nil {
				return err
			}
			saved.IssuedAt = now
			encoded, err := json.Marshal(saved)
			if err != nil {
				return err
			}
			defer clear(encoded)
			encrypted, err := keys.EncryptToken(binding, string(encoded))
			if err != nil {
				return err
			}
			if _, err = q.Exec(ctx, `UPDATE commerce_connections SET access_token_ciphertext=$2,updated_at=now() WHERE id=$1`, job.Connection, encrypted); err != nil {
				return err
			}
		}
		token = saved.AccessToken
		return nil
	})
	return shop, token, err
}
