// Command seed loads fictional demo data (see internal/seed). It refuses to
// run when APP_ENV=production.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/config"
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
	if cfg.IsProduction() {
		log.Error(seed.ErrProduction.Error())
		os.Exit(2)
	}
	ctx := context.Background()
	a, err := app.New(ctx, cfg, log)
	if err != nil {
		log.Error("start-up failed", "err", err)
		os.Exit(1)
	}
	defer a.Close()
	done, err := seed.Run(ctx, a)
	if err != nil {
		log.Error("seed failed", "err", err)
		os.Exit(1)
	}
	if !done {
		fmt.Println("Database already has a platform organisation; nothing seeded.")
		return
	}
	fmt.Println("Seeded fictional demo data. Members (placeholder identity-provider subjects):")
	for _, u := range seed.Users {
		fmt.Printf("  %-22s %-18s %s\n", u.Subject, u.Role, u.Org)
	}
	fmt.Println("To sign in as one, set its registry.actor.external_subject to your Supabase user id (see README).")
}
