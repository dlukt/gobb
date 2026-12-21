package pages

import (
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/partials"
)

// NotificationRow is one notification entry in the list.
type NotificationRow struct {
	ID         int64
	Kind       string
	Message    string
	TargetHref string
	CreatedAt  string
	Unread     bool
	ReadAction string
}

// NotificationsPanelData is the patchable notification list fragment model.
type NotificationsPanelData struct {
	Rows          []NotificationRow
	UnreadCount   int64
	Total         int64
	Pagination    partials.PaginationData
	MarkAllAction string
	ReturnPage    int64
	Notice        string
}

// NotificationsData is the notification list page model.
type NotificationsData struct {
	Page        layouts.Page
	Breadcrumbs []partials.Breadcrumb
	Panel       NotificationsPanelData
}

// SavedTopicRow is one bookmarked topic row.
type SavedTopicRow struct {
	Title        string
	Href         string
	ForumTitle   string
	ForumHref    string
	LastActivity string
}

// BookmarksData is the bookmarks page model.
type BookmarksData struct {
	Page        layouts.Page
	Breadcrumbs []partials.Breadcrumb
	Topics      []SavedTopicRow
}

// SubscriptionTopicRow is one subscribed topic row.
type SubscriptionTopicRow struct {
	Title        string
	Href         string
	ForumTitle   string
	ForumHref    string
	SubscribedAt string
}

// SubscriptionForumRow is one subscribed forum row.
type SubscriptionForumRow struct {
	Title         string
	Href          string
	CategoryTitle string
	CategoryHref  string
	SubscribedAt  string
}

// SubscriptionsData is the subscriptions page model.
type SubscriptionsData struct {
	Page        layouts.Page
	Breadcrumbs []partials.Breadcrumb
	Topics      []SubscriptionTopicRow
	Forums      []SubscriptionForumRow
}

func notificationKindLabel(kind string) string {
	switch kind {
	case "reply":
		return "Reply"
	case "quote":
		return "Quote"
	case "mention":
		return "Mention"
	case "pm":
		return "Private message"
	case "moderation":
		return "Moderation"
	default:
		return "Notification"
	}
}
