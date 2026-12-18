// Package sqlite implements store.Store with modernc SQLite via sqlc queries.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/sqlite"
	"github.com/dlukt/gobb/internal/store"
)

// Store implements store.Store over a SQLite database.
type Store struct {
	db *sql.DB
	q  *dbgen.Queries
}

// New wraps an open SQLite database.
func New(db *sql.DB) *Store {
	return &Store{db: db, q: dbgen.New(db)}
}

// NewTx wraps an existing SQLite transaction. The resulting store supports
// queries bound to that transaction and cannot start a nested transaction.
func NewTx(tx *sql.Tx) *Store {
	return &Store{q: dbgen.New(tx)}
}

func newWithQueries(db *sql.DB, q *dbgen.Queries) *Store {
	return &Store{db: db, q: q}
}

// WithTx runs fn with queries bound to a SQLite transaction.
func (s *Store) WithTx(ctx context.Context, fn func(tx store.Store) error) error {
	if s.db == nil {
		return errors.New("cannot start nested transaction on transaction-bound SQLite store")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(newWithQueries(s.db, s.q.WithTx(tx))); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	value, err := s.q.GetSetting(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", store.ErrNotFound
	}
	return value, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	return s.q.SetSetting(ctx, dbgen.SetSettingParams{
		Key:       key,
		Value:     value,
		UpdatedAt: time.Now().UTC(),
	})
}

func (s *Store) ListSettings(ctx context.Context) (map[string]string, error) {
	rows, err := s.q.ListSettings(ctx)
	if err != nil {
		return nil, err
	}
	settings := make(map[string]string, len(rows))
	for _, row := range rows {
		settings[row.Key] = row.Value
	}
	return settings, nil
}

func (s *Store) EnsureGroup(ctx context.Context, seed store.GroupSeed) (store.Group, error) {
	now := time.Now().UTC()
	group, err := s.q.EnsureGroup(ctx, dbgen.EnsureGroupParams{
		Name:        seed.Name,
		Slug:        seed.Slug,
		Description: seed.Description,
		IsSystem:    boolToInt64(seed.IsSystem),
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		return store.Group{}, err
	}
	return convertGroup(group), nil
}

func (s *Store) GetGroupBySlug(ctx context.Context, slug string) (store.Group, error) {
	group, err := s.q.GetGroupBySlug(ctx, slug)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Group{}, store.ErrNotFound
	}
	if err != nil {
		return store.Group{}, err
	}
	return convertGroup(group), nil
}

func (s *Store) ListGroups(ctx context.Context) ([]store.Group, error) {
	rows, err := s.q.ListGroups(ctx)
	if err != nil {
		return nil, err
	}
	groups := make([]store.Group, 0, len(rows))
	for _, row := range rows {
		groups = append(groups, convertGroup(row))
	}
	return groups, nil
}

func (s *Store) EnsureGlobalPermission(ctx context.Context, groupID int64, permission string) error {
	return s.q.EnsureGlobalPermission(ctx, dbgen.EnsureGlobalPermissionParams{
		GroupID:    groupID,
		Permission: permission,
	})
}

func (s *Store) ListGlobalPermissions(ctx context.Context, groupID int64) ([]string, error) {
	permissions, err := s.q.ListGlobalPermissions(ctx, groupID)
	if err != nil {
		return nil, err
	}
	if permissions == nil {
		return []string{}, nil
	}
	return permissions, nil
}

func (s *Store) EnsureUserGroup(ctx context.Context, userID string, groupID int64) error {
	return s.q.EnsureUserGroup(ctx, dbgen.EnsureUserGroupParams{
		UserID:    userID,
		GroupID:   groupID,
		CreatedAt: time.Now().UTC(),
	})
}

func (s *Store) ListUserGroups(ctx context.Context, userID string) ([]store.Group, error) {
	rows, err := s.q.ListUserGroups(ctx, userID)
	if err != nil {
		return nil, err
	}
	groups := make([]store.Group, 0, len(rows))
	for _, row := range rows {
		groups = append(groups, convertGroup(row))
	}
	return groups, nil
}

func (s *Store) InsertAudit(ctx context.Context, entry store.AuditEntry) (store.AuditEntry, error) {
	createdAt := entry.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	metadata := entry.Metadata
	if metadata == "" {
		metadata = "{}"
	}
	row, err := s.q.InsertAudit(ctx, dbgen.InsertAuditParams{
		ActorUserID: entry.ActorUserID,
		Action:      entry.Action,
		TargetType:  entry.TargetType,
		TargetID: sql.NullString{
			String: entry.TargetID,
			Valid:  entry.TargetID != "",
		},
		ForumID: sql.NullInt64{
			Int64: derefInt64(entry.ForumID),
			Valid: entry.ForumID != nil,
		},
		Metadata:  metadata,
		CreatedAt: createdAt,
	})
	if err != nil {
		return store.AuditEntry{}, err
	}
	return convertAudit(row), nil
}

func (s *Store) GetUserAuthState(ctx context.Context, userID string) (store.UserAuthState, error) {
	row, err := s.q.GetUserAuthState(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.UserAuthState{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserAuthState{}, err
	}
	return store.UserAuthState{
		Role:       row.Role,
		IsVerified: row.IsVerified != 0,
	}, nil
}

func (s *Store) LookupUsernames(ctx context.Context, userIDs []string) (map[string]string, error) {
	ids := uniqueNonEmptyStrings(userIDs)
	usernames := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return usernames, nil
	}
	rows, err := s.q.ListUsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		usernames[row.ID] = row.Username
	}
	return usernames, nil
}

func (s *Store) LookupUserSummaries(ctx context.Context, userIDs []string) (map[string]store.UserSummary, error) {
	ids := uniqueNonEmptyStrings(userIDs)
	summaries := make(map[string]store.UserSummary, len(ids))
	if len(ids) == 0 {
		return summaries, nil
	}
	rows, err := s.q.ListUserCardsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		joinedAt, err := time.Parse(time.RFC3339Nano, row.JoinedAt)
		if err != nil {
			return nil, fmt.Errorf("parse joined_at for user %q: %w", row.ID, err)
		}
		summaries[row.ID] = store.UserSummary{
			ID:            row.ID,
			Username:      row.Username,
			JoinedAt:      joinedAt.UTC(),
			PostCount:     row.PostCount,
			SignatureMD:   row.SignatureMd,
			SignatureHTML: row.SignatureHtml,
		}
	}
	return summaries, nil
}

func uniqueNonEmptyStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		unique = append(unique, value)
	}
	return unique
}

func convertGroup(group dbgen.Group) store.Group {
	return store.Group{
		ID:          group.ID,
		Name:        group.Name,
		Slug:        group.Slug,
		Description: group.Description,
		IsSystem:    group.IsSystem != 0,
		CreatedAt:   group.CreatedAt,
		UpdatedAt:   group.UpdatedAt,
	}
}

func convertAudit(row dbgen.AuditLog) store.AuditEntry {
	entry := store.AuditEntry{
		ID:          row.ID,
		ActorUserID: row.ActorUserID,
		Action:      row.Action,
		TargetType:  row.TargetType,
		Metadata:    row.Metadata,
		CreatedAt:   row.CreatedAt,
	}
	if row.TargetID.Valid {
		entry.TargetID = row.TargetID.String
	}
	if row.ForumID.Valid {
		forumID := row.ForumID.Int64
		entry.ForumID = &forumID
	}
	return entry
}

func boolToInt64(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

func derefInt64(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}
