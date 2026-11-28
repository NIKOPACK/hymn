// Command hymn runs the Hymn control plane server and embedded web shell.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/httpserver"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
	"github.com/hymn-dev/hymn/apps/server/internal/webui"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var pool *pgxpool.Pool
	if cfg.DatabaseURL == "" {
		logger.Warn("HYMN_DATABASE_URL is empty; running without database and skipping migrations")
	} else {
		pool, err = pgxpool.New(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()

		if err := store.Migrate(ctx, pool); err != nil {
			return err
		}
		logger.Info("database migrations applied")
	}

	srv := api.NewServer(api.ServerOptions{
		Domain:                    cfg.Domain,
		Version:                   cfg.Version,
		Pool:                      pool,
		RegistrationMode:          cfg.RegistrationMode,
		LiteLLMBaseURL:            cfg.LiteLLMBaseURL,
		LiteLLMAllowedURLs:        cfg.LiteLLMAllowedURLs,
		LiteLLMMasterKey:          cfg.LiteLLMMasterKey,
		MasterKey:                 cfg.MasterKey,
		CoderAccessURL:            cfg.CoderAccessURL,
		CoderSessionToken:         cfg.CoderSessionToken,
		CoderTemplateID:           cfg.CoderTemplateID,
		CoderTemplateName:         cfg.CoderTemplateName,
		ForgejoBaseURL:            cfg.ForgejoBaseURL,
		WorkspaceMaxTotalMemoryMB: cfg.WorkspaceMaxTotalMemoryMB,
		SessionTTL:                cfg.SessionTTL,
		TrustedOrigins:            cfg.TrustedOrigins,
	})
	apiHandler := api.NewHTTPHandler(srv)

	if cfg.DatabaseURL != "" && cfg.CoderAccessURL != "" {
		go runWorkspaceIdleSweeper(ctx, srv, logger)
	}

	rootHandler := httpserver.NewWithDomain(cfg.Domain, apiHandler, webui.Handler(), logger)
	srvHTTP := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           rootHandler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("hymn server listening", "addr", cfg.HTTPAddr, "registration_mode", cfg.RegistrationMode)
		if err := srvHTTP.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutting down hymn server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srvHTTP.Shutdown(shutdownCtx)
	case serveErr := <-errCh:
		return serveErr
	}
}

func runWorkspaceIdleSweeper(ctx context.Context, srv *api.Server, logger *slog.Logger) {
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			slept, err := srv.SweepIdleWorkspaces(ctx, now.UTC())
			if err != nil {
				logger.Warn("idle workspace sweep failed", "error", err)
				continue
			}
			if len(slept) > 0 {
				logger.Info("slept idle workspaces", "count", len(slept), "workspace_ids", slept)
			}
		}
	}
}
