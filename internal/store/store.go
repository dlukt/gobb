// Package store defines the persistence interface used by gobb's services.
package store

import (
	"context"
	"errors"
	"time"
)

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("not found")

// Group is a forum permission group.
type Group struct {
	ID          int64
	Name        string
	Slug        string
	Description string
	IsSystem    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// GroupSeed describes a group to create if its slug does not exist yet.
type GroupSeed struct {
	Name        string
	Slug        string
	Description string
	IsSystem    bool
}

// AuditEntry is an administrative or moderation action record.
type AuditEntry struct {
	ID          int64
	ActorUserID string
	Action      string
	TargetType  string
	// TargetID is stored as SQL NULL when empty.
	TargetID string
	ForumID  *int64
	// Metadata is a JSON object string.
	Metadata  string
	CreatedAt time.Time
}

// Store is the dialect-independent persistence interface. WithTx runs fn with a
// Store bound to the same transaction; returning an error rolls back.
type Store interface {
	WithTx(ctx context.Context, fn func(tx Store) error) error

	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	ListSettings(ctx context.Context) (map[string]string, error)

	EnsureGroup(ctx context.Context, seed GroupSeed) (Group, error)
	GetGroupBySlug(ctx context.Context, slug string) (Group, error)
	ListGroups(ctx context.Context) ([]Group, error)
	EnsureGlobalPermission(ctx context.Context, groupID int64, permission string) error
	ListGlobalPermissions(ctx context.Context, groupID int64) ([]string, error)

	EnsureUserGroup(ctx context.Context, userID string, groupID int64) error
	ListUserGroups(ctx context.Context, userID string) ([]Group, error)

	InsertAudit(ctx context.Context, entry AuditEntry) (AuditEntry, error)
}
