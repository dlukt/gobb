package http

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/datastar"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
	"github.com/dlukt/gobb/internal/views/partials"
)

const reportExcerptRunes = 240

func (h *handler) registerReportRoutes() {
	h.mux.HandleFunc("POST /posts/{id}/report", h.requireWriteAccessHandler(h.reportSubmit))
	h.mux.HandleFunc("GET /mod/reports", h.requireWriteAccessHandler(h.moderationReports))
	h.mux.HandleFunc("POST /mod/reports/{id}/resolve", h.requireWriteAccessHandler(h.moderationReportResolve))
}

func (h *handler) registerAdminReportRoutes() {
	h.mux.HandleFunc("GET /admin/reports", h.requireAdmin(h.adminReports))
	h.mux.HandleFunc("POST /admin/reports/{id}/resolve", h.requireAdmin(h.adminReportResolve))
}

func (h *handler) renderReportError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	case errors.Is(err, forum.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to view or handle reports.")
	case errors.Is(err, forum.ErrReportNotOpen):
		h.renderStatus(w, r, http.StatusConflict, "Report already handled", "This report has already been resolved or dismissed.")
	case errors.Is(err, forum.ErrPageOutOfRange):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	case errors.Is(err, forum.ErrValidation):
		h.renderStatus(w, r, http.StatusBadRequest, "Check your input", err.Error())
	default:
		h.logger.Error("report action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}

func (h *handler) reportSubmit(w http.ResponseWriter, r *http.Request) {
	postID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	if !h.checkRateLimit(w, r, "report", "rate_limit.report_per_hour", 5, time.Hour) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", "The submitted form could not be parsed.")
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	reason := r.PostFormValue("reason")
	details := r.PostFormValue("details")
	created, err := h.forums.SubmitReport(r.Context(), viewer, postID, reason, details)
	if err != nil {
		h.renderReportError(w, r, "submit_report", err)
		return
	}
	h.redirectWithFlash(w, r, fmt.Sprintf("/p/%d", created.TargetID), "success", "Report submitted.")
}

func canonicalReportStatus(raw string) string {
	status := strings.ToLower(strings.TrimSpace(raw))
	if status == "" {
		return store.ReportStatusOpen
	}
	return status
}

func reportStatusOptions(basePath, status string) []pages.ReportStatusOption {
	options := []pages.ReportStatusOption{
		{Value: store.ReportStatusOpen, Label: "Open"},
		{Value: store.ReportStatusResolved, Label: "Resolved"},
		{Value: store.ReportStatusDismissed, Label: "Dismissed"},
		{Value: "all", Label: "All"},
	}
	for i := range options {
		href := basePath
		if options[i].Value != store.ReportStatusOpen {
			href += "?status=" + url.QueryEscape(options[i].Value)
		}
		options[i].Href = href
		options[i].Active = options[i].Value == status
	}
	return options
}

func paginationDataWithQuery(basePath string, query url.Values, page, totalPages int64) partials.PaginationData {
	data := partials.PaginationData{Page: page, TotalPages: totalPages}
	buildHref := func(target int64) string {
		values := url.Values{}
		for key, entries := range query {
			values[key] = append([]string(nil), entries...)
		}
		if target > 1 {
			values.Set("page", strconv.FormatInt(target, 10))
		} else {
			values.Del("page")
		}
		if len(values) == 0 {
			return basePath
		}
		return basePath + "?" + values.Encode()
	}
	if page > 1 {
		data.PrevHref = buildHref(page - 1)
	}
	if page < totalPages {
		data.NextHref = buildHref(page + 1)
	}
	return data
}

func reportExcerpt(raw string, markdownConfig markdown.Config) string {
	text := markdown.PlainTextWithConfig(raw, markdownConfig)
	runes := []rune(text)
	if len(runes) <= reportExcerptRunes {
		return text
	}
	return strings.TrimSpace(string(runes[:reportExcerptRunes])) + "…"
}

func (h *handler) reportQueueData(r *http.Request, viewer *appauth.Viewer, adminView bool, statusRaw string, pageNumber int64) (pages.ReportQueueData, error) {
	ctx := r.Context()
	queue, err := h.forums.ListReports(ctx, viewer, statusRaw, pageNumber, forum.DefaultReportsPerPage)
	if err != nil {
		return pages.ReportQueueData{}, err
	}
	formatter, err := h.displayFormatter(ctx, viewer)
	if err != nil {
		return pages.ReportQueueData{}, err
	}
	markdownConfig, err := markdown.ConfigFromStore(ctx, h.store)
	if err != nil {
		return pages.ReportQueueData{}, err
	}
	userIDs := make([]string, 0, len(queue.Reports)*2)
	for _, listing := range queue.Reports {
		userIDs = append(userIDs, listing.Report.ReporterUserID)
		if listing.Report.ResolvedBy != nil && *listing.Report.ResolvedBy != "" {
			userIDs = append(userIDs, *listing.Report.ResolvedBy)
		}
	}
	usernames, err := h.store.LookupUsernames(ctx, userIDs)
	if err != nil {
		return pages.ReportQueueData{}, err
	}
	basePath := "/mod/reports"
	resolveBase := "/mod/reports"
	if adminView {
		basePath = "/admin/reports"
		resolveBase = "/admin/reports"
	}
	status := canonicalReportStatus(statusRaw)
	rows := make([]pages.ReportRow, 0, len(queue.Reports))
	for _, listing := range queue.Reports {
		report := listing.Report
		reporterName := usernames[report.ReporterUserID]
		reporterHref := ""
		if reporterName != "" {
			reporterHref = userHref(forum.UserSummary{ID: report.ReporterUserID, Username: reporterName})
		} else {
			reporterName = report.ReporterUserID
		}
		resolvedBy := ""
		if report.ResolvedBy != nil && *report.ResolvedBy != "" {
			resolvedBy = usernames[*report.ResolvedBy]
			if resolvedBy == "" {
				resolvedBy = *report.ResolvedBy
			}
		}
		resolvedAt := ""
		if report.ResolvedAt != nil {
			resolvedAt = formatter.TimeValue(*report.ResolvedAt)
		}
		row := pages.ReportRow{
			ID:            report.ID,
			Status:        report.Status,
			ReporterName:  reporterName,
			ReporterHref:  reporterHref,
			CreatedAt:     formatter.TimeValue(report.CreatedAt),
			Reason:        report.Reason,
			Details:       report.Details,
			PostReference: fmt.Sprintf("Post #%d", listing.PostNumber),
			PostHref:      fmt.Sprintf("/p/%d", listing.PostID),
			PostExcerpt:   reportExcerpt(listing.PostBodyMD, markdownConfig),
			TopicTitle:    listing.TopicTitle,
			ForumTitle:    listing.ForumTitle,
			TargetDeleted: listing.PostDeleted || listing.TopicDeleted,
			ResolvedBy:    resolvedBy,
			ResolvedAt:    resolvedAt,
			ResolveAction: fmt.Sprintf("%s/%d/resolve", resolveBase, report.ID),
			IsOpen:        report.Status == store.ReportStatusOpen,
		}
		rows = append(rows, row)
	}
	query := url.Values{}
	if status != store.ReportStatusOpen {
		query.Set("status", status)
	}
	return pages.ReportQueueData{
		Status:        status,
		StatusOptions: reportStatusOptions(basePath, status),
		Reports:       rows,
		Total:         queue.Total,
		Pagination:    paginationDataWithQuery(basePath, query, queue.Page, queue.TotalPages),
		EmptyMessage:  "No reports match this filter.",
	}, nil
}

func (h *handler) serveReportQueue(w http.ResponseWriter, r *http.Request, adminView bool) {
	if !h.requireBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	statusRaw := r.URL.Query().Get("status")
	pageNumber := parsePageNumber(r.URL.Query().Get("page"))
	queueData, err := h.reportQueueData(r, viewer, adminView, statusRaw, pageNumber)
	if err != nil {
		h.renderReportError(w, r, "report_queue", err)
		return
	}
	basePath := "/mod/reports"
	if adminView {
		basePath = "/admin/reports"
	}
	if adminView {
		h.renderAdminPage(w, r, http.StatusOK, "Reports", "Review the moderation report queue.", basePath, func(page layouts.Page) templ.Component {
			return pages.AdminReports(pages.AdminReportsData{Page: page, Queue: queueData})
		})
		return
	}
	w.Header().Set("Cache-Control", accountPageCacheControl)
	breadcrumbs := []partials.Breadcrumb{
		{Label: "Forums", Href: "/"},
		{Label: "Report queue"},
	}
	h.renderPage(w, r, http.StatusOK, "Report queue", "Review reported posts in the forums you moderate.", basePath, func(page layouts.Page) templ.Component {
		return pages.ModerationReports(pages.ModerationReportsData{
			Page:        page,
			Breadcrumbs: breadcrumbs,
			Queue:       queueData,
		})
	})
}

func (h *handler) moderationReports(w http.ResponseWriter, r *http.Request) {
	h.serveReportQueue(w, r, false)
}

func (h *handler) adminReports(w http.ResponseWriter, r *http.Request) {
	h.serveReportQueue(w, r, true)
}

func (h *handler) patchReportQueue(w http.ResponseWriter, r *http.Request, viewer *appauth.Viewer, adminView bool, statusRaw string, pageNumber int64, notice string) {
	queueData, err := h.reportQueueData(r, viewer, adminView, statusRaw, pageNumber)
	if err != nil && errors.Is(err, forum.ErrPageOutOfRange) && pageNumber > 1 {
		queueData, err = h.reportQueueData(r, viewer, adminView, statusRaw, 1)
	}
	if err != nil {
		h.renderReportError(w, r, "report_queue", err)
		return
	}
	queueData.Notice = notice
	if err := datastar.WriteSSE(w, r, []datastar.Element{{ID: "report-queue", Component: pages.ReportQueueContent(queueData)}}, map[string]any{}); err != nil {
		h.logger.Error("report queue patch failed", "error", err)
	}
}

func (h *handler) resolveReportRequest(w http.ResponseWriter, r *http.Request, adminView bool) {
	reportID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", "The submitted form could not be parsed.")
		return
	}
	outcome := firstNonEmpty(
		r.PostFormValue("action"),
		r.PostFormValue("status"),
		r.PostFormValue("resolution"),
	)
	viewer := appauth.ViewerFromContext(r.Context())
	updated, err := h.forums.ResolveReport(r.Context(), viewer, reportID, outcome)
	if err != nil {
		if datastar.IsRequest(r) && errors.Is(err, forum.ErrReportNotOpen) {
			h.patchReportQueue(w, r, viewer, adminView, r.PostFormValue("return_status"), parsePageNumber(r.PostFormValue("return_page")), "This report has already been resolved or dismissed.")
			return
		}
		actionName := "resolve_report"
		if adminView {
			actionName = "admin_resolve_report"
		}
		h.renderReportError(w, r, actionName, err)
		return
	}
	message := "Report resolved."
	if updated.Status == store.ReportStatusDismissed {
		message = "Report dismissed."
	}
	if datastar.IsRequest(r) {
		h.patchReportQueue(w, r, viewer, adminView, r.PostFormValue("return_status"), parsePageNumber(r.PostFormValue("return_page")), message)
		return
	}
	redirectPath := "/mod/reports"
	if adminView {
		redirectPath = "/admin/reports"
	}
	h.redirectWithFlash(w, r, redirectPath, "success", message)
}

func (h *handler) moderationReportResolve(w http.ResponseWriter, r *http.Request) {
	h.resolveReportRequest(w, r, false)
}

func (h *handler) adminReportResolve(w http.ResponseWriter, r *http.Request) {
	h.resolveReportRequest(w, r, true)
}
