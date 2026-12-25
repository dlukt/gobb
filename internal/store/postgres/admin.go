package postgres

import (
	"context"
	"errors"
	"strings"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/postgres"
	"github.com/dlukt/gobb/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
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
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Rank{}, store.ErrNotFound
	}
	if err != nil {
		return store.Rank{}, err
	}
	return convertRank(row), nil
}

func (s *Store) LockRankByID(ctx context.Context, id int64) (store.Rank, error) {
	row, err := s.q.LockRankByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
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
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Rank{}, store.ErrNotFound
	}
	if err != nil {
		return store.Rank{}, err
	}
	return convertRank(row), nil
}

func (s *Store) DeleteRank(ctx context.Context, id int64) error {
	_, err := s.q.DeleteRank(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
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
			users = append(users, convertAdminUser(row.ID.String(), row.Username, row.Email, row.Role, row.IsVerified, row.CreatedAt, row.UpdatedAt, row.VerifiedAt, row.LastLoginAt))
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return users, total, nil
}

func (s *Store) LockAdminUserByID(ctx context.Context, userID string) (store.AdminUser, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.AdminUser{}, store.ErrNotFound
	}
	row, err := s.q.LockAdminUserByID(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.AdminUser{}, store.ErrNotFound
	}
	if err != nil {
		return store.AdminUser{}, err
	}
	return convertAdminUser(row.ID.String(), row.Username, row.Email, row.Role, row.IsVerified, row.CreatedAt, row.UpdatedAt, row.VerifiedAt, row.LastLoginAt), nil
}

func (s *Store) GetAdminUserByID(ctx context.Context, userID string) (store.AdminUser, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.AdminUser{}, store.ErrNotFound
	}
	row, err := s.q.GetAdminUserByID(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.AdminUser{}, store.ErrNotFound
	}
	if err != nil {
		return store.AdminUser{}, err
	}
	return convertAdminUser(row.ID.String(), row.Username, row.Email, row.Role, row.IsVerified, row.CreatedAt, row.UpdatedAt, row.VerifiedAt, row.LastLoginAt), nil
}

func (s *Store) CreateBan(ctx context.Context, ban store.Ban) (store.Ban, error) {
	userID, err := pgUUID(ban.UserID)
	if err != nil {
		return store.Ban{}, err
	}
	createdBy, err := uuid.Parse(ban.CreatedBy)
	if err != nil {
		return store.Ban{}, err
	}
	revokedBy, err := pgUUID(ban.RevokedBy)
	if err != nil {
		return store.Ban{}, err
	}
	createdAt := ban.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	row, err := s.q.CreateBan(ctx, dbgen.CreateBanParams{
		UserID:    userID,
		Email:     pgText(ban.Email),
		Ip:        pgText(ban.IP),
		Reason:    ban.Reason,
		ExpiresAt: pgTime(ban.ExpiresAt),
		CreatedBy: createdBy,
		RevokedAt: pgTime(ban.RevokedAt),
		RevokedBy: revokedBy,
		CreatedAt: createdAt,
	})
	if err != nil {
		return store.Ban{}, err
	}
	return convertBan(row), nil
}

func (s *Store) GetBanByID(ctx context.Context, id int64) (store.Ban, error) {
	row, err := s.q.GetBanByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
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
	uid, err := uuid.Parse(revokedBy)
	if err != nil {
		return store.Ban{}, err
	}
	row, err := s.q.RevokeBan(ctx, dbgen.RevokeBanParams{
		RevokedAt: pgtype.Timestamptz{Time: at.UTC(), Valid: true},
		RevokedBy: pgtype.UUID{Bytes: uid, Valid: true},
		ID:        id,
	})
	if errors.Is(err, pgx.ErrNoRows) {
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
	return s.q.HasUsableAdministrator(ctx, pgtype.Timestamptz{Time: now.UTC(), Valid: true})
}

func (s *Store) LockSettingsGate(ctx context.Context) error {
	return s.q.LockSettingsGate(ctx)
}

func (s *Store) HasActiveBan(ctx context.Context, check store.BanCheck, now time.Time) (bool, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	userID, err := uuid.Parse(strings.TrimSpace(check.UserID))
	if err != nil {
		userID = uuid.Nil
	}
	var ip *string
	if strings.TrimSpace(check.IP) != "" {
		value := strings.TrimSpace(check.IP)
		ip = &value
	}
	active, err := s.q.HasActiveBan(ctx, dbgen.HasActiveBanParams{
		ExpiresAt: pgtype.Timestamptz{Time: now.UTC(), Valid: true},
		UserID:    pgtype.UUID{Bytes: userID, Valid: true},
		Lower:     check.Email,
		Ip:        pgText(ip),
	})
	return active, err
}

func (s *Store) HasActiveBanForLogin(ctx context.Context, email, ip string, now time.Time) (bool, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var ipPtr *string
	if strings.TrimSpace(ip) != "" {
		value := strings.TrimSpace(ip)
		ipPtr = &value
	}
	active, err := s.q.HasActiveBanForLogin(ctx, dbgen.HasActiveBanForLoginParams{
		ExpiresAt: pgtype.Timestamptz{Time: now.UTC(), Valid: true},
		Lower:     email,
		Lower_2:   email,
		Ip:        pgText(ipPtr),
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
	ids, err := s.q.ListUserProfileIDs(ctx)
	if err != nil {
		return nil, err
	}
	profiles := make([]string, 0, len(ids))
	for _, id := range ids {
		profiles = append(profiles, id.String())
	}
	return profiles, nil
}

func (s *Store) GetUserPostCounts(ctx context.Context, userID string) (store.UserPostCounts, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.UserPostCounts{}, err
	}
	row, err := s.q.GetUserPostCounts(ctx, uid)
	if err != nil {
		return store.UserPostCounts{}, err
	}
	return store.UserPostCounts{PostCount: row.PostCount, TopicCount: row.TopicCount}, nil
}

func (s *Store) UpdateUserPostCounts(ctx context.Context, userID string, postCount, topicCount int64, updatedAt time.Time) (store.UserProfile, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.UserProfile{}, store.ErrNotFound
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateUserPostCounts(ctx, dbgen.UpdateUserPostCountsParams{
		PostCount:  postCount,
		TopicCount: topicCount,
		UpdatedAt:  updatedAt.UTC(),
		UserID:     uid,
	})
	if errors.Is(err, pgx.ErrNoRows) {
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

func convertAdminUser(id, username, email, role string, verified bool, createdAt, updatedAt time.Time, verifiedAt, lastLoginAt pgtype.Timestamptz) store.AdminUser {
	return store.AdminUser{
		ID:          id,
		Username:    username,
		Email:       email,
		Role:        role,
		IsVerified:  verified,
		CreatedAt:   createdAt,
		UpdatedAt:   updatedAt,
		VerifiedAt:  pgTimePtr(verifiedAt),
		LastLoginAt: pgTimePtr(lastLoginAt),
	}
}

func convertBan(row dbgen.Ban) store.Ban {
	return store.Ban{
		ID:        row.ID,
		UserID:    pgUUIDPtr(row.UserID),
		Email:     pgTextPtr(row.Email),
		IP:        pgTextPtr(row.Ip),
		Reason:    row.Reason,
		ExpiresAt: pgTimePtr(row.ExpiresAt),
		CreatedBy: row.CreatedBy.String(),
		RevokedAt: pgTimePtr(row.RevokedAt),
		RevokedBy: pgUUIDPtr(row.RevokedBy),
		CreatedAt: row.CreatedAt,
	}
}
