//go:build tools

// Package tools pins dependencies that are not yet imported by application code
// so `go mod tidy` keeps the versions selected for upcoming milestones.
package tools

import (
	_ "github.com/microcosm-cc/bluemonday"
	_ "github.com/yuin/goldmark"
)
