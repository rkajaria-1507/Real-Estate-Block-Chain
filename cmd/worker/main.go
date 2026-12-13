// Command worker runs background jobs: ledger anchoring, the orphaned-object
// sweeper and expired-session cleanup. Several replicas may run; anchoring
// is guarded by a Postgres advisory lock.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/config"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/logging"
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

	g, gctx := errgroup.WithContext(ctx)
	w, closeFn, err := a.AnchorWorker()
	if err != nil {
		log.Error("anchor worker", "err", err)
		os.Exit(1)
	}
	defer closeFn()
	if w != nil {
		g.Go(func() error { return w.Run(gctx) })
	} else {
		log.Warn("ANCHOR_BACKEND=none: the ledger is not anchored anywhere")
	}
	g.Go(func() error {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			if res, err := a.Sweep(gctx); err != nil {
				log.Warn("sweep", "err", err)
			} else {
				log.Info("sweep", "result", res)
			}
			select {
			case <-gctx.Done():
				return nil
			case <-t.C:
			}
		}
	})
	if err := g.Wait(); err != nil {
		log.Error("worker stopped", "err", err)
		os.Exit(1)
	}
}
