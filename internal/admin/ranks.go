package admin

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

const (
	// Admin audit action names for rank management.
	ActionRankCreate = "admin.rank.create"
	ActionRankUpdate = "admin.rank.update"
	ActionRankDelete = "admin.rank.delete"

	maxRankTitleRunes = 100
	maxRankMinPosts   = 1_000_000_000
)

// RankInput is the editable rank form model.
type RankInput struct {
	Title    string
	MinPosts int64
}

// RankService manages post-count ranks for the admin panel.
type RankService struct {
	Store store.Store
}

// NewRankService returns a rank administration service backed by st.
func NewRankService(st store.Store) *RankService {
	return &RankService{Store: st}
}

func (s *RankService) requireReady() error {
	if s == nil || s.Store == nil {
		return errors.New("admin rank service requires a store")
	}
	return nil
}

func validateRankInput(in RankInput) (string, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return "", &ValidationError{Field: "title", Message: "Enter a rank title."}
	}
	if !validBoardText(title) || strings.ContainsAny(title, "\r\n\t") {
		return "", &ValidationError{Field: "title", Message: "Rank title contains characters that are not allowed."}
	}
	if utf8.RuneCountInString(title) > maxRankTitleRunes {
		return "", &ValidationError{
			Field:   "title",
			Message: fmt.Sprintf("Rank title must be at most %d characters.", maxRankTitleRunes),
		}
	}
	if in.MinPosts < 0 {
		return "", &ValidationError{Field: "min_posts", Message: "Minimum posts must be zero or greater."}
	}
	if in.MinPosts > maxRankMinPosts {
		return "", &ValidationError{Field: "min_posts", Message: "Minimum posts is too large."}
	}
	return title, nil
}

// ListRanks returns all ranks in ascending threshold order.
func (s *RankService) ListRanks(ctx context.Context, viewer *appauth.Viewer) ([]store.Rank, error) {
	if err := RequireAdmin(viewer); err != nil {
		return nil, err
	}
	if err := s.requireReady(); err != nil {
		return nil, err
	}
	return s.Store.ListRanks(ctx)
}

// GetRank returns one rank for editing.
func (s *RankService) GetRank(ctx context.Context, viewer *appauth.Viewer, id int64) (store.Rank, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Rank{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Rank{}, err
	}
	return s.Store.GetRankByID(ctx, id)
}

// CreateRank validates and creates a rank, auditing the change atomically.
func (s *RankService) CreateRank(ctx context.Context, viewer *appauth.Viewer, in RankInput) (store.Rank, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Rank{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Rank{}, err
	}
	title, err := validateRankInput(in)
	if err != nil {
		return store.Rank{}, err
	}
	var created store.Rank
	err = s.Store.WithTx(ctx, func(tx store.Store) error {
		now := time.Now().UTC()
		created, err = tx.CreateRank(ctx, store.Rank{
			Title:     title,
			MinPosts:  in.MinPosts,
			CreatedAt: now,
			UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionRankCreate,
			TargetType: "rank",
			TargetID:   strconv.FormatInt(created.ID, 10),
			Metadata: map[string]any{
				"title":     created.Title,
				"min_posts": created.MinPosts,
			},
		})
		return err
	})
	if err != nil {
		return store.Rank{}, err
	}
	return created, nil
}

// UpdateRank updates a rank and audits its previous and new values.
func (s *RankService) UpdateRank(ctx context.Context, viewer *appauth.Viewer, id int64, in RankInput) (store.Rank, error) {
	if err := RequireAdmin(viewer); err != nil {
		return store.Rank{}, err
	}
	if err := s.requireReady(); err != nil {
		return store.Rank{}, err
	}
	title, err := validateRankInput(in)
	if err != nil {
		return store.Rank{}, err
	}
	var updated store.Rank
	err = s.Store.WithTx(ctx, func(tx store.Store) error {
		existing, err := tx.LockRankByID(ctx, id)
		if err != nil {
			return err
		}
		updated = existing
		updated.Title = title
		updated.MinPosts = in.MinPosts
		updated.UpdatedAt = time.Now().UTC()
		updated, err = tx.UpdateRank(ctx, updated)
		if err != nil {
			return err
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionRankUpdate,
			TargetType: "rank",
			TargetID:   strconv.FormatInt(updated.ID, 10),
			Metadata: map[string]any{
				"previous_title":     existing.Title,
				"previous_min_posts": existing.MinPosts,
				"title":              updated.Title,
				"min_posts":          updated.MinPosts,
			},
		})
		return err
	})
	if err != nil {
		return store.Rank{}, err
	}
	return updated, nil
}

// DeleteRank removes a rank and audits the deletion.
func (s *RankService) DeleteRank(ctx context.Context, viewer *appauth.Viewer, id int64) error {
	if err := RequireAdmin(viewer); err != nil {
		return err
	}
	if err := s.requireReady(); err != nil {
		return err
	}
	return s.Store.WithTx(ctx, func(tx store.Store) error {
		existing, err := tx.LockRankByID(ctx, id)
		if err != nil {
			return err
		}
		if err := tx.DeleteRank(ctx, id); err != nil {
			return err
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionRankDelete,
			TargetType: "rank",
			TargetID:   strconv.FormatInt(id, 10),
			Metadata: map[string]any{
				"title":     existing.Title,
				"min_posts": existing.MinPosts,
			},
		})
		return err
	})
}
