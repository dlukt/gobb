package http

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/deicod/auth/core"
	adminpkg "github.com/dlukt/gobb/internal/admin"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

const adminGroupsDescription = "Manage system and custom groups, membership, and permissions."

func (h *handler) registerAdminGroupRoutes() {
	h.mux.HandleFunc("GET /admin/groups", h.requireAdmin(h.adminGroupsList))
	h.mux.HandleFunc("POST /admin/groups", h.requireAdmin(h.adminGroupCreate))
	h.mux.HandleFunc("GET /admin/groups/{id}/edit", h.requireAdmin(h.adminGroupEdit))
	h.mux.HandleFunc("POST /admin/groups/{id}", h.requireAdmin(h.adminGroupUpdate))
	h.mux.HandleFunc("POST /admin/groups/{id}/delete", h.requireAdmin(h.adminGroupDelete))
	h.mux.HandleFunc("POST /admin/groups/{id}/global-permissions", h.requireAdmin(h.adminGroupGlobalPermissions))
	h.mux.HandleFunc("POST /admin/groups/{id}/members", h.requireAdmin(h.adminGroupMemberAdd))
	h.mux.HandleFunc("POST /admin/groups/{id}/members/{userID}/remove", h.requireAdmin(h.adminGroupMemberRemove))
	h.mux.HandleFunc("GET /admin/groups/{id}/permissions", h.requireAdmin(h.adminGroupPermissions))
	h.mux.HandleFunc("POST /admin/groups/{id}/permissions", h.requireAdmin(h.adminGroupPermissionsUpdate))
}

func (h *handler) requireAdminGroupService(w http.ResponseWriter, r *http.Request) bool {
	if h.adminGroups != nil {
		return true
	}
	h.logger.Error("admin group service is not configured", "method", r.Method, "path", r.URL.Path)
	h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	return false
}

const maxAdminGroupFormBytes = 2 << 20

func (h *handler) parseAdminGroupForm(w http.ResponseWriter, r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", "The submitted form could not be parsed.")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminGroupFormBytes)
	if err := r.ParseForm(); err != nil {
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", "The submitted form could not be parsed.")
		return false
	}
	return true
}

func (h *handler) renderAdminGroupError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, adminpkg.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Administrator access required", "You do not have permission to access the administration area.")
	case errors.Is(err, store.ErrNotFound):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	case errors.Is(err, adminpkg.ErrSystemGroup):
		h.renderStatus(w, r, http.StatusConflict, "System group cannot be deleted", "System groups are required by board behavior and cannot be deleted.")
	case errors.Is(err, adminpkg.ErrForumMatrixStale):
		h.renderStatus(w, r, http.StatusConflict, "Forum list changed", "The set of forums changed since this page was loaded. Reload the permission matrix and save again.")
	case errors.Is(err, adminpkg.ErrValidation):
		message := adminGroupValidationMessage(err)
		if message == "" {
			message = "Check the submitted values and try again."
		}
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", message)
	default:
		h.logger.Error("admin group action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}

func adminGroupValidationMessage(err error) string {
	var validation *adminpkg.ValidationError
	if errors.As(err, &validation) {
		return validation.Message
	}
	return ""
}

func adminGlobalPermissionOptions() []pages.AdminGroupPermissionOption {
	return []pages.AdminGroupPermissionOption{
		{Value: string(forum.GlobalPermissionViewMembers), Label: "View members", Description: "Allow viewing the member list."},
		{Value: string(forum.GlobalPermissionSearch), Label: "Search", Description: "Allow using board search."},
		{Value: string(forum.GlobalPermissionUsePM), Label: "Use private messages", Description: "Allow sending and receiving private messages."},
	}
}

func adminForumPermissionOptions() []pages.AdminForumPermissionOption {
	return []pages.AdminForumPermissionOption{
		{Value: string(forum.PermissionView), Label: "View", Description: "See the forum and its topics."},
		{Value: string(forum.PermissionPostTopic), Label: "Post topic", Description: "Start new topics in the forum."},
		{Value: string(forum.PermissionReply), Label: "Reply", Description: "Reply to topics in the forum."},
		{Value: string(forum.PermissionAttach), Label: "Attach", Description: "Upload attachments in the forum."},
		{Value: string(forum.PermissionModerate), Label: "Moderate", Description: "Moderate topics and posts in the forum."},
	}
}

func adminGroupInputFromRequest(r *http.Request) (adminpkg.GroupInput, pages.AdminGroupValues) {
	values := pages.AdminGroupValues{
		Name:        r.PostFormValue("name"),
		Slug:        r.PostFormValue("slug"),
		Description: r.PostFormValue("description"),
	}
	return adminpkg.GroupInput{
		Name:        values.Name,
		Slug:        values.Slug,
		Description: values.Description,
	}, values
}

func adminGroupFormErrors(err error) (pages.AdminGroupErrors, bool) {
	var validation *adminpkg.ValidationError
	if !errors.As(err, &validation) {
		if errors.Is(err, adminpkg.ErrValidation) {
			return pages.AdminGroupErrors{}, true
		}
		return pages.AdminGroupErrors{}, false
	}
	var errs pages.AdminGroupErrors
	switch validation.Field {
	case "name":
		errs.Name = validation.Message
	case "slug":
		errs.Slug = validation.Message
	case "description":
		errs.Description = validation.Message
	}
	return errs, true
}

func (h *handler) adminGroupsList(w http.ResponseWriter, r *http.Request) {
	h.renderAdminGroups(w, r, http.StatusOK, pages.AdminGroupValues{}, pages.AdminGroupErrors{})
}

func (h *handler) renderAdminGroups(w http.ResponseWriter, r *http.Request, status int, values pages.AdminGroupValues, errs pages.AdminGroupErrors) {
	if !h.requireAdminGroupService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	groups, err := h.adminGroups.ListGroups(r.Context(), viewer)
	if err != nil {
		h.renderAdminGroupError(w, r, "admin_groups", err)
		return
	}
	rows := make([]pages.AdminGroupRow, 0, len(groups))
	for _, group := range groups {
		permissions, err := h.adminGroups.ListGlobalPermissions(r.Context(), viewer, group.ID)
		if err != nil {
			h.renderAdminGroupError(w, r, "admin_groups", err)
			return
		}
		idText := strconv.FormatInt(group.ID, 10)
		rows = append(rows, pages.AdminGroupRow{
			ID:                group.ID,
			Name:              group.Name,
			Slug:              group.Slug,
			Description:       group.Description,
			IsSystem:          group.IsSystem,
			GlobalPermissions: permissions,
			EditHref:          "/admin/groups/" + idText + "/edit",
			PermissionsHref:   "/admin/groups/" + idText + "/permissions",
			DeleteAction:      "/admin/groups/" + idText + "/delete",
		})
	}
	h.renderAdminPage(w, r, status, "Groups", adminGroupsDescription, "/admin/groups", func(page layouts.Page) templ.Component {
		return pages.AdminGroups(pages.AdminGroupsData{
			Page:         page,
			Groups:       rows,
			CreateValues: values,
			CreateErrors: errs,
		})
	})
}

func (h *handler) adminGroupCreate(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminGroupService(w, r) {
		return
	}
	if !h.parseAdminGroupForm(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	input, values := adminGroupInputFromRequest(r)
	if _, err := h.adminGroups.CreateGroup(r.Context(), viewer, input); err != nil {
		if errs, ok := adminGroupFormErrors(err); ok {
			h.renderAdminGroups(w, r, http.StatusBadRequest, values, errs)
			return
		}
		h.renderAdminGroupError(w, r, "admin_group_create", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/groups", "success", "Group created.")
}

func (h *handler) buildAdminGroupEditData(r *http.Request, id int64) (pages.AdminGroupEditData, error) {
	viewer := appauth.ViewerFromContext(r.Context())
	group, err := h.adminGroups.GetGroup(r.Context(), viewer, id)
	if err != nil {
		return pages.AdminGroupEditData{}, err
	}
	permissions, err := h.adminGroups.ListGlobalPermissions(r.Context(), viewer, id)
	if err != nil {
		return pages.AdminGroupEditData{}, err
	}
	members, err := h.adminGroups.ListGroupMembers(r.Context(), viewer, id)
	if err != nil {
		return pages.AdminGroupEditData{}, err
	}
	globalSet := make(map[string]bool, len(permissions))
	for _, permission := range permissions {
		globalSet[permission] = true
	}
	memberRows := make([]pages.AdminGroupMemberRow, 0, len(members))
	for _, member := range members {
		memberRows = append(memberRows, pages.AdminGroupMemberRow{
			ID:           member.ID,
			Username:     member.Username,
			Email:        member.Email,
			Role:         member.Role,
			IsAdmin:      member.Role == string(core.RoleAdmin),
			RemoveAction: fmt.Sprintf("/admin/groups/%d/members/%s/remove", group.ID, member.ID),
		})
	}
	return pages.AdminGroupEditData{
		GroupID:                 group.ID,
		Name:                    group.Name,
		Slug:                    group.Slug,
		IsSystem:                group.IsSystem,
		Values:                  pages.AdminGroupValues{Name: group.Name, Slug: group.Slug, Description: group.Description},
		GlobalPermissionOptions: adminGlobalPermissionOptions(),
		GlobalPermissions:       globalSet,
		Members:                 memberRows,
		PermissionsHref:         fmt.Sprintf("/admin/groups/%d/permissions", group.ID),
		DeleteAction:            fmt.Sprintf("/admin/groups/%d/delete", group.ID),
		CancelHref:              "/admin/groups",
		CanDelete:               !group.IsSystem,
	}, nil
}

func (h *handler) renderAdminGroupEdit(w http.ResponseWriter, r *http.Request, status int, data pages.AdminGroupEditData) {
	canonical := fmt.Sprintf("/admin/groups/%d/edit", data.GroupID)
	h.renderAdminPage(w, r, status, "Edit group", "Update group details, global permissions, and membership.", canonical, func(page layouts.Page) templ.Component {
		data.Page = page
		return pages.AdminGroupEdit(data)
	})
}

func (h *handler) adminGroupEdit(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminGroupService(w, r) {
		return
	}
	data, err := h.buildAdminGroupEditData(r, id)
	if err != nil {
		h.renderAdminGroupError(w, r, "admin_group_edit", err)
		return
	}
	h.renderAdminGroupEdit(w, r, http.StatusOK, data)
}

func (h *handler) adminGroupUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminGroupService(w, r) {
		return
	}
	if !h.parseAdminGroupForm(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	input, values := adminGroupInputFromRequest(r)
	if _, err := h.adminGroups.UpdateGroup(r.Context(), viewer, id, input); err != nil {
		if errs, ok := adminGroupFormErrors(err); ok {
			data, loadErr := h.buildAdminGroupEditData(r, id)
			if loadErr != nil {
				h.renderAdminGroupError(w, r, "admin_group_update", loadErr)
				return
			}
			data.Values = values
			data.Errors = errs
			h.renderAdminGroupEdit(w, r, http.StatusBadRequest, data)
			return
		}
		h.renderAdminGroupError(w, r, "admin_group_update", err)
		return
	}
	h.redirectWithFlash(w, r, fmt.Sprintf("/admin/groups/%d/edit", id), "success", "Group updated.")
}

func (h *handler) adminGroupDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminGroupService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	if err := h.adminGroups.DeleteGroup(r.Context(), viewer, id); err != nil {
		h.renderAdminGroupError(w, r, "admin_group_delete", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/groups", "success", "Group deleted.")
}

func (h *handler) adminGroupGlobalPermissions(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminGroupService(w, r) {
		return
	}
	if !h.parseAdminGroupForm(w, r) {
		return
	}
	if r.PostFormValue("global_permissions_submitted") != "1" {
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", "The submitted form is incomplete.")
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	permissions := r.PostForm["permissions"]
	if _, err := h.adminGroups.SetGlobalPermissions(r.Context(), viewer, id, permissions); err != nil {
		if errors.Is(err, adminpkg.ErrValidation) {
			data, loadErr := h.buildAdminGroupEditData(r, id)
			if loadErr != nil {
				h.renderAdminGroupError(w, r, "admin_group_global_permissions", loadErr)
				return
			}
			data.GlobalError = adminGroupValidationMessage(err)
			if data.GlobalError == "" {
				data.GlobalError = "Choose only valid global permissions."
			}
			h.renderAdminGroupEdit(w, r, http.StatusBadRequest, data)
			return
		}
		h.renderAdminGroupError(w, r, "admin_group_global_permissions", err)
		return
	}
	h.redirectWithFlash(w, r, fmt.Sprintf("/admin/groups/%d/edit", id), "success", "Global permissions updated.")
}

func (h *handler) adminGroupMemberAdd(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminGroupService(w, r) {
		return
	}
	if !h.parseAdminGroupForm(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	identifier := r.PostFormValue("user")
	if _, err := h.adminGroups.AddMember(r.Context(), viewer, id, identifier); err != nil {
		if errors.Is(err, adminpkg.ErrValidation) {
			data, loadErr := h.buildAdminGroupEditData(r, id)
			if loadErr != nil {
				h.renderAdminGroupError(w, r, "admin_group_member_add", loadErr)
				return
			}
			data.MemberInput = identifier
			data.MemberError = adminGroupValidationMessage(err)
			if data.MemberError == "" {
				data.MemberError = "User not found."
			}
			h.renderAdminGroupEdit(w, r, http.StatusBadRequest, data)
			return
		}
		h.renderAdminGroupError(w, r, "admin_group_member_add", err)
		return
	}
	h.redirectWithFlash(w, r, fmt.Sprintf("/admin/groups/%d/edit", id), "success", "Member added.")
}

func (h *handler) adminGroupMemberRemove(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminGroupService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	if err := h.adminGroups.RemoveMember(r.Context(), viewer, id, r.PathValue("userID")); err != nil {
		h.renderAdminGroupError(w, r, "admin_group_member_remove", err)
		return
	}
	h.redirectWithFlash(w, r, fmt.Sprintf("/admin/groups/%d/edit", id), "success", "Member removed.")
}

func parseForumPermissionForm(r *http.Request) (adminpkg.ForumPermissionInput, error) {
	if r.PostFormValue("forum_permissions_submitted") != "1" {
		return adminpkg.ForumPermissionInput{}, &adminpkg.ValidationError{
			Field:   "permissions",
			Message: "The submitted form is incomplete. Reload the permission matrix and try again.",
		}
	}
	input := adminpkg.ForumPermissionInput{
		ForumIDs: make([]int64, 0, len(r.PostForm["forum_id"])),
		Grants:   make(map[int64][]forum.Permission),
	}
	for _, raw := range r.PostForm["forum_id"] {
		forumID, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || forumID <= 0 {
			return adminpkg.ForumPermissionInput{}, &adminpkg.ValidationError{
				Field:   "permissions",
				Message: "The forum list could not be read. Reload the permission matrix and try again.",
			}
		}
		input.ForumIDs = append(input.ForumIDs, forumID)
	}
	for _, raw := range r.PostForm["grant"] {
		forumPart, permissionPart, ok := strings.Cut(strings.TrimSpace(raw), ":")
		if !ok {
			return adminpkg.ForumPermissionInput{}, &adminpkg.ValidationError{
				Field:   "permissions",
				Message: "Choose only valid forum permissions.",
			}
		}
		forumID, err := strconv.ParseInt(forumPart, 10, 64)
		if err != nil || forumID <= 0 {
			return adminpkg.ForumPermissionInput{}, &adminpkg.ValidationError{
				Field:   "permissions",
				Message: "Choose only valid forum permissions.",
			}
		}
		if !forum.IsValidPermission(permissionPart) {
			return adminpkg.ForumPermissionInput{}, &adminpkg.ValidationError{
				Field:   "permissions",
				Message: "Choose only valid forum permissions.",
			}
		}
		input.Grants[forumID] = append(input.Grants[forumID], forum.Permission(permissionPart))
	}
	return input, nil
}

func (h *handler) buildAdminGroupPermissionsData(r *http.Request, id int64) (pages.AdminForumPermissionsData, error) {
	viewer := appauth.ViewerFromContext(r.Context())
	group, err := h.adminGroups.GetGroup(r.Context(), viewer, id)
	if err != nil {
		return pages.AdminForumPermissionsData{}, err
	}
	matrix, err := h.adminGroups.ForumMatrix(r.Context(), viewer, id)
	if err != nil {
		return pages.AdminForumPermissionsData{}, err
	}
	categoryTitles := make(map[int64]string)
	if h.adminBoard != nil {
		categories, err := h.adminBoard.ListCategories(r.Context(), viewer)
		if err != nil {
			return pages.AdminForumPermissionsData{}, err
		}
		for _, category := range categories {
			categoryTitles[category.ID] = category.Title
		}
	}
	rows := make([]pages.AdminForumMatrixRow, 0, len(matrix.Forums))
	for _, board := range matrix.Forums {
		granted := make(map[string]bool)
		for permission, allowed := range matrix.Granted[board.ID] {
			if allowed {
				granted[string(permission)] = true
			}
		}
		rows = append(rows, pages.AdminForumMatrixRow{
			ForumID:       board.ID,
			Title:         board.Title,
			CategoryTitle: categoryTitles[board.CategoryID],
			IsSubforum:    board.ParentForumID != nil,
			Granted:       granted,
		})
	}
	return pages.AdminForumPermissionsData{
		GroupID:    group.ID,
		GroupName:  group.Name,
		GroupSlug:  group.Slug,
		Options:    adminForumPermissionOptions(),
		Rows:       rows,
		Action:     fmt.Sprintf("/admin/groups/%d/permissions", group.ID),
		CancelHref: fmt.Sprintf("/admin/groups/%d/edit", group.ID),
	}, nil
}

func (h *handler) renderAdminGroupPermissions(w http.ResponseWriter, r *http.Request, status int, data pages.AdminForumPermissionsData) {
	canonical := fmt.Sprintf("/admin/groups/%d/permissions", data.GroupID)
	h.renderAdminPage(w, r, status, "Forum permissions", "Choose forum permissions for this group.", canonical, func(page layouts.Page) templ.Component {
		data.Page = page
		return pages.AdminGroupForumPermissions(data)
	})
}

func (h *handler) adminGroupPermissions(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminGroupService(w, r) {
		return
	}
	data, err := h.buildAdminGroupPermissionsData(r, id)
	if err != nil {
		h.renderAdminGroupError(w, r, "admin_group_permissions", err)
		return
	}
	h.renderAdminGroupPermissions(w, r, http.StatusOK, data)
}

func (h *handler) adminGroupPermissionsUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminGroupService(w, r) {
		return
	}
	if !h.parseAdminGroupForm(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	input, parseErr := parseForumPermissionForm(r)
	if parseErr != nil {
		if errors.Is(parseErr, adminpkg.ErrValidation) {
			data, loadErr := h.buildAdminGroupPermissionsData(r, id)
			if loadErr != nil {
				h.renderAdminGroupError(w, r, "admin_group_permissions_update", loadErr)
				return
			}
			data.Error = adminGroupValidationMessage(parseErr)
			h.renderAdminGroupPermissions(w, r, http.StatusBadRequest, data)
			return
		}
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", "The submitted form could not be parsed.")
		return
	}
	if err := h.adminGroups.SetForumPermissions(r.Context(), viewer, id, input); err != nil {
		if errors.Is(err, adminpkg.ErrForumMatrixStale) {
			data, loadErr := h.buildAdminGroupPermissionsData(r, id)
			if loadErr != nil {
				h.renderAdminGroupError(w, r, "admin_group_permissions_update", loadErr)
				return
			}
			data.Error = "The set of forums changed since this page was loaded. Review the current permission matrix and save again."
			h.renderAdminGroupPermissions(w, r, http.StatusConflict, data)
			return
		}
		if errors.Is(err, adminpkg.ErrValidation) {
			data, loadErr := h.buildAdminGroupPermissionsData(r, id)
			if loadErr != nil {
				h.renderAdminGroupError(w, r, "admin_group_permissions_update", loadErr)
				return
			}
			data.Error = adminGroupValidationMessage(err)
			if data.Error == "" {
				data.Error = "Choose only valid forum permissions."
			}
			h.renderAdminGroupPermissions(w, r, http.StatusBadRequest, data)
			return
		}
		h.renderAdminGroupError(w, r, "admin_group_permissions_update", err)
		return
	}
	h.redirectWithFlash(w, r, fmt.Sprintf("/admin/groups/%d/permissions", id), "success", "Forum permissions updated.")
}
