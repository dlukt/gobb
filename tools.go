//go:build tools

// Package tools pins dependencies that are not yet imported by application code
// so `go mod tidy` keeps the versions selected for upcoming milestones.
package tools

import (
	_ "github.com/deicod/auth"
	_ "github.com/deicod/auth/core"
	_ "github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/microcosm-cc/bluemonday"
	_ "github.com/pressly/goose/v3"
	_ "github.com/yuin/goldmark"
	_ "modernc.org/sqlite"
)
