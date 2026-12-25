package http

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
	adminpkg "github.com/dlukt/gobb/internal/admin"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

func (h *handler) registerAdminUserRoutes() {
	h.mux.HandleFunc("GET /admin/users", h.requireAdmin(h.adminUsersList))
	h.mux.HandleFunc("GET /admin/users/{id}", h.requireAdmin(h.adminUserDetail))
	h.mux.HandleFunc("POST /admin/users/{id}/username", h.requireAdmin(h.adminUserUsername))
	h.mux.HandleFunc("POST /admin/users/{id}/role", h.requireAdmin(h.adminUserRole))
	h.mux.HandleFunc("POST /admin/users/{id}/sessions/revoke", h.requireAdmin(h.adminUserRevokeSessions))
	h.mux.HandleFunc("POST /admin/users/{id}/groups", h.requireAdmin(h.adminUserGroupAdd))
	h.mux.HandleFunc("POST /admin/users/{id}/groups/{groupID}/remove", h.requireAdmin(h.adminUserGroupRemove))
	h.mux.HandleFunc("POST /admin/users/{id}/ban", h.requireAdmin(h.adminUserBan))
}

func (h *handler) requireAdminUserService(w http.ResponseWriter, r *http.Request) bool {
	if h.adminUsers != nil {
		return true
	}
	h.logger.Error("admin user service is not configured", "method", r.Method, "path", r.URL.Path)
	h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	return false
}

func (h *handler) renderAdminUserError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, adminpkg.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Administrator access required", "You do not have permission to access the administration area.")
	case errors.Is(err, store.ErrNotFound):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	case errors.Is(err, adminpkg.ErrValidation):
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", err.Error())
	default:
		h.logger.Error("admin user action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}

func adminUserValidationMessage(err error) string {
	var validation *adminpkg.ValidationError
	if errors.As(err, &validation) {
		return validation.Message
	}
	return ""
}

func (h *handler) adminUsersList(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminUserService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(query) > 100 {
		query = string([]rune(query)[:100])
	}
	userPage, err := h.adminUsers.ListUsers(r.Context(), viewer, query, parsePageNumber(r.URL.Query().Get("page")))
	if err != nil {
		h.renderAdminUserError(w, r, "admin_users", err)
		return
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderAdminUserError(w, r, "admin_users", err)
		return
	}
	rows := make([]pages.AdminUserRow, 0, len(userPage.Users))
	for _, user := range userPage.Users {
		rows = append(rows, pages.AdminUserRow{
			ID:          user.ID,
			Username:    user.Username,
			Email:       user.Email,
			Role:        user.Role,
			IsVerified:  user.IsVerified,
			IsAdmin:     user.Role == "admin",
			CreatedAt:   formatter.TimeValue(user.CreatedAt),
			LastLoginAt: formatter.Time(user.LastLoginAt),
			DetailHref:  "/admin/users/" + url.PathEscape(user.ID),
			ProfileHref: userHref(forum.UserSummary{ID: user.ID, Username: user.Username}),
		})
	}
	params := url.Values{}
	if query != "" {
		params.Set("q", query)
	}
	h.renderAdminPage(w, r, http.StatusOK, "Users", "Search users and manage roles, usernames, sessions, groups, and bans.", "/admin/users", func(page layouts.Page) templ.Component {
		return pages.AdminUsers(pages.AdminUsersData{
			Page:       page,
			Query:      query,
			Users:      rows,
			First:      userPage.First,
			Last:       userPage.Last,
			Total:      userPage.Total,
			Pagination: paginationDataWithQuery("/admin/users", params, userPage.Page, userPage.TotalPages),
		})
	})
}

func (h *handler) loadAdminUserDetailData(r *http.Request, userID string) (pages.AdminUserDetailData, error) {
	viewer := appauth.ViewerFromContext(r.Context())
	detail, err := h.adminUsers.GetUser(r.Context(), viewer, userID)
	if err != nil {
		return pages.AdminUserDetailData{}, err
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		return pages.AdminUserDetailData{}, err
	}
	memberIDs := make(map[int64]bool, len(detail.Groups))
	groupRows := make([]pages.AdminUserGroupRow, 0, len(detail.Groups))
	for _, group := range detail.Groups {
		memberIDs[group.ID] = true
		groupRows = append(groupRows, pages.AdminUserGroupRow{
			ID:           group.ID,
			Name:         group.Name,
			Slug:         group.Slug,
			IsSystem:     group.IsSystem,
			EditHref:     fmt.Sprintf("/admin/groups/%d/edit", group.ID),
			RemoveAction: fmt.Sprintf("/admin/users/%s/groups/%d/remove", url.PathEscape(detail.User.ID), group.ID),
		})
	}
	availableGroups := make([]pages.Option, 0, len(detail.AllGroups))
	for _, group := range detail.AllGroups {
		if memberIDs[group.ID] {
			continue
		}
		availableGroups = append(availableGroups, pages.Option{
			Value: strconv.FormatInt(group.ID, 10),
			Label: group.Name,
		})
	}
	verifiedAt := ""
	if detail.User.VerifiedAt != nil {
		verifiedAt = formatter.TimeValue(*detail.User.VerifiedAt)
	}
	return pages.AdminUserDetailData{
		UserID:            detail.User.ID,
		Username:          detail.User.Username,
		Email:             detail.User.Email,
		Role:              detail.User.Role,
		IsVerified:        detail.User.IsVerified,
		IsAdmin:           detail.User.Role == "admin",
		CreatedAt:         formatter.TimeValue(detail.User.CreatedAt),
		LastLoginAt:       formatter.Time(detail.User.LastLoginAt),
		VerifiedAt:        verifiedAt,
		PublicProfileHref: userHref(forum.UserSummary{ID: detail.User.ID, Username: detail.User.Username}),
		Bio:               detail.Profile.Bio,
		Location:          detail.Profile.Location,
		Website:           detail.Profile.Website,
		PostCount:         detail.Profile.PostCount,
		TopicCount:        detail.Profile.TopicCount,
		Groups:            groupRows,
		AvailableGroups:   availableGroups,
		UsernameValue:     detail.User.Username,
		RoleValue:         detail.User.Role,
		RoleOptions: []pages.Option{
			{Value: "user", Label: "User"},
			{Value: "admin", Label: "Administrator"},
		},
	}, nil
}

func (h *handler) renderAdminUserDetail(w http.ResponseWriter, r *http.Request, status int, data pages.AdminUserDetailData) {
	canonical := "/admin/users/" + url.PathEscape(data.UserID)
	h.renderAdminPage(w, r, status, "User: "+data.Username, "Manage account details, roles, sessions, groups, and bans.", canonical, func(page layouts.Page) templ.Component {
		data.Page = page
		return pages.AdminUserDetail(data)
	})
}

func (h *handler) adminUserDetail(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminUserService(w, r) {
		return
	}
	data, err := h.loadAdminUserDetailData(r, r.PathValue("id"))
	if err != nil {
		h.renderAdminUserError(w, r, "admin_user_detail", err)
		return
	}
	h.renderAdminUserDetail(w, r, http.StatusOK, data)
}

func (h *handler) adminUserUsername(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminUserService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	userID := r.PathValue("id")
	username := r.PostFormValue("username")
	viewer := appauth.ViewerFromContext(r.Context())
	if _, err := h.adminUsers.UpdateUsername(r.Context(), viewer, userID, username); err != nil {
		if errors.Is(err, adminpkg.ErrValidation) {
			data, loadErr := h.loadAdminUserDetailData(r, userID)
			if loadErr != nil {
				h.renderAdminUserError(w, r, "admin_user_username", loadErr)
				return
			}
			data.UsernameValue = username
			data.UsernameError = adminUserValidationMessage(err)
			if data.UsernameError == "" {
				data.UsernameError = "Enter a valid username."
			}
			h.renderAdminUserDetail(w, r, http.StatusBadRequest, data)
			return
		}
		h.renderAdminUserError(w, r, "admin_user_username", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/users/"+url.PathEscape(userID), "success", "Username updated.")
}

func (h *handler) adminUserRole(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminUserService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	userID := r.PathValue("id")
	role := strings.TrimSpace(r.PostFormValue("role"))
	viewer := appauth.ViewerFromContext(r.Context())
	if err := h.adminUsers.SetRole(r.Context(), viewer, userID, role); err != nil {
		if errors.Is(err, adminpkg.ErrValidation) {
			data, loadErr := h.loadAdminUserDetailData(r, userID)
			if loadErr != nil {
				h.renderAdminUserError(w, r, "admin_user_role", loadErr)
				return
			}
			data.RoleError = adminUserValidationMessage(err)
			if data.RoleError == "" {
				data.RoleError = "Choose a valid role."
			}
			h.renderAdminUserDetail(w, r, http.StatusBadRequest, data)
			return
		}
		h.renderAdminUserError(w, r, "admin_user_role", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/users/"+url.PathEscape(userID), "success", "Role updated.")
}

func (h *handler) adminUserRevokeSessions(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminUserService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	userID := r.PathValue("id")
	viewer := appauth.ViewerFromContext(r.Context())
	if err := h.adminUsers.RevokeSessions(r.Context(), viewer, userID); err != nil {
		h.renderAdminUserError(w, r, "admin_user_sessions_revoke", err)
		return
	}
	if string(viewer.User.ID) == userID && h.auth != nil {
		h.auth.ClearSession(w)
		h.redirectWithFlash(w, r, "/login", "success", "All sessions have been revoked. Please sign in again.")
		return
	}
	h.redirectWithFlash(w, r, "/admin/users/"+url.PathEscape(userID), "success", "Sessions revoked.")
}

func (h *handler) adminUserGroupAdd(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminUserService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	userID := r.PathValue("id")
	viewer := appauth.ViewerFromContext(r.Context())
	groupID, ok := parsePositiveInt(r.PostFormValue("group_id"))
	if !ok {
		data, loadErr := h.loadAdminUserDetailData(r, userID)
		if loadErr != nil {
			h.renderAdminUserError(w, r, "admin_user_group_add", loadErr)
			return
		}
		data.GroupError = "Choose a group."
		h.renderAdminUserDetail(w, r, http.StatusBadRequest, data)
		return
	}
	if _, err := h.adminUsers.AddGroup(r.Context(), viewer, userID, groupID); err != nil {
		if errors.Is(err, adminpkg.ErrValidation) {
			data, loadErr := h.loadAdminUserDetailData(r, userID)
			if loadErr != nil {
				h.renderAdminUserError(w, r, "admin_user_group_add", loadErr)
				return
			}
			data.GroupError = adminUserValidationMessage(err)
			if data.GroupError == "" {
				data.GroupError = "Choose a valid group."
			}
			h.renderAdminUserDetail(w, r, http.StatusBadRequest, data)
			return
		}
		h.renderAdminUserError(w, r, "admin_user_group_add", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/users/"+url.PathEscape(userID), "success", "Group membership added.")
}

func (h *handler) adminUserGroupRemove(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminUserService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	userID := r.PathValue("id")
	groupID, ok := parsePositiveInt(r.PathValue("groupID"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	if err := h.adminUsers.RemoveGroup(r.Context(), viewer, userID, groupID); err != nil {
		h.renderAdminUserError(w, r, "admin_user_group_remove", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/users/"+url.PathEscape(userID), "success", "Group membership removed.")
}

func (h *handler) adminUserBan(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminUserService(w, r) || !h.requireAdminBanService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	userID := r.PathValue("id")
	values := pages.AdminBanValues{
		User:      userID,
		Reason:    r.PostFormValue("reason"),
		ExpiresAt: strings.TrimSpace(r.PostFormValue("expires_at")),
	}
	expires, err := parseBanExpiry(values.ExpiresAt)
	if err != nil {
		data, loadErr := h.loadAdminUserDetailData(r, userID)
		if loadErr != nil {
			h.renderAdminUserError(w, r, "admin_user_ban", loadErr)
			return
		}
		data.BanReason = values.Reason
		data.BanExpires = values.ExpiresAt
		data.BanError = "Enter a valid expiry date in the future, or leave it blank."
		h.renderAdminUserDetail(w, r, http.StatusBadRequest, data)
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	if _, err := h.adminBans.CreateBan(r.Context(), viewer, adminpkg.BanInput{
		User:      userID,
		Reason:    values.Reason,
		ExpiresAt: expires,
	}); err != nil {
		if errors.Is(err, adminpkg.ErrValidation) {
			data, loadErr := h.loadAdminUserDetailData(r, userID)
			if loadErr != nil {
				h.renderAdminUserError(w, r, "admin_user_ban", loadErr)
				return
			}
			data.BanReason = values.Reason
			data.BanExpires = values.ExpiresAt
			data.BanError = adminUserValidationMessage(err)
			if data.BanError == "" {
				data.BanError = "Check the ban details and try again."
			}
			h.renderAdminUserDetail(w, r, http.StatusBadRequest, data)
			return
		}
		h.renderAdminBanError(w, r, "admin_user_ban", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/users/"+url.PathEscape(userID), "success", "User banned.")
}

func parseBanExpiry(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", time.RFC3339} {
		parsed, err := time.ParseInLocation(layout, raw, time.UTC)
		if err == nil {
			value := parsed.UTC()
			return &value, nil
		}
	}
	return nil, errors.New("invalid expiry time")
}
