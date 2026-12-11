// Command api serves the portal and the JSON API. With EMBEDDED_WORKER=true it
// also runs the anchoring worker in-process (convenient for a one-container
// demo; run cmd/worker separately in production).
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpapi"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/config"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/logging"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/seed"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/web"
)

func main() {
	cfg, err := config.Load()
	log := logging.New(cfg.Env)
	if err != nil {
		log.Error("invalid configuration", "err", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := app.New(ctx, cfg, log)
	if err != nil {
		log.Error("start-up failed", "err", err)
		os.Exit(1)
	}
	defer a.Close()

	if cfg.DemoAutoSeed {
		// seed.Run is a no-op once the demo organisation exists, and the
		// unique platform organisation stops two cold starts both seeding.
		password := os.Getenv("SEED_PASSWORD")
		if password == "" {
			password = "demo-password-2026"
		}
		done, err := seed.Run(ctx, a, password)
		switch {
		case db.PgCode(err) == db.CodeUniqueViolation:
			log.Info("demo seed: another instance seeded concurrently") // its base transaction won
		case err != nil:
			log.Error("demo seed failed", "err", err)
			os.Exit(1)
		default:
			log.Info("demo seed", "seeded", done)
		}
	}

	pages, err := web.New(a)
	if err != nil {
		log.Error("templates", "err", err)
		os.Exit(1)
	}
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           a.Handler(httpapi.New(a).Routes(), pages.Routes()),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute, // uploads
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		log.Info("listening", "addr", cfg.HTTPAddr, "env", cfg.Env, "billing", cfg.BillingPolicy,
			"sharing", cfg.DocumentSharing, "anchor", cfg.AnchorBackend)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	g.Go(func() error {
		<-gctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	})
	if cfg.EmbeddedWorker {
		w, closeFn, err := a.AnchorWorker()
		if err != nil {
			log.Error("anchor worker", "err", err)
			os.Exit(1)
		}
		defer closeFn()
		if w != nil {
			g.Go(func() error { return w.Run(gctx) })
		}
	}
	if err := g.Wait(); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}
