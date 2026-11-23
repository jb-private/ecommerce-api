package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrZeroTenantID indicates that a tenant-scoped operation omitted its tenant.
var ErrZeroTenantID = errors.New("tenant ID must not be zero")

// Querier is the subset of pgx transaction operations used by repositories.
type Querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// WithinTenant runs fn in a transaction whose local tenant setting activates RLS.
func (db *DB) WithinTenant(ctx context.Context, tenantID uuid.UUID, fn func(context.Context, Querier) error) error {
	if tenantID == uuid.Nil {
		return ErrZeroTenantID
	}
	if db == nil || db.pool == nil {
		return errors.New("database is not open")
	}
	tx, err := db.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err = tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID.String()); err != nil {
		return err
	}
	if err = fn(ctx, tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
