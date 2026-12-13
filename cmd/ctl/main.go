// Command ctl holds operator tasks that must not be reachable over HTTP.
//
//	ctl grant-platform-admin --subject <uuid> --email <email> --name <name>
//
// links a Supabase Auth user to the platform organisation as
// platform_admin (creating that organisation on an empty database). It is
// how the first administrator exists: nobody can invite them. It reads
// DATABASE_URL and needs no other configuration.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/iam"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

func usage() {
	fmt.Fprintln(os.Stderr, "usage: ctl grant-platform-admin --subject <supabase user id> --email <email> --name <display name>")
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "grant-platform-admin":
		fs := flag.NewFlagSet("grant-platform-admin", flag.ExitOnError)
		subject := fs.String("subject", "", "Supabase Auth user id (the JWT sub claim)")
		email := fs.String("email", "", "the user's email")
		name := fs.String("name", "", "display name")
		_ = fs.Parse(os.Args[2:])
		if err := grant(*subject, *email, *name); err != nil {
			fmt.Fprintln(os.Stderr, "grant-platform-admin:", err)
			os.Exit(1)
		}
	default:
		usage()
	}
}

func grant(subject, email, name string) error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return fmt.Errorf("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := db.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	id, err := iam.GrantPlatformAdmin(ctx, pool, subject, email, name)
	if err != nil {
		return err
	}
	fmt.Printf("platform_admin actor %s is linked to subject %s\n", id, subject)
	fmt.Println("They must enrol a second factor (TOTP) before the API accepts them (MFA_REQUIRED).")
	return nil
}
