// Command api runs the public commerce HTTP API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jb-private/ecommerce-api/internal/auth"
	"github.com/jb-private/ecommerce-api/internal/config"
	"github.com/jb-private/ecommerce-api/internal/httpapi"
	"github.com/jb-private/ecommerce-api/internal/provider/shopify"
	"github.com/jb-private/ecommerce-api/internal/secret"
	"github.com/jb-private/ecommerce-api/internal/store/postgres"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("api stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return errors.New("could not connect to application database")
	}
	defer db.Close()
	keys, err := secret.New(1, map[uint32][]byte{1: cfg.TokenKEK})
	if err != nil {
		return err
	}
	flow := httpapi.ShopifyOAuth{
		StoreWebhook: db.StoreShopifyWebhook,
		Reads: &httpapi.LocalReads{
			Catalog: postgres.NewCatalogRepository(db), Orders: postgres.NewOrderRepository(db),
			ProductStaleAfter: cfg.ProductStaleAfter, OrderStaleAfter: cfg.OrderStaleAfter,
		},
		Connections: postgres.NewConnectionRepository(db),
		Verifier:    auth.NewVerifier(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTAudience),
		ClientID:    cfg.Shopify.ClientID, ClientSecret: cfg.Shopify.ClientSecret,
		CallbackURL: strings.TrimRight(cfg.PublicBaseURL, "/") + "/v1/oauth/shopify/callback",
		SaveState:   db.SaveOAuthState, ConsumeState: db.ConsumeOAuthState, ReserveInstallation: db.ReserveShopifyInstallation,
		SaveInstallation: func(ctx context.Context, tenant uuid.UUID, shop string, token shopify.OfflineToken) error {
			return db.SaveShopifyInstallation(ctx, tenant, shop, token, keys)
		},
	}
	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.NewRouter(flow),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() { errCh <- server.ListenAndServe() }()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
