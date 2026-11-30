// Command worker runs asynchronous synchronization jobs.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jb-private/ecommerce-api/internal/config"
	"github.com/jb-private/ecommerce-api/internal/provider/shopify"
	"github.com/jb-private/ecommerce-api/internal/secret"
	"github.com/jb-private/ecommerce-api/internal/store/postgres"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err == nil {
		err = run(ctx, cfg)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config.Config) error {
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return errors.New("could not connect to application database")
	}
	defer db.Close()
	keys, err := secret.New(1, map[uint32][]byte{1: cfg.TokenKEK})
	if err != nil {
		return err
	}
	if cfg.JobPollInterval <= 0 {
		return errors.New("invalid worker poll interval")
	}
	catalog, orders := postgres.NewCatalogRepository(db), postgres.NewOrderRepository(db)
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
		claimCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		job, err := db.ClaimWorkerJob(claimCtx)
		cancel()
		if err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				slog.Warn("sync job claim failed")
			}
			timer.Reset(cfg.JobPollInterval)
			continue
		}
		jobCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
		next, err := processPage(jobCtx, db, cfg, keys, job, catalog, orders)
		cancel()
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		if finishErr := db.FinishWorkerPage(finishCtx, job, next, err != nil); finishErr != nil {
			slog.Warn("sync job progress could not be recorded", "job_id", job.ID)
		}
		cancel()
		timer.Reset(0)
	}
}

func processPage(ctx context.Context, db *postgres.DB, cfg config.Config, keys secret.Store, job postgres.WorkerJob, catalog *postgres.CatalogRepository, orders *postgres.OrderRepository) (string, error) {
	if job.Kind != "initial" && job.Kind != "reconciliation" {
		return "", errors.New("unsupported sync job kind")
	}
	connection, err := postgres.NewConnectionRepository(db).Get(ctx, job.Tenant, job.Connection)
	if err != nil {
		return "", err
	}
	shop, token, err := db.WorkerShopifyToken(ctx, job, keys, cfg.Shopify.ClientID, cfg.Shopify.ClientSecret)
	if err != nil {
		return "", err
	}
	adapter := shopify.Catalog{Shop: shop, Version: cfg.Shopify.APIVersion, Token: token}
	switch job.Resource {
	case "product":
		page, err := adapter.Page(ctx, connection, job.Cursor)
		if err != nil {
			return "", err
		}
		for _, item := range page.Items {
			if err = catalog.Upsert(ctx, item); err != nil {
				return "", err
			}
		}
		return page.NextCursor, nil
	case "order":
		page, err := adapter.OrdersPage(ctx, connection, job.Cursor)
		if err != nil {
			return "", err
		}
		for _, item := range page.Items {
			if err = orders.Upsert(ctx, item); err != nil {
				return "", err
			}
		}
		return page.NextCursor, nil
	default:
		return "", errors.New("unsupported sync job resource")
	}
}
