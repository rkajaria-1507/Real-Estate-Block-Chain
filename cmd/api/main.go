// Command api serves the JSON API. With EMBEDDED_WORKER=true it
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
		done, err := seed.Run(ctx, a)
		switch {
		case db.PgCode(err) == db.CodeUniqueViolation:
			log.Info("demo seed: another instance seeded concurrently") // its base transaction won
		case errors.Is(err, seed.ErrIncomplete):
			// Serve anyway: exiting would only restart into the same state.
			log.Warn("demo seed incomplete", "err", err)
		case err != nil:
			log.Error("demo seed failed", "err", err)
			os.Exit(1)
		default:
			log.Info("demo seed", "seeded", done)
		}
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           a.Handler(httpapi.New(a).Routes()),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute, // upload parts on slow links
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
	}

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		log.Info("listening", "addr", cfg.HTTPAddr, "env", cfg.Env, "billing", cfg.BillingPolicy,
			"sharing", cfg.DocumentSharing, "witnesses", cfg.Anchor.Witnesses)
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
		w, err := a.AnchorWorker(ctx)
		if err != nil {
			log.Error("anchor worker", "err", a.Redactor().Redact(err))
			os.Exit(1)
		}
		if w != nil {
			g.Go(func() error { return w.Loop(gctx, cfg.AnchorInterval) })
		}
	}
	if err := g.Wait(); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}
