//go:build integration

package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestWorkerActivatesOnlyAfterInitialJobsFinish(t *testing.T) {
	db, tenant, connection := setupRepositoryDB(t)
	err := db.WithinTenant(t.Context(), tenant, func(ctx context.Context, q Querier) error {
		if _, err := q.Exec(ctx, `UPDATE commerce_connections SET status='pending',installed_at=now(),granted_scopes=ARRAY['read_products','read_orders'] WHERE id=$1`, connection); err != nil {
			return err
		}
		_, err := q.Exec(ctx, `INSERT INTO sync_jobs (tenant_id,connection_id,resource_type,sync_type)
   VALUES ($1,$2,'product','initial'),($1,$2,'order','initial')`, tenant, connection)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewConnectionRepository(db)
	for _, expected := range []string{"pending", "active"} {
		job, err := db.ClaimWorkerJob(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if job.Tenant != tenant || job.Connection != connection || job.ID == uuid.Nil {
			t.Fatal("incorrect job claim")
		}
		if err = db.FinishWorkerPage(t.Context(), job, "", false); err != nil {
			t.Fatal(err)
		}
		c, err := repo.Get(t.Context(), tenant, connection)
		if err != nil || c.Status != expected {
			t.Fatalf("status %q, expected %q: %v", c.Status, expected, err)
		}
	}
	caps, err := repo.ListCapabilities(t.Context(), tenant, connection)
	if err != nil || !caps["product.read"].Available || !caps["order.read"].Available {
		t.Fatalf("capabilities not activated: %v", err)
	}
}
