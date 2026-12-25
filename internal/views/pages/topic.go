package pages

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

// TopicDeleteRestriction explains when an author needs a moderator to delete a topic.
const TopicDeleteRestriction = "Only moderators can delete topics with visible replies from other members."

// ModerationForumOption is one destination forum in a moderation form.
type ModerationForumOption struct {
	ID    int64
	Title string
}

// ModerationPostOption is one selectable post in the split form.
type ModerationPostOption struct {
	ID         int64
	PostNumber int64
	Label      string
}

// TopicActionsData is the bookmark/subscription fragment data for a topic.
type TopicActionsData struct {
	Bookmarked      bool
	Subscribed      bool
	BookmarkAction  string
	SubscribeAction string
	Notice          string
}

// TopicData is the topic view page model.
type TopicData struct {
	Page           layouts.Page
	Breadcrumbs    []partials.Breadcrumb
	MarkdownConfig markdown.Config
	TopicTitle     string
	IsPinned       bool
	IsLocked       bool
	IsDeleted      bool
	CanTrack       bool
	Actions        TopicActionsData
	Posts          []PostCard
	Pagination     partials.PaginationData
	HasPosts       bool
	CanReply       bool
	CanAttach      bool
	MaxAttachments int64
	ReplyAction    string
	ReplyBody      string
	ReplyToPostID  int64
	ReplyError     string
	ReplyNotice    string

	CanModerate   bool
	PinAction     string
	LockAction    string
	DeleteAction  string
	RestoreAction string
	MoveAction    string
	SplitAction   string
	MergeAction   string
	MoveForums    []ModerationForumOption
	SplitForums   []ModerationForumOption
	SplitPosts    []ModerationPostOption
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
	AuthorAvatarHref    string
	AuthorRank          string
	AuthorPostCount     int64
	AuthorJoined        string
	AuthorSignatureMD   string
	AuthorSignatureHTML string
	Attachments         []AttachmentCard
	QuoteHref           string
	EditHref            string
	ReportAction        string
	DeleteAction        string
	TopicDeleteBlocked  bool
	Deleted             bool
	RestoreAction       string
}

// AttachmentCard is a post attachment rendered inline (images) or as a
// download card (other allowed file types).
type AttachmentCard struct {
	ID        int64
	Href      string
	Name      string
	SizeLabel string
	MIMEType  string
	IsImage   bool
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

func restoreLabel(number int64) string {
	return "Restore post #" + strconv.FormatInt(number, 10)
}

func reportLabel(number int64) string {
	return "Report post #" + strconv.FormatInt(number, 10)
}
