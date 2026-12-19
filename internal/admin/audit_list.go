package admin

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

const (
	// DefaultAuditPerPage is the default number of audit entries per page.
	DefaultAuditPerPage int64 = 50
	maxAuditPerPage     int64 = 100
	maxAuditFilterRunes       = 200
)

// AuditListFilter narrows the administration audit log.
type AuditListFilter struct {
	Actor      string
	Action     string
	TargetType string
	TargetID   string
	Page       int64
	PerPage    int64
}

// AuditPage is one page of audit log entries.
type AuditPage struct {
	Entries    []store.AuditEntry
	Total      int64
	Page       int64
	PerPage    int64
	TotalPages int64
}

// AuditService provides read access to the administration audit log.
type AuditService struct {
	Store store.Store
}

// NewAuditService returns an audit log service backed by st.
func NewAuditService(st store.Store) *AuditService {
	return &AuditService{Store: st}
}

func truncateFilter(raw string) string {
	raw = strings.TrimSpace(raw)
	runes := []rune(raw)
	if len(runes) > maxAuditFilterRunes {
		return string(runes[:maxAuditFilterRunes])
	}
	return raw
}

// ListAudit returns one filtered page of audit entries newest first.
func (s *AuditService) ListAudit(ctx context.Context, viewer *appauth.Viewer, filter AuditListFilter) (AuditPage, error) {
	if s == nil || s.Store == nil {
		return AuditPage{}, errors.New("admin audit service requires a store")
	}
	if err := requireAdminState(ctx, s.Store, viewer); err != nil {
		return AuditPage{}, err
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PerPage <= 0 {
		filter.PerPage = DefaultAuditPerPage
	}
	if filter.PerPage > maxAuditPerPage {
		filter.PerPage = maxAuditPerPage
	}
	storeFilter := store.AuditFilter{
		Actor:        truncateFilter(filter.Actor),
		Action:       truncateFilter(filter.Action),
		TargetType:   truncateFilter(filter.TargetType),
		TargetID:     truncateFilter(filter.TargetID),
		ViewerUserID: string(viewer.User.ID),
		Limit:        filter.PerPage,
	}
	page := filter.Page
	if page-1 > math.MaxInt64/filter.PerPage {
		return AuditPage{}, fmt.Errorf("%w: page is too large", ErrValidation)
	}
	storeFilter.Offset = (page - 1) * filter.PerPage
	entries, total, err := s.Store.ListAuditPage(ctx, storeFilter)
	if err != nil {
		return AuditPage{}, err
	}
	totalPages := int64(0)
	if total > 0 {
		totalPages = (total-1)/filter.PerPage + 1
	}
	if totalPages > 0 && page > totalPages {
		page = totalPages
		storeFilter.Offset = (page - 1) * filter.PerPage
		entries, total, err = s.Store.ListAuditPage(ctx, storeFilter)
		if err != nil {
			return AuditPage{}, err
		}
		totalPages = (total-1)/filter.PerPage + 1
	}
	return AuditPage{
		Entries:    entries,
		Total:      total,
		Page:       page,
		PerPage:    filter.PerPage,
		TotalPages: totalPages,
	}, nil
}
