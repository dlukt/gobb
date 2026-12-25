package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/sqlite"
	"github.com/dlukt/gobb/internal/store"
)

func (s *Store) ListRanks(ctx context.Context) ([]store.Rank, error) {
	rows, err := s.q.ListRanks(ctx)
	if err != nil {
		return nil, err
	}
	ranks := make([]store.Rank, 0, len(rows))
	for _, row := range rows {
		ranks = append(ranks, convertRank(row))
	}
	return ranks, nil
}

func (s *Store) GetRankByID(ctx context.Context, id int64) (store.Rank, error) {
	row, err := s.q.GetRankByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Rank{}, store.ErrNotFound
	}
	if err != nil {
		return store.Rank{}, err
	}
	return convertRank(row), nil
}

func (s *Store) LockRankByID(ctx context.Context, id int64) (store.Rank, error) {
	row, err := s.q.LockRankByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Rank{}, store.ErrNotFound
	}
	if err != nil {
		return store.Rank{}, err
	}
	return convertRank(row), nil
}

func (s *Store) CreateRank(ctx context.Context, rank store.Rank) (store.Rank, error) {
	createdAt, updatedAt := ensureTimestamps(rank.CreatedAt, rank.UpdatedAt)
	row, err := s.q.CreateRank(ctx, dbgen.CreateRankParams{
		Title:     rank.Title,
		MinPosts:  rank.MinPosts,
		CreatedAt: createdAt,
		UpdatedAt: updatedAt,
	})
	if err != nil {
		return store.Rank{}, err
	}
	return convertRank(row), nil
}

func (s *Store) UpdateRank(ctx context.Context, rank store.Rank) (store.Rank, error) {
	updatedAt := rank.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateRank(ctx, dbgen.UpdateRankParams{
		Title:     rank.Title,
		MinPosts:  rank.MinPosts,
		UpdatedAt: updatedAt,
		ID:        rank.ID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Rank{}, store.ErrNotFound
	}
	if err != nil {
		return store.Rank{}, err
	}
	return convertRank(row), nil
}

func (s *Store) DeleteRank(ctx context.Context, id int64) error {
	_, err := s.q.DeleteRank(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}

func (s *Store) ListAdminUsersPage(ctx context.Context, search string, limit, offset int64) ([]store.AdminUser, int64, error) {
	if limit < 0 || offset < 0 {
		return nil, 0, store.ErrInvalidPagination
	}
	search = strings.TrimSpace(search)
	var users []store.AdminUser
	var total int64
	err := s.withReadQueries(ctx, func(q *dbgen.Queries) error {
		var err error
		total, err = q.CountAdminUsers(ctx, search)
		if err != nil {
			return err
		}
		if offset >= total {
			return nil
		}
		rows, err := q.ListAdminUsersPage(ctx, dbgen.ListAdminUsersPageParams{
			Search:      search,
			LimitCount:  limit,
			OffsetCount: offset,
		})
		if err != nil {
			return err
		}
		users = make([]store.AdminUser, 0, len(rows))
		for _, row := range rows {
			user, err := convertAdminUser(row.ID, row.Username, row.Email, row.Role, row.IsVerified, row.CreatedAt, row.UpdatedAt, row.VerifiedAt, row.LastLoginAt)
			if err != nil {
				return err
			}
			users = append(users, user)
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return users, total, nil
}

func (s *Store) LockAdminUserByID(ctx context.Context, userID string) (store.AdminUser, error) {
	row, err := s.q.LockAdminUserByID(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.AdminUser{}, store.ErrNotFound
	}
	if err != nil {
		return store.AdminUser{}, err
	}
	return convertAdminUser(row.ID, row.Username, row.Email, row.Role, row.IsVerified, row.CreatedAt, row.UpdatedAt, row.VerifiedAt, row.LastLoginAt)
}

func (s *Store) GetAdminUserByID(ctx context.Context, userID string) (store.AdminUser, error) {
	row, err := s.q.GetAdminUserByID(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.AdminUser{}, store.ErrNotFound
	}
	if err != nil {
		return store.AdminUser{}, err
	}
	return convertAdminUser(row.ID, row.Username, row.Email, row.Role, row.IsVerified, row.CreatedAt, row.UpdatedAt, row.VerifiedAt, row.LastLoginAt)
}

func (s *Store) CreateBan(ctx context.Context, ban store.Ban) (store.Ban, error) {
	createdAt := ban.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	row, err := s.q.CreateBan(ctx, dbgen.CreateBanParams{
		UserID:    nullString(ban.UserID),
		Email:     nullString(ban.Email),
		Ip:        nullString(ban.IP),
		Reason:    ban.Reason,
		ExpiresAt: nullTime(ban.ExpiresAt),
		CreatedBy: ban.CreatedBy,
		RevokedAt: nullTime(ban.RevokedAt),
		RevokedBy: nullString(ban.RevokedBy),
		CreatedAt: createdAt,
	})
	if err != nil {
		return store.Ban{}, err
	}
	return convertBan(row), nil
}

func (s *Store) GetBanByID(ctx context.Context, id int64) (store.Ban, error) {
	row, err := s.q.GetBanByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Ban{}, store.ErrNotFound
	}
	if err != nil {
		return store.Ban{}, err
	}
	return convertBan(row), nil
}

func (s *Store) ListBans(ctx context.Context) ([]store.Ban, error) {
	rows, err := s.q.ListBans(ctx)
	if err != nil {
		return nil, err
	}
	bans := make([]store.Ban, 0, len(rows))
	for _, row := range rows {
		bans = append(bans, convertBan(row))
	}
	return bans, nil
}

func (s *Store) RevokeBan(ctx context.Context, id int64, revokedBy string, at time.Time) (store.Ban, error) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	row, err := s.q.RevokeBan(ctx, dbgen.RevokeBanParams{
		RevokedAt: sql.NullTime{Time: at.UTC(), Valid: true},
		RevokedBy: sql.NullString{String: revokedBy, Valid: revokedBy != ""},
		ID:        id,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Ban{}, store.ErrNotFound
	}
	if err != nil {
		return store.Ban{}, err
	}
	return convertBan(row), nil
}

func (s *Store) LockBanGate(ctx context.Context) error {
	return s.q.LockBanGate(ctx)
}

func (s *Store) HasUsableAdministrator(ctx context.Context, now time.Time) (bool, error) {
	return s.q.HasUsableAdministrator(ctx, sql.NullTime{Time: now.UTC(), Valid: true})
}

func (s *Store) LockSettingsGate(ctx context.Context) error {
	return s.q.LockSettingsGate(ctx)
}

func (s *Store) HasActiveBan(ctx context.Context, check store.BanCheck, now time.Time) (bool, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	active, err := s.q.HasActiveBan(ctx, dbgen.HasActiveBanParams{
		ExpiresAt: sql.NullTime{Time: now.UTC(), Valid: true},
		UserID:    sql.NullString{String: check.UserID, Valid: check.UserID != ""},
		LOWER:     check.Email,
		Ip:        sql.NullString{String: check.IP, Valid: check.IP != ""},
	})
	return active, err
}

func (s *Store) HasActiveBanForLogin(ctx context.Context, email, ip string, now time.Time) (bool, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	active, err := s.q.HasActiveBanForLogin(ctx, dbgen.HasActiveBanForLoginParams{
		ExpiresAt: sql.NullTime{Time: now.UTC(), Valid: true},
		LOWER:     email,
		LOWER_2:   email,
		Ip:        sql.NullString{String: ip, Valid: ip != ""},
	})
	return active, err
}

func (s *Store) ListAllTopics(ctx context.Context) ([]store.Topic, error) {
	rows, err := s.q.ListAllTopics(ctx)
	if err != nil {
		return nil, err
	}
	topics := make([]store.Topic, 0, len(rows))
	for _, row := range rows {
		topics = append(topics, convertTopic(row))
	}
	return topics, nil
}

func (s *Store) ListUserProfileIDs(ctx context.Context) ([]string, error) {
	return s.q.ListUserProfileIDs(ctx)
}

func (s *Store) GetUserPostCounts(ctx context.Context, userID string) (store.UserPostCounts, error) {
	row, err := s.q.GetUserPostCounts(ctx, userID)
	if err != nil {
		return store.UserPostCounts{}, err
	}
	return store.UserPostCounts{PostCount: row.PostCount, TopicCount: row.TopicCount}, nil
}

func (s *Store) UpdateUserPostCounts(ctx context.Context, userID string, postCount, topicCount int64, updatedAt time.Time) (store.UserProfile, error) {
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateUserPostCounts(ctx, dbgen.UpdateUserPostCountsParams{
		PostCount:  postCount,
		TopicCount: topicCount,
		UpdatedAt:  updatedAt.UTC(),
		UserID:     userID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.UserProfile{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserProfile{}, err
	}
	return convertUserProfile(row), nil
}

func convertRank(row dbgen.Rank) store.Rank {
	return store.Rank{
		ID:        row.ID,
		Title:     row.Title,
		MinPosts:  row.MinPosts,
		CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt,
	}
}

func convertAdminUser(id, username, email, role string, verified int64, createdAt, updatedAt string, verifiedAt, lastLoginAt sql.NullString) (store.AdminUser, error) {
	created, err := parseSQLiteTime(createdAt)
	if err != nil {
		return store.AdminUser{}, err
	}
	updated, err := parseSQLiteTime(updatedAt)
	if err != nil {
		return store.AdminUser{}, err
	}
	verifiedPtr, err := parseNullableSQLiteTime(verifiedAt)
	if err != nil {
		return store.AdminUser{}, err
	}
	lastLoginPtr, err := parseNullableSQLiteTime(lastLoginAt)
	if err != nil {
		return store.AdminUser{}, err
	}
	return store.AdminUser{
		ID:          id,
		Username:    username,
		Email:       email,
		Role:        role,
		IsVerified:  verified != 0,
		CreatedAt:   created,
		UpdatedAt:   updated,
		VerifiedAt:  verifiedPtr,
		LastLoginAt: lastLoginPtr,
	}, nil
}

func parseSQLiteTime(raw string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

func parseNullableSQLiteTime(raw sql.NullString) (*time.Time, error) {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return nil, nil
	}
	t, err := parseSQLiteTime(raw.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func convertBan(row dbgen.Ban) store.Ban {
	return store.Ban{
		ID:        row.ID,
		UserID:    stringPtr(row.UserID),
		Email:     stringPtr(row.Email),
		IP:        stringPtr(row.Ip),
		Reason:    row.Reason,
		ExpiresAt: timePtr(row.ExpiresAt),
		CreatedBy: row.CreatedBy,
		RevokedAt: timePtr(row.RevokedAt),
		RevokedBy: stringPtr(row.RevokedBy),
		CreatedAt: row.CreatedAt,
	}
}
