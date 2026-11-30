package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jb-private/ecommerce-api/internal/commerce"
)

// List returns the connections visible to the authenticated tenant.
func (r *ConnectionRepository) List(ctx context.Context, tenant uuid.UUID) ([]commerce.Connection, error) {
	result := make([]commerce.Connection, 0)
	err := r.db.WithinTenant(ctx, tenant, func(ctx context.Context, q Querier) error {
		rows, err := q.Query(ctx, `SELECT id,tenant_id,provider,external_shop_id,shop_domain,status,granted_scopes FROM commerce_connections ORDER BY id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c commerce.Connection
			if err = rows.Scan(&c.ID, &c.TenantID, &c.Provider, &c.ExternalShopID, &c.ShopDomain, &c.Status, &c.GrantedScopes); err != nil {
				return err
			}
			result = append(result, c)
		}
		return rows.Err()
	})
	return result, err
}

// Disconnect blocks local use of a connection and clears its credentials.
func (r *ConnectionRepository) Disconnect(ctx context.Context, tenant, id uuid.UUID) error {
	return r.db.WithinTenant(ctx, tenant, func(ctx context.Context, q Querier) error {
		tag, err := q.Exec(ctx, `UPDATE commerce_connections SET status='revoked', access_token_ciphertext=NULL,
   token_key_version=NULL, disconnected_at=coalesce(disconnected_at,now()), updated_at=now() WHERE id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		if _, err = q.Exec(ctx, `UPDATE provider_capabilities SET available=false, unavailable_reason='connection revoked', updated_at=now() WHERE connection_id=$1`, id); err != nil {
			return err
		}
		_, err = q.Exec(ctx, `UPDATE sync_jobs SET status='cancelled', completed_at=now() WHERE connection_id=$1 AND status IN ('pending','running')`, id)
		return err
	})
}

// ConnectionRepository stores tenant provider connections and capabilities.
type ConnectionRepository struct{ db *DB }

// NewConnectionRepository creates a PostgreSQL connection repository.
func NewConnectionRepository(db *DB) *ConnectionRepository { return &ConnectionRepository{db: db} }

// Get returns one tenant-owned connection.
func (r *ConnectionRepository) Get(ctx context.Context, tenantID, connectionID uuid.UUID) (commerce.Connection, error) {
	var connection commerce.Connection
	err := r.db.WithinTenant(ctx, tenantID, func(ctx context.Context, q Querier) error {
		return q.QueryRow(ctx, `SELECT id,tenant_id,provider,external_shop_id,shop_domain,status,granted_scopes
            FROM commerce_connections WHERE id=$1`, connectionID).Scan(&connection.ID, &connection.TenantID,
			&connection.Provider, &connection.ExternalShopID, &connection.ShopDomain, &connection.Status, &connection.GrantedScopes)
	})
	return connection, err
}

// ReplaceCapabilities atomically replaces all capability states for a connection.
func (r *ConnectionRepository) ReplaceCapabilities(ctx context.Context, tenantID, connectionID uuid.UUID, states map[commerce.Capability]commerce.CapabilityState) error {
	return r.db.WithinTenant(ctx, tenantID, func(ctx context.Context, q Querier) error {
		if _, err := q.Exec(ctx, `DELETE FROM provider_capabilities WHERE connection_id=$1`, connectionID); err != nil {
			return err
		}
		for capability, state := range states {
			if _, err := q.Exec(ctx, `INSERT INTO provider_capabilities
                    (tenant_id,connection_id,capability,enabled,available,unavailable_reason) VALUES($1,$2,$3,$4,$5,$6)`,
				tenantID, connectionID, capability, state.Enabled, state.Available, nullableString(state.UnavailableReason)); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListCapabilities returns capability state keyed by identifier.
func (r *ConnectionRepository) ListCapabilities(ctx context.Context, tenantID, connectionID uuid.UUID) (map[commerce.Capability]commerce.CapabilityState, error) {
	result := make(map[commerce.Capability]commerce.CapabilityState)
	err := r.db.WithinTenant(ctx, tenantID, func(ctx context.Context, q Querier) error {
		rows, err := q.Query(ctx, `SELECT capability,enabled,available,coalesce(unavailable_reason,'')
            FROM provider_capabilities WHERE connection_id=$1`, connectionID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var capability commerce.Capability
			var state commerce.CapabilityState
			if err = rows.Scan(&capability, &state.Enabled, &state.Available, &state.UnavailableReason); err != nil {
				return err
			}
			result[capability] = state
		}
		return rows.Err()
	})
	return result, err
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}
