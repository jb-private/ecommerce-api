package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// WorkerJob contains the tenant and lease required to process a job.
type WorkerJob struct {
	Tenant, ID, Connection        uuid.UUID
	Lease, Resource, Kind, Cursor string
	Attempts                      int
}

// ClaimWorkerJob leases one ready job without opening cross-tenant access to its payload.
func (db *DB) ClaimWorkerJob(ctx context.Context) (WorkerJob, error) {
	job := WorkerJob{Lease: uuid.NewString()}
	err := db.pool.QueryRow(ctx, `SELECT tenant_id,job_id FROM public.claim_sync_job($1)`, job.Lease).Scan(&job.Tenant, &job.ID)
	if err != nil {
		return job, err
	}
	err = db.WithinTenant(ctx, job.Tenant, func(ctx context.Context, q Querier) error {
		return q.QueryRow(ctx, `SELECT connection_id,resource_type,sync_type,coalesce(cursor,''),attempts
   FROM sync_jobs WHERE id=$1 AND lease_owner=$2 AND status='running'`, job.ID, job.Lease).
			Scan(&job.Connection, &job.Resource, &job.Kind, &job.Cursor, &job.Attempts)
	})
	return job, err
}

// FinishWorkerPage commits priority-preserving progress or a bounded retry.
func (db *DB) FinishWorkerPage(ctx context.Context, job WorkerJob, next string, failed bool) error {
	status, reason := "succeeded", ""
	delay := 0
	switch {
	case failed:
		next, reason = job.Cursor, "provider synchronization failed"
		status = "failed"
		if job.Attempts < 5 {
			status = "pending"
			delay = 1 << job.Attempts
		}
	case next != "":
		status = "pending"
	}
	return db.WithinTenant(ctx, job.Tenant, func(ctx context.Context, q Querier) error {
		if job.Kind == "initial" && (status == "succeeded" || status == "failed") {
			var locked uuid.UUID
			if err := q.QueryRow(ctx, `SELECT id FROM commerce_connections WHERE id=$1 AND status='pending' FOR UPDATE`, job.Connection).Scan(&locked); err != nil {
				return err
			}
		}
		tag, err := q.Exec(ctx, `UPDATE sync_jobs SET status=$3,cursor=nullif($4,''),last_error=nullif($5,''),
   attempts=CASE WHEN $5='' THEN 0 ELSE attempts END,scheduled_at=now()+make_interval(secs=>$6::double precision),
   completed_at=CASE WHEN $3 IN ('failed','succeeded') THEN now() END,lease_owner=NULL,lease_expires_at=NULL,updated_at=now()
   WHERE id=$1 AND lease_owner=$2 AND status='running' AND lease_expires_at>now()`, job.ID, job.Lease, status, next, reason, delay)
		if err == nil && tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		if err != nil || job.Kind != "initial" || (status != "succeeded" && status != "failed") {
			return err
		}
		return updateInitialConnection(ctx, q, job)
	})
}

func updateInitialConnection(ctx context.Context, q Querier, job WorkerJob) error {
	var active bool
	if err := q.QueryRow(ctx, `UPDATE commerce_connections c SET
	 status=CASE WHEN EXISTS (SELECT 1 FROM sync_jobs j WHERE j.connection_id=c.id AND j.sync_type='initial'
	  AND j.created_at>=c.installed_at AND j.status='failed') THEN 'error' ELSE 'active' END,updated_at=now()
	 WHERE c.id=$1 AND c.status='pending'
	 AND NOT EXISTS (SELECT 1 FROM sync_jobs j WHERE j.connection_id=c.id AND j.sync_type='initial'
	  AND j.created_at>=c.installed_at AND j.status IN ('pending','running'))
	 RETURNING status='active'`, job.Connection).Scan(&active); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if !active {
		return nil
	}
	_, err := q.Exec(ctx, `INSERT INTO provider_capabilities (tenant_id,connection_id,capability,enabled,available,unavailable_reason)
	SELECT c.tenant_id,c.id,f.capability,f.scope=ANY(c.granted_scopes),f.scope=ANY(c.granted_scopes),
	 CASE WHEN NOT f.scope=ANY(c.granted_scopes) THEN 'missing Shopify scope' END
	FROM commerce_connections c CROSS JOIN (VALUES ('product.read','read_products'),('product.search','read_products'),('order.read','read_orders')) f(capability,scope)
	WHERE c.id=$1
	ON CONFLICT (tenant_id,connection_id,capability) DO UPDATE SET
	 available=EXCLUDED.available,unavailable_reason=EXCLUDED.unavailable_reason,updated_at=now()`, job.Connection)
	return err
}
