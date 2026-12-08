// Package db embeds the SQL migrations so the binary can migrate itself.
package db

import "embed"

// Migrations holds the goose SQL files. Migrations are forward-only: once a
// file is merged it is never edited; a fix is a new file.
//
//go:embed migrations/*.sql
var Migrations embed.FS
