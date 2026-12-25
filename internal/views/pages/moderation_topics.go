package pages

import (
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

type ModerationTopic struct {
	ID    int64
	Title string
	Href  string
	Forum string
}

type SplitReplyOption struct {
	ID         int64
	PostNumber int64
	Author     string
	PostedAt   string
	Excerpt    string
	Selected   bool
}

type SplitTopicData struct {
	Page              layouts.Page
	Source            ModerationTopic
	Action            string
	Title             string
	Destination       int64
	Forums            []ModerationForumOption
	Replies           []SplitReplyOption
	SelectedElsewhere []int64
	CurrentPage       int64
	TotalPages        int64
	Error             string
}

type MergeTargetOption struct {
	Topic       ModerationTopic
	PreviewHref string
}

type MergeTopicData struct {
	Page        layouts.Page
	Source      ModerationTopic
	Destination *ModerationTopic
	Action      string
	PickerHref  string
	Query       string
	Targets     []MergeTargetOption
	Pagination  partials.PaginationData
}
