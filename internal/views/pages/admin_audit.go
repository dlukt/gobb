package pages

import (
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

// AdminAuditRow is one audit log entry displayed in administration.
type AdminAuditRow struct {
	ID         int64
	CreatedAt  string
	ActorName  string
	ActorID    string
	ActorHref  string
	Action     string
	TargetType string
	TargetID   string
	ForumID    string
	Metadata   string
}

// AdminAuditData is the audit log administration page model.
type AdminAuditData struct {
	Page       layouts.Page
	Actor      string
	Action     string
	TargetType string
	TargetID   string
	Entries    []AdminAuditRow
	Total      int64
	Pagination partials.PaginationData
	ClearHref  string
}

// AdminAudit.HasFilters reports whether any filter field is active.
func (d AdminAuditData) HasFilters() bool {
	return d.Actor != "" || d.Action != "" || d.TargetType != "" || d.TargetID != ""
}
