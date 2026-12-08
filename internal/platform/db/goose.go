package db

import (
	"io/fs"

	"github.com/pressly/goose/v3/lock"

	"github.com/rkajaria-1507/real-estate-block-chain/db"
)

func mustSub() fs.FS {
	sub, err := fs.Sub(db.Migrations, "migrations")
	if err != nil {
		panic(err) // embedded path is fixed at compile time
	}
	return sub
}

func mustLocker() lock.SessionLocker {
	l, err := lock.NewPostgresSessionLocker()
	if err != nil {
		panic(err)
	}
	return l
}
