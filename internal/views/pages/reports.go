package pages

import (
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

// ReportStatusOption is one report queue status filter link.
type ReportStatusOption struct {
	Value  string
	Label  string
	Href   string
	Active bool
}

// ReportRow is one report in a moderation queue.
type ReportRow struct {
	ID            int64
	Status        string
	ReporterName  string
	ReporterHref  string
	CreatedAt     string
	Reason        string
	Details       string
	PostReference string
	PostHref      string
	PostExcerpt   string
	TopicTitle    string
	ForumTitle    string
	TargetDeleted bool
	ResolvedBy    string
	ResolvedAt    string
	ResolveAction string
	IsOpen        bool
}

// ReportQueueData is the shared report queue content model.
type ReportQueueData struct {
	Status        string
	StatusOptions []ReportStatusOption
	Reports       []ReportRow
	Total         int64
	Pagination    partials.PaginationData
	EmptyMessage  string
	Notice        string
}

// ModerationReportsData is the moderator report queue page model.
type ModerationReportsData struct {
	Page        layouts.Page
	Breadcrumbs []partials.Breadcrumb
	Queue       ReportQueueData
}

// AdminReportsData is the administration report queue page model.
type AdminReportsData struct {
	Page  layouts.Page
	Queue ReportQueueData
}
