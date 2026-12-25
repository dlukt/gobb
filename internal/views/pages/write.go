package pages

import (
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

// NewTopicData is the new topic form page model.
type NewTopicData struct {
	Page            layouts.Page
	Breadcrumbs     []partials.Breadcrumb
	ForumTitle      string
	ForumHref       string
	Action          string
	Title           string
	Body            string
	TitleError      string
	BodyError       string
	CanAttach       bool
	MaxAttachments  int64
	AttachmentError string
}

// EditPostData is the edit post form page model.
type EditPostData struct {
	Page            layouts.Page
	Breadcrumbs     []partials.Breadcrumb
	MarkdownConfig  markdown.Config
	TopicTitle      string
	TopicHref       string
	PostNumber      int64
	Action          string
	CanRenameTopic  bool
	Title           string
	OriginalTitle   string
	TitleError      string
	Body            string
	EditReason      string
	BodyError       string
	ReasonError     string
	Attachments     []AttachmentCard
	RemoveSelected  map[int64]bool
	CanAttach       bool
	MaxAttachments  int64
	AttachmentError string
	Revisions       []PostRevisionCard
	ShowRevisions   bool
}

// PostRevisionCard is one prior revision shown to moderators.
type PostRevisionCard struct {
	Number     int
	EditorName string
	CreatedAt  string
	EditReason string
	BodyHTML   string
}
