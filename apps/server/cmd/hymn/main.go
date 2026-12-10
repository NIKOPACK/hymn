// Command hymn runs the Hymn control plane server and embedded web shell.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/hymn-dev/hymn/apps/server/internal/api"
	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/config"
	"github.com/hymn-dev/hymn/apps/server/internal/platform/httpserver"
	"github.com/hymn-dev/hymn/apps/server/internal/store"
	"github.com/hymn-dev/hymn/apps/server/internal/webui"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "ide-tunnel" {
		if err := runIDETunnelCLI(os.Args[2:]); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "hymn ide-tunnel: %v\n", err)
			os.Exit(1)
		}
		return
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}

func runIDETunnelCLI(args []string) error {
	fs := flag.NewFlagSet("ide-tunnel", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	tunnelURL := fs.String("url", "", "Hymn workspace IDE tunnel URL")
	if err := fs.Parse(args); err != nil {
		return err
	}
	token := strings.TrimSpace(os.Getenv("HYMN_IDE_TOKEN"))
	if strings.TrimSpace(*tunnelURL) == "" {
		return errors.New("--url is required")
	}
	if token == "" {
		return errors.New("HYMN_IDE_TOKEN environment variable is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return api.RunIDEBridgeTunnelClient(ctx, *tunnelURL, token, os.Stdin, os.Stdout)
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var sealer crypto.Sealer
	if cfg.MasterKey != "" {
		sealer, err = crypto.NewAESGCMSealer(cfg.MasterKey)
		if err != nil {
			return err
		}
	}
	var pool *pgxpool.Pool
	if cfg.DatabaseURL == "" {
		logger.Warn("HYMN_DATABASE_URL is empty; running without database and skipping migrations")
	} else {
		pool, err = pgxpool.New(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()

		if err := store.MigrateWithSealer(ctx, pool, sealer); err != nil {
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
		Sealer:                    sealer,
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
		ReadTimeout:       60 * time.Second,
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
