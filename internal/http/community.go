package http

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/a-h/templ"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/datastar"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
	"github.com/dlukt/gobb/internal/views/partials"
)

func (h *handler) registerCommunityRoutes() {
	h.mux.HandleFunc("POST /topics/{id}/bookmark", h.topicBookmark)
	h.mux.HandleFunc("POST /topics/{id}/subscribe", h.topicSubscribe)
	h.mux.HandleFunc("POST /forums/{id}/subscribe", h.forumSubscribe)
	h.mux.HandleFunc("GET /bookmarks", h.bookmarksPage)
	h.mux.HandleFunc("GET /subscriptions", h.subscriptionsPage)
	h.mux.HandleFunc("GET /notifications", h.notificationsPage)
	h.mux.HandleFunc("POST /notifications/{id}/read", h.notificationRead)
	h.mux.HandleFunc("POST /notifications/read-all", h.notificationReadAll)
}

func (h *handler) renderCommunityError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	case errors.Is(err, forum.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Sign in required", "You must sign in before you can perform that action.")
	case errors.Is(err, forum.ErrPageOutOfRange):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	default:
		h.logger.Error("community action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}

func topicActionsData(topicID int64, tracking forum.TopicTracking, notice string) pages.TopicActionsData {
	return pages.TopicActionsData{
		Bookmarked:      tracking.Bookmarked,
		Subscribed:      tracking.Subscribed,
		BookmarkAction:  fmt.Sprintf("/topics/%d/bookmark", topicID),
		SubscribeAction: fmt.Sprintf("/topics/%d/subscribe", topicID),
		Notice:          notice,
	}
}

func (h *handler) patchTopicActions(w http.ResponseWriter, r *http.Request, topic store.Topic, tracking forum.TopicTracking, notice string) {
	actions := topicActionsData(topic.ID, tracking, notice)
	if err := datastar.WriteSSE(w, r, []datastar.Element{{
		ID:        "topic-actions",
		Component: pages.TopicActions(actions),
	}}, map[string]any{}); err != nil {
		h.logger.Error("topic actions patch failed", "error", err)
	}
}

func (h *handler) toggleTopicAction(w http.ResponseWriter, r *http.Request, actionName string, toggle func(*appauth.Viewer, int64) (bool, error), onMessage, offMessage string) {
	topicID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	viewer, ok := h.requireReadStateViewer(w, r)
	if !ok {
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	active, err := toggle(viewer, topicID)
	if err != nil {
		h.renderCommunityError(w, r, actionName, err)
		return
	}
	topic, err := h.forums.GetTopic(r.Context(), viewer, topicID)
	if err != nil {
		h.renderCommunityError(w, r, actionName, err)
		return
	}
	tracking, err := h.forums.GetTopicTracking(r.Context(), viewer, topic.ID)
	if err != nil {
		h.renderCommunityError(w, r, actionName, err)
		return
	}
	message := offMessage
	if active {
		message = onMessage
	}
	if datastar.IsRequest(r) {
		h.patchTopicActions(w, r, topic, tracking, message)
		return
	}
	h.redirectWithFlash(w, r, topicHref(topic), "success", message)
}

func (h *handler) topicBookmark(w http.ResponseWriter, r *http.Request) {
	h.toggleTopicAction(w, r, "toggle_bookmark", func(viewer *appauth.Viewer, topicID int64) (bool, error) {
		return h.forums.ToggleBookmark(r.Context(), viewer, topicID)
	}, "Topic bookmarked.", "Bookmark removed.")
}

func (h *handler) topicSubscribe(w http.ResponseWriter, r *http.Request) {
	h.toggleTopicAction(w, r, "toggle_topic_subscription", func(viewer *appauth.Viewer, topicID int64) (bool, error) {
		return h.forums.ToggleTopicSubscription(r.Context(), viewer, topicID)
	}, "Subscribed to topic.", "Unsubscribed from topic.")
}

func (h *handler) forumSubscribe(w http.ResponseWriter, r *http.Request) {
	forumID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	viewer, ok := h.requireReadStateViewer(w, r)
	if !ok {
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	subscribed, err := h.forums.ToggleForumSubscription(r.Context(), viewer, forumID)
	if err != nil {
		h.renderCommunityError(w, r, "toggle_forum_subscription", err)
		return
	}
	board, err := h.forums.GetForum(r.Context(), viewer, forumID)
	if err != nil {
		h.renderCommunityError(w, r, "toggle_forum_subscription", err)
		return
	}
	message := "Unsubscribed from forum."
	if subscribed {
		message = "Subscribed to forum."
	}
	actionData := pages.ForumSubscribeData{
		Subscribed: subscribed,
		Action:     fmt.Sprintf("/forums/%d/subscribe", board.ID),
		Notice:     message,
	}
	if datastar.IsRequest(r) {
		if err := datastar.WriteSSE(w, r, []datastar.Element{{
			ID:        "forum-subscribe",
			Component: pages.ForumSubscribeAction(actionData),
		}}, map[string]any{}); err != nil {
			h.logger.Error("forum subscribe patch failed", "error", err)
		}
		return
	}
	h.redirectWithFlash(w, r, forumHref(board), "success", message)
}

func (h *handler) bookmarksPage(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	items, err := h.forums.ListBookmarkTopics(r.Context(), viewer)
	if err != nil {
		h.renderCommunityError(w, r, "bookmarks", err)
		return
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	rows := make([]pages.SavedTopicRow, 0, len(items))
	for _, item := range items {
		last := item.Topic.CreatedAt
		if item.Topic.LastPostAt != nil {
			last = *item.Topic.LastPostAt
		}
		rows = append(rows, pages.SavedTopicRow{
			Title:        item.Topic.Title,
			Href:         topicHref(item.Topic),
			ForumTitle:   item.Forum.Title,
			ForumHref:    forumHref(item.Forum),
			LastActivity: formatter.TimeValue(last),
		})
	}
	breadcrumbs := []partials.Breadcrumb{{Label: "Forums", Href: "/"}, {Label: "Bookmarks"}}
	h.renderAccountPage(w, r, http.StatusOK, "Bookmarks", "/bookmarks", func(page layouts.Page) templ.Component {
		return pages.Bookmarks(pages.BookmarksData{
			Page:        page,
			Breadcrumbs: breadcrumbs,
			Topics:      rows,
		})
	})
}

func (h *handler) subscriptionsPage(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	pageData, err := h.forums.ListSubscriptions(r.Context(), viewer)
	if err != nil {
		h.renderCommunityError(w, r, "subscriptions", err)
		return
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	topics := make([]pages.SubscriptionTopicRow, 0, len(pageData.Topics))
	for _, item := range pageData.Topics {
		topics = append(topics, pages.SubscriptionTopicRow{
			Title:        item.Topic.Title,
			Href:         topicHref(item.Topic),
			ForumTitle:   item.Forum.Title,
			ForumHref:    forumHref(item.Forum),
			SubscribedAt: formatter.TimeValue(item.SubscribedAt),
		})
	}
	boards := make([]pages.SubscriptionForumRow, 0, len(pageData.Forums))
	for _, item := range pageData.Forums {
		boards = append(boards, pages.SubscriptionForumRow{
			Title:         item.Forum.Title,
			Href:          forumHref(item.Forum),
			CategoryTitle: item.Category.Title,
			CategoryHref:  categoryHref(item.Category),
			SubscribedAt:  formatter.TimeValue(item.SubscribedAt),
		})
	}
	breadcrumbs := []partials.Breadcrumb{{Label: "Forums", Href: "/"}, {Label: "Subscriptions"}}
	h.renderAccountPage(w, r, http.StatusOK, "Subscriptions", "/subscriptions", func(page layouts.Page) templ.Component {
		return pages.Subscriptions(pages.SubscriptionsData{
			Page:        page,
			Breadcrumbs: breadcrumbs,
			Topics:      topics,
			Forums:      boards,
		})
	})
}

func (h *handler) notificationPanelData(r *http.Request, viewer *appauth.Viewer, pageNumber int64, notice string) (pages.NotificationsPanelData, error) {
	page, err := h.forums.ListNotifications(r.Context(), viewer, pageNumber, forum.DefaultNotificationsPerPage)
	if err != nil {
		return pages.NotificationsPanelData{}, err
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		return pages.NotificationsPanelData{}, err
	}
	rows := make([]pages.NotificationRow, 0, len(page.Notifications))
	for _, listing := range page.Notifications {
		notification := listing.Notification
		rows = append(rows, pages.NotificationRow{
			ID:         notification.ID,
			Kind:       notification.Kind,
			Message:    listing.Message,
			TargetHref: listing.TargetHref,
			CreatedAt:  formatter.TimeValue(notification.CreatedAt),
			Unread:     listing.Unread,
			ReadAction: fmt.Sprintf("/notifications/%d/read", notification.ID),
		})
	}
	return pages.NotificationsPanelData{
		Rows:          rows,
		UnreadCount:   page.UnreadCount,
		Total:         page.Total,
		Pagination:    paginationData("/notifications", page.Page, page.TotalPages),
		MarkAllAction: "/notifications/read-all",
		ReturnPage:    page.Page,
		Notice:        notice,
	}, nil
}

func (h *handler) notificationPanelForResponse(r *http.Request, viewer *appauth.Viewer, pageNumber int64, notice string) (pages.NotificationsPanelData, error) {
	panel, err := h.notificationPanelData(r, viewer, pageNumber, notice)
	if err != nil && errors.Is(err, forum.ErrPageOutOfRange) && pageNumber > 1 {
		panel, err = h.notificationPanelData(r, viewer, 1, notice)
	}
	return panel, err
}

func (h *handler) notificationsPage(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	pageNumber := parsePageNumber(r.URL.Query().Get("page"))
	panel, err := h.notificationPanelData(r, viewer, pageNumber, "")
	if err != nil {
		h.renderCommunityError(w, r, "notifications", err)
		return
	}
	breadcrumbs := []partials.Breadcrumb{{Label: "Forums", Href: "/"}, {Label: "Notifications"}}
	h.renderAccountPage(w, r, http.StatusOK, "Notifications", "/notifications", func(page layouts.Page) templ.Component {
		return pages.Notifications(pages.NotificationsData{
			Page:        page,
			Breadcrumbs: breadcrumbs,
			Panel:       panel,
		})
	})
}

func (h *handler) patchNotifications(w http.ResponseWriter, r *http.Request, viewer *appauth.Viewer, returnPage int64, notice string) {
	panel, err := h.notificationPanelForResponse(r, viewer, returnPage, notice)
	if err != nil {
		h.renderCommunityError(w, r, "notifications", err)
		return
	}
	if err := datastar.WriteSSE(w, r, []datastar.Element{
		{ID: "notifications-panel", Component: pages.NotificationPanel(panel)},
		{ID: "notification-badge", Component: layouts.NotificationBadgeWithID("notification-badge", panel.UnreadCount)},
		{ID: "notification-badge-mobile", Component: layouts.NotificationBadgeWithID("notification-badge-mobile", panel.UnreadCount)},
		{ID: "notification-badge-menu", Component: layouts.NotificationBadgeWithID("notification-badge-menu", panel.UnreadCount)},
	}, map[string]any{}); err != nil {
		h.logger.Error("notifications patch failed", "error", err)
	}
}

func (h *handler) notificationRead(w http.ResponseWriter, r *http.Request) {
	notificationID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	viewer, ok := h.requireReadStateViewer(w, r)
	if !ok {
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	_ = r.ParseForm()
	if err := h.forums.MarkNotificationRead(r.Context(), viewer, notificationID); err != nil {
		h.renderCommunityError(w, r, "mark_notification_read", err)
		return
	}
	returnPage := parsePageNumber(r.PostFormValue("return_page"))
	if datastar.IsRequest(r) {
		h.patchNotifications(w, r, viewer, returnPage, "Notification marked as read.")
		return
	}
	location := "/notifications"
	if returnPage > 1 {
		location = fmt.Sprintf("/notifications?page=%d", returnPage)
	}
	h.redirectWithFlash(w, r, location, "success", "Notification marked as read.")
}

func (h *handler) notificationReadAll(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.requireReadStateViewer(w, r)
	if !ok {
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	_ = r.ParseForm()
	if _, err := h.forums.MarkAllNotificationsRead(r.Context(), viewer); err != nil {
		h.renderCommunityError(w, r, "mark_notifications_read", err)
		return
	}
	returnPage := parsePageNumber(r.PostFormValue("return_page"))
	if datastar.IsRequest(r) {
		h.patchNotifications(w, r, viewer, returnPage, "All notifications marked as read.")
		return
	}
	location := "/notifications"
	if returnPage > 1 {
		location = "/notifications?page=" + strconv.FormatInt(returnPage, 10)
	}
	h.redirectWithFlash(w, r, location, "success", "All notifications marked as read.")
}
