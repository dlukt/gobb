package http

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
	"github.com/dlukt/gobb/internal/views/partials"
)

const defaultPMPerMinute = 10

func (h *handler) registerMessageRoutes() {
	h.mux.HandleFunc("GET /messages", h.requireWriteAccessHandler(h.messagesInbox))
	h.mux.HandleFunc("GET /messages/new", h.requireWriteAccessHandler(h.newMessageForm))
	h.mux.HandleFunc("POST /messages/new", h.requireWriteAccessHandler(h.newMessageSubmit))
	h.mux.HandleFunc("GET /messages/{id}", h.requireWriteAccessHandler(h.messageConversation))
	h.mux.HandleFunc("POST /messages/{id}/replies", h.requireWriteAccessHandler(h.messageReplySubmit))
	h.mux.HandleFunc("POST /messages/{id}/messages/{messageID}/delete", h.requireWriteAccessHandler(h.messageDelete))
}

func (h *handler) requirePMUse(w http.ResponseWriter, r *http.Request) bool {
	if !h.requireBoardService(w, r) {
		return false
	}
	viewer := appauth.ViewerFromContext(r.Context())
	allowed, err := h.forums.Authorizer().CanGlobal(r.Context(), viewer, forum.GlobalPermissionUsePM)
	if err != nil {
		h.logger.Error("check private message permission failed", "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
		return false
	}
	if !allowed {
		h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to use private messages.")
		return false
	}
	return true
}

func (h *handler) renderMessageError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, forum.ErrPageOutOfRange):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	case errors.Is(err, forum.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to perform that action.")
	case errors.Is(err, forum.ErrEditWindowExpired):
		h.renderStatus(w, r, http.StatusForbidden, "Delete window expired", "The delete window for this message has expired.")
	case errors.Is(err, forum.ErrValidation):
		h.renderStatus(w, r, http.StatusBadRequest, "Check your input", err.Error())
	default:
		h.logger.Error("private message action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}

func pmParticipantNames(participants []forum.PMUser) string {
	names := make([]string, 0, len(participants))
	for _, participant := range participants {
		if participant.Username != "" {
			names = append(names, participant.Username)
		}
	}
	return strings.Join(names, ", ")
}

func (h *handler) messagesInbox(w http.ResponseWriter, r *http.Request) {
	if !h.requireBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	box := r.URL.Query().Get("box")
	if box != "sent" {
		box = "inbox"
	}
	inbox, err := h.forums.ListPMInbox(r.Context(), viewer, box, parsePageNumber(r.URL.Query().Get("page")))
	if err != nil {
		h.renderMessageError(w, r, "list_messages", err)
		return
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderMessageError(w, r, "list_messages", err)
		return
	}
	rows := make([]pages.MessageInboxRow, 0, len(inbox.Conversations))
	for _, item := range inbox.Conversations {
		meta := formatter.TimeValue(item.Conversation.LastMessageAt)
		if item.LastMessageSenderName != "" {
			meta = item.LastMessageSenderName + " · " + meta
		}
		rows = append(rows, pages.MessageInboxRow{
			ID:                 item.Conversation.ID,
			Href:               fmt.Sprintf("/messages/%d", item.Conversation.ID),
			Subject:            item.Conversation.Subject,
			Participants:       pmParticipantNames(item.Participants),
			LastMessagePreview: item.LastMessagePreview,
			LastMessageMeta:    meta,
			UnreadCount:        item.UnreadCount,
		})
	}
	breadcrumbs := []partials.Breadcrumb{
		{Label: "Forums", Href: "/"},
		{Label: "Messages", Href: "/messages"},
	}
	if box == "sent" {
		breadcrumbs = append(breadcrumbs, partials.Breadcrumb{Label: "Sent"})
	}
	canonical := "/messages"
	if box == "sent" {
		canonical = "/messages?box=sent"
	}
	h.renderAccountPage(w, r, http.StatusOK, "Messages", pageHref(canonical, inbox.Page), func(page layouts.Page) templ.Component {
		return pages.MessagesInbox(pages.MessagesInboxData{
			Page:        page,
			Breadcrumbs: breadcrumbs,
			Box:         box,
			InboxHref:   "/messages",
			SentHref:    "/messages?box=sent",
			ComposeHref: "/messages/new",
			Rows:        rows,
			Total:       inbox.Total,
			UnreadCount: inbox.UnreadCount,
			Pagination:  paginationData(canonical, inbox.Page, inbox.TotalPages),
		})
	})
}

func (h *handler) newMessageForm(w http.ResponseWriter, r *http.Request) {
	if !h.requirePMUse(w, r) {
		return
	}
	prefill := firstNonEmpty(
		r.URL.Query().Get("to"),
		r.URL.Query().Get("recipient"),
		r.URL.Query().Get("recipients"),
	)
	h.renderNewMessageForm(w, r, http.StatusOK, prefill, "", "", "", "", "")
}

func (h *handler) renderNewMessageForm(w http.ResponseWriter, r *http.Request, status int, recipients, subject, body, recipientsError, subjectError, bodyError string) {
	if !h.requirePMUse(w, r) {
		return
	}
	breadcrumbs := []partials.Breadcrumb{
		{Label: "Forums", Href: "/"},
		{Label: "Messages", Href: "/messages"},
		{Label: "New message"},
	}
	h.renderAccountPage(w, r, status, "New message", "/messages/new", func(page layouts.Page) templ.Component {
		return pages.NewMessage(pages.NewMessageData{
			Page:            page,
			Breadcrumbs:     breadcrumbs,
			Action:          "/messages/new",
			Recipients:      recipients,
			Subject:         subject,
			Body:            body,
			RecipientsError: recipientsError,
			SubjectError:    subjectError,
			BodyError:       bodyError,
		})
	})
}

func pmRecipientFormValues(r *http.Request) []string {
	var values []string
	for _, key := range []string{"recipients", "to", "recipient", "participants"} {
		values = append(values, r.PostForm[key]...)
	}
	return values
}

func (h *handler) newMessageSubmit(w http.ResponseWriter, r *http.Request) {
	if !h.requireWriteAccess(w, r) {
		return
	}
	if !h.requirePMUse(w, r) {
		return
	}
	if !h.checkRateLimit(w, r, "pm", "rate_limit.pm_per_minute", defaultPMPerMinute, time.Minute) {
		return
	}
	_ = r.ParseForm()
	recipientValues := pmRecipientFormValues(r)
	recipientsRaw := strings.Join(recipientValues, ", ")
	subjectRaw := r.PostFormValue("subject")
	bodyRaw := postBodyFormValue(r)
	viewer := appauth.ViewerFromContext(r.Context())
	result, err := h.forums.CreatePMConversation(r.Context(), viewer, subjectRaw, recipientValues, bodyRaw)
	if err != nil {
		if errors.Is(err, forum.ErrValidation) {
			recipientsError, subjectError, bodyError := "", "", ""
			switch validationField(err) {
			case "recipients":
				recipientsError = errorMessage(err)
			case "subject":
				subjectError = errorMessage(err)
			default:
				bodyError = errorMessage(err)
			}
			h.renderNewMessageForm(w, r, http.StatusBadRequest, recipientsRaw, subjectRaw, bodyRaw, recipientsError, subjectError, bodyError)
			return
		}
		h.renderMessageError(w, r, "create_message", err)
		return
	}
	h.redirectWithFlash(w, r, fmt.Sprintf("/messages/%d", result.Conversation.ID), "success", "Message sent.")
}

func (h *handler) messageConversation(w http.ResponseWriter, r *http.Request) {
	conversationID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	h.renderMessageConversation(w, r, viewer, conversationID, parsePageNumber(r.URL.Query().Get("page")), "", "", http.StatusOK)
}

func (h *handler) renderMessageConversation(w http.ResponseWriter, r *http.Request, viewer *appauth.Viewer, conversationID, pageNumber int64, replyBody, replyError string, status int) {
	view, err := h.forums.GetPMConversation(r.Context(), viewer, conversationID, pageNumber)
	if err != nil {
		h.renderMessageError(w, r, "view_conversation", err)
		return
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderMessageError(w, r, "view_conversation", err)
		return
	}
	markdownConfig, err := markdown.ConfigFromStore(r.Context(), h.store)
	if err != nil {
		h.renderMessageError(w, r, "view_conversation", err)
		return
	}
	cards := make([]pages.MessageCard, 0, len(view.Messages))
	for _, item := range view.Messages {
		message := item.Message
		card := pages.MessageCard{
			ID:         message.ID,
			Anchor:     fmt.Sprintf("message-%d", message.ID),
			SenderName: item.SenderName,
			PostedAt:   formatter.TimeValue(message.CreatedAt),
			BodyHTML:   message.BodyHTML,
			Deleted:    message.DeletedAt != nil,
			CanDelete:  item.CanDelete,
		}
		if item.SenderName != "" && item.SenderName != "Unknown user" {
			card.SenderHref = userHref(forum.UserSummary{ID: item.SenderID, Username: item.SenderName})
		}
		if item.CanDelete {
			card.DeleteAction = pageHref(fmt.Sprintf("/messages/%d/messages/%d/delete", view.Conversation.ID, message.ID), view.Page)
		}
		cards = append(cards, card)
	}
	canonical := fmt.Sprintf("/messages/%d", view.Conversation.ID)
	breadcrumbs := []partials.Breadcrumb{
		{Label: "Forums", Href: "/"},
		{Label: "Messages", Href: "/messages"},
		{Label: view.Conversation.Subject},
	}
	h.renderAccountPage(w, r, status, view.Conversation.Subject, pageHref(canonical, view.Page), func(page layouts.Page) templ.Component {
		return pages.MessageConversation(pages.MessageConversationData{
			Page:           page,
			Breadcrumbs:    breadcrumbs,
			MarkdownConfig: markdownConfig,
			ConversationID: view.Conversation.ID,
			Subject:        view.Conversation.Subject,
			Participants:   pmParticipantNames(view.Participants),
			Messages:       cards,
			Pagination:     paginationData(canonical, view.Page, view.TotalPages),
			CanReply:       view.CanReply,
			ReplyAction:    pageHref(canonical+"/replies", view.Page),
			ReplyBody:      replyBody,
			ReplyError:     replyError,
		})
	})
}

func (h *handler) messageReplySubmit(w http.ResponseWriter, r *http.Request) {
	conversationID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireWriteAccess(w, r) {
		return
	}
	if !h.requirePMUse(w, r) {
		return
	}
	if !h.checkRateLimit(w, r, "pm", "rate_limit.pm_per_minute", defaultPMPerMinute, time.Minute) {
		return
	}
	_ = r.ParseForm()
	bodyRaw := postBodyFormValue(r)
	viewer := appauth.ViewerFromContext(r.Context())
	result, err := h.forums.CreatePMReply(r.Context(), viewer, conversationID, bodyRaw)
	if err != nil {
		if errors.Is(err, forum.ErrValidation) {
			h.renderMessageConversation(w, r, viewer, conversationID, parsePageNumber(r.URL.Query().Get("page")), bodyRaw, errorMessage(err), http.StatusBadRequest)
			return
		}
		h.renderMessageError(w, r, "reply_message", err)
		return
	}
	location := fmt.Sprintf("/messages/%d#message-%d", result.Conversation.ID, result.Message.ID)
	h.redirectWithFlash(w, r, location, "success", "Reply sent.")
}

func (h *handler) messageDelete(w http.ResponseWriter, r *http.Request) {
	conversationID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	messageID, ok := parsePositiveInt(r.PathValue("messageID"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireWriteAccess(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	if err := h.forums.DeletePMMessage(r.Context(), viewer, conversationID, messageID); err != nil {
		h.renderMessageError(w, r, "delete_message", err)
		return
	}
	location := pageHref(fmt.Sprintf("/messages/%d", conversationID), parsePageNumber(r.URL.Query().Get("page")))
	h.redirectWithFlash(w, r, location, "success", "Message deleted.")
}
