// Package db embeds database migrations and schema assets for gobb.
package db

import "embed"

// Migrations contains goose SQL migrations for each supported dialect under
// migrations/{postgres,sqlite}.
//
//go:embed migrations/postgres/*.sql migrations/sqlite/*.sql
var Migrations embed.FS
