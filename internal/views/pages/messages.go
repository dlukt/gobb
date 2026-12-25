package pages

import (
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

// MessageInboxRow is one conversation row in the inbox or sent list.
type MessageInboxRow struct {
	ID                 int64
	Href               string
	Subject            string
	Participants       string
	LastMessagePreview string
	LastMessageMeta    string
	UnreadCount        int64
}

// MessagesInboxData is the private-message list page model.
type MessagesInboxData struct {
	Page        layouts.Page
	Breadcrumbs []partials.Breadcrumb
	Box         string
	InboxHref   string
	SentHref    string
	ComposeHref string
	Rows        []MessageInboxRow
	Total       int64
	UnreadCount int64
	Pagination  partials.PaginationData
}

// NewMessageData is the compose private-message form page model.
type NewMessageData struct {
	Page            layouts.Page
	Breadcrumbs     []partials.Breadcrumb
	Action          string
	Recipients      string
	Subject         string
	Body            string
	RecipientsError string
	SubjectError    string
	BodyError       string
}

// MessageCard is one message shown in a conversation.
type MessageCard struct {
	ID           int64
	Anchor       string
	SenderName   string
	SenderHref   string
	PostedAt     string
	BodyHTML     string
	Deleted      bool
	CanDelete    bool
	DeleteAction string
}

// MessageConversationData is the private-message conversation page model.
type MessageConversationData struct {
	Page           layouts.Page
	Breadcrumbs    []partials.Breadcrumb
	MarkdownConfig markdown.Config
	ConversationID int64
	Subject        string
	Participants   string
	Messages       []MessageCard
	Pagination     partials.PaginationData
	CanReply       bool
	ReplyAction    string
	ReplyBody      string
	ReplyError     string
}
