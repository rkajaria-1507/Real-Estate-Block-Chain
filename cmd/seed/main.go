// Command seed loads fictional demo data (see internal/seed). Refuses to run
// in production unless SEED_PASSWORD is set explicitly.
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
	password := os.Getenv("SEED_PASSWORD")
	if password == "" {
		if cfg.IsProduction() {
			log.Error("set SEED_PASSWORD to seed a production database (better: do not)")
			os.Exit(2)
		}
		password = "demo-password-2026"
	}
	ctx := context.Background()
	a, err := app.New(ctx, cfg, log)
	if err != nil {
		log.Error("start-up failed", "err", err)
		os.Exit(1)
	}
	defer a.Close()
	done, err := seed.Run(ctx, a, password)
	if err != nil {
		log.Error("seed failed", "err", err)
		os.Exit(1)
	}
	if !done {
		fmt.Println("Database already has a platform organisation; nothing seeded.")
		return
	}
	fmt.Println("Seeded fictional demo data. Log in with any of these (password:", password+"):")
	for _, u := range seed.Users {
		fmt.Printf("  %-24s %s\n", u.Email, u.Role)
	}
}
