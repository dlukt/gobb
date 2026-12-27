package pages

import (
	"strconv"
	"strings"

	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

// HomeData is the board index page model.
type HomeData struct {
	Page              layouts.Page
	Breadcrumbs       []partials.Breadcrumb
	Categories        []CategorySection
	Statistics        BoardStatistics
	CanSearch         bool
	CanMarkAllRead    bool
	MarkAllReadAction string
}

// BoardStatistics totals the forums and posts visible on the board index.
type BoardStatistics struct {
	ForumCount int64
	TopicCount int64
	PostCount  int64
}

// CategorySection is one category block on the board index.
type CategorySection struct {
	HeadingID   string
	Title       string
	Href        string
	Description string
	Forums      []ForumSummary
}

// ForumSummary is a forum row on the board index or category page.
type ForumSummary struct {
	Title            string
	Href             string
	Description      string
	TopicCount       int64
	PostCount        int64
	IsArchived       bool
	HasLastPost      bool
	LastTopicTitle   string
	LastTopicHref    string
	LastPostHref     string
	LastPosterName   string
	LastPosterHref   string
	LastPostTime     string
	LastPostDateTime string
	Unread           bool
	Depth            int
}

// CategoryData is the category page model.
type CategoryData struct {
	Page                layouts.Page
	Breadcrumbs         []partials.Breadcrumb
	CategoryTitle       string
	CategoryDescription string
	Forums              []ForumSummary
}

// ForumSubscribeData is the subscription toggle fragment data for a forum.
type ForumSubscribeData struct {
	Subscribed bool
	Action     string
	Notice     string
}

// ForumData is the forum topic list page model.
type ForumData struct {
	Page             layouts.Page
	Breadcrumbs      []partials.Breadcrumb
	ForumTitle       string
	ForumDescription string
	TotalTopics      int64
	Topics           []TopicRow
	Pagination       partials.PaginationData
	HasTopics        bool
	CanPostTopic     bool
	NewTopicHref     string
	CanMarkRead      bool
	MarkReadAction   string
	CanSubscribe     bool
	Subscribe        ForumSubscribeData
	IsArchived       bool
}

// TopicRow is one topic row in a forum topic list.
type TopicRow struct {
	Title          string
	Href           string
	IsPinned       bool
	IsLocked       bool
	IsDeleted      bool
	RestoreAction  string
	AuthorName     string
	AuthorHref     string
	Replies        int64
	Views          int64
	LastPosterName string
	LastPosterHref string
	LastPostTime   string
	Unread         bool
}

func countLabel(count int64, singular string) string {
	if count == 1 {
		return "1 " + singular
	}
	plural := singular + "s"
	if strings.HasSuffix(singular, "y") && !strings.HasSuffix(singular, "ay") && !strings.HasSuffix(singular, "ey") && !strings.HasSuffix(singular, "oy") && !strings.HasSuffix(singular, "uy") {
		plural = strings.TrimSuffix(singular, "y") + "ies"
	}
	return strconv.FormatInt(count, 10) + " " + plural
}

func topicCountLabel(count int64) string {
	return countLabel(count, "topic")
}

func postCountLabel(count int64) string {
	return countLabel(count, "post")
}
