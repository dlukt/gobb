// Package postgres implements store.Store with pgx via sqlc queries.
package postgres

import (
	"context"
	"errors"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/postgres"
	"github.com/dlukt/gobb/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store implements store.Store over a pgx connection pool.
type Store struct {
	pool *pgxpool.Pool
	q    *dbgen.Queries
}

// New wraps an open pgx pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, q: dbgen.New(pool)}
}

// NewTx wraps an existing pgx transaction. The resulting store supports queries
// bound to that transaction and cannot start a nested transaction.
func NewTx(tx pgx.Tx) *Store {
	return &Store{q: dbgen.New(tx)}
}

func newWithQueries(pool *pgxpool.Pool, q *dbgen.Queries) *Store {
	return &Store{pool: pool, q: q}
}

// WithTx runs fn with queries bound to a pgx transaction.
func (s *Store) WithTx(ctx context.Context, fn func(tx store.Store) error) error {
	if s.pool == nil {
		return errors.New("cannot start nested transaction on transaction-bound Postgres store")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(rollbackCtx)
	}()
	if err := fn(newWithQueries(s.pool, s.q.WithTx(tx))); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	value, err := s.q.GetSetting(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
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
		IsSystem:    seed.IsSystem,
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
	if errors.Is(err, pgx.ErrNoRows) {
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
	uid, err := uuid.Parse(userID)
	if err != nil {
		return err
	}
	return s.q.EnsureUserGroup(ctx, dbgen.EnsureUserGroupParams{
		UserID:    uid,
		GroupID:   groupID,
		CreatedAt: time.Now().UTC(),
	})
}

func (s *Store) ListUserGroups(ctx context.Context, userID string) ([]store.Group, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListUserGroups(ctx, uid)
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
	actorID, err := uuid.Parse(entry.ActorUserID)
	if err != nil {
		return store.AuditEntry{}, err
	}
	createdAt := entry.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	metadata := entry.Metadata
	if metadata == "" {
		metadata = "{}"
	}
	row, err := s.q.InsertAudit(ctx, dbgen.InsertAuditParams{
		ActorUserID: actorID,
		Action:      entry.Action,
		TargetType:  entry.TargetType,
		TargetID: pgtype.Text{
			String: entry.TargetID,
			Valid:  entry.TargetID != "",
		},
		ForumID: pgtype.Int8{
			Int64: derefInt64(entry.ForumID),
			Valid: entry.ForumID != nil,
		},
		Metadata:  []byte(metadata),
		CreatedAt: createdAt,
	})
	if err != nil {
		return store.AuditEntry{}, err
	}
	return convertAudit(row), nil
}

func (s *Store) GetUserAuthState(ctx context.Context, userID string) (store.UserAuthState, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.UserAuthState{}, err
	}
	row, err := s.q.GetUserAuthState(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.UserAuthState{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserAuthState{}, err
	}
	return store.UserAuthState{
		Role:       row.Role,
		IsVerified: row.IsVerified,
	}, nil
}

func (s *Store) LookupUsernames(ctx context.Context, userIDs []string) (map[string]string, error) {
	seen := make(map[uuid.UUID]struct{}, len(userIDs))
	ids := make([]uuid.UUID, 0, len(userIDs))
	for _, raw := range userIDs {
		if raw == "" {
			continue
		}
		id, err := uuid.Parse(raw)
		if err != nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	usernames := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return usernames, nil
	}
	rows, err := s.q.ListUsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		usernames[row.ID.String()] = row.Username
	}
	return usernames, nil
}

func (s *Store) LookupUserSummaries(ctx context.Context, userIDs []string) (map[string]store.UserSummary, error) {
	seen := make(map[uuid.UUID]struct{}, len(userIDs))
	ids := make([]uuid.UUID, 0, len(userIDs))
	for _, raw := range userIDs {
		if raw == "" {
			continue
		}
		id, err := uuid.Parse(raw)
		if err != nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	summaries := make(map[string]store.UserSummary, len(ids))
	if len(ids) == 0 {
		return summaries, nil
	}
	rows, err := s.q.ListUserCardsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		id := row.ID.String()
		summaries[id] = store.UserSummary{
			ID:            id,
			Username:      row.Username,
			JoinedAt:      row.JoinedAt.UTC(),
			PostCount:     row.PostCount,
			SignatureMD:   row.SignatureMd,
			SignatureHTML: row.SignatureHtml,
		}
	}
	return summaries, nil
}

func convertGroup(group dbgen.Group) store.Group {
	return store.Group{
		ID:          group.ID,
		Name:        group.Name,
		Slug:        group.Slug,
		Description: group.Description,
		IsSystem:    group.IsSystem,
		CreatedAt:   group.CreatedAt,
		UpdatedAt:   group.UpdatedAt,
	}
}

func convertAudit(row dbgen.AuditLog) store.AuditEntry {
	entry := store.AuditEntry{
		ID:          row.ID,
		ActorUserID: row.ActorUserID.String(),
		Action:      row.Action,
		TargetType:  row.TargetType,
		Metadata:    string(row.Metadata),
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

func derefInt64(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}
