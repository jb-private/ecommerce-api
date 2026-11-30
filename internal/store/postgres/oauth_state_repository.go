package postgres

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/google/uuid"
)

// SaveOAuthState stores the hash of an installation state in its tenant.
func (db *DB) SaveOAuthState(ctx context.Context, tenant uuid.UUID, actor, shop, state string, expires time.Time) error {
	hash := sha256.Sum256([]byte(state))
	return db.WithinTenant(ctx, tenant, func(ctx context.Context, q Querier) error {
		_, err := q.Exec(ctx, `INSERT INTO oauth_states (state_hash,tenant_id,actor_id,shop_domain,expires_at)
   VALUES ($1,$2,$3,$4,$5)`, hash[:], tenant, actor, shop, expires)
		return err
	})
}

// ConsumeOAuthState atomically marks a matching, unexpired state as used.
func (db *DB) ConsumeOAuthState(ctx context.Context, tenant uuid.UUID, shop, state string) (string, error) {
	hash := sha256.Sum256([]byte(state))
	var actor string
	err := db.WithinTenant(ctx, tenant, func(ctx context.Context, q Querier) error {
		return q.QueryRow(ctx, `UPDATE oauth_states SET consumed_at=now()
   WHERE state_hash=$1 AND shop_domain=$2 AND consumed_at IS NULL AND expires_at>now()
   RETURNING actor_id`, hash[:], shop).Scan(&actor)
	})
	return actor, err
}
