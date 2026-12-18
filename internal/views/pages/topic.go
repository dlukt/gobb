package pages

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

// TopicData is the topic view page model.
type TopicData struct {
	Page          layouts.Page
	Breadcrumbs   []partials.Breadcrumb
	TopicTitle    string
	IsPinned      bool
	IsLocked      bool
	Posts         []PostCard
	Pagination    partials.PaginationData
	HasPosts      bool
	CanReply      bool
	ReplyAction   string
	ReplyBody     string
	ReplyToPostID int64
	ReplyError    string
	ReplyNotice   string
}

// PostCard is one post in the topic view.
type PostCard struct {
	ID                  int64
	PostNumber          int64
	Anchor              string
	Permalink           string
	BodyHTML            string
	PostedAt            string
	EditedAt            string
	AuthorName          string
	AuthorHref          string
	AuthorPostCount     int64
	AuthorJoined        string
	AuthorSignatureMD   string
	AuthorSignatureHTML string
	QuoteHref           string
	EditHref            string
	DeleteAction        string
}

func authorInitials(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "?"
	}
	parts := strings.FieldsFunc(name, func(r rune) bool {
		return unicode.IsSpace(r) || r == '_' || r == '-' || r == '.'
	})
	var initials []rune
	for _, part := range parts {
		runes := []rune(part)
		if len(runes) == 0 {
			continue
		}
		initials = append(initials, unicode.ToUpper(runes[0]))
		if len(initials) == 2 {
			break
		}
	}
	if len(initials) == 0 {
		return "?"
	}
	return string(initials)
}

// rankPlaceholder derives a display title from the documented default rank
// thresholds until administrator-managed ranks are implemented.
func rankPlaceholder(postCount int64) string {
	title := ""
	for _, rank := range seed.DefaultRanks {
		if postCount >= int64(rank.MinPosts) {
			title = rank.Title
		}
	}
	return title
}

func postNumberLabel(number int64) string {
	return "Post #" + strconv.FormatInt(number, 10)
}

func permalinkLabel(number int64) string {
	return "Permalink to post #" + strconv.FormatInt(number, 10)
}

func quoteLabel(number int64) string {
	return "Quote post #" + strconv.FormatInt(number, 10)
}

func editLabel(number int64) string {
	return "Edit post #" + strconv.FormatInt(number, 10)
}

func deleteLabel(number int64) string {
	return "Delete post #" + strconv.FormatInt(number, 10)
}
