package http

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	adminpkg "github.com/dlukt/gobb/internal/admin"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

const adminForumsDescription = "Manage forums, subforums, permissions, and archive state."

func (h *handler) registerAdminForumRoutes() {
	h.mux.HandleFunc("GET /admin/forums", h.requireAdmin(h.adminForums))
	h.mux.HandleFunc("POST /admin/forums", h.requireAdmin(h.adminForumCreate))
	h.mux.HandleFunc("GET /admin/forums/{id}/edit", h.requireAdmin(h.adminForumEdit))
	h.mux.HandleFunc("POST /admin/forums/{id}", h.requireAdmin(h.adminForumUpdate))
	h.mux.HandleFunc("POST /admin/forums/{id}/delete", h.requireAdmin(h.adminForumDelete))
	h.mux.HandleFunc("POST /admin/forums/{id}/move", h.requireAdmin(h.adminForumMove))
}

func adminCategoryOptions(categories []store.Category) []pages.Option {
	options := make([]pages.Option, 0, len(categories))
	for _, category := range categories {
		options = append(options, pages.Option{
			Value: strconv.FormatInt(category.ID, 10),
			Label: category.Title,
		})
	}
	return options
}

func adminParentForumOptions(categories []store.Category, forums []store.Forum, excludeID int64) []pages.Option {
	titles := make(map[int64]string, len(categories))
	for _, category := range categories {
		titles[category.ID] = category.Title
	}
	options := make([]pages.Option, 0)
	for _, board := range forums {
		if board.ParentForumID != nil || board.ID == excludeID {
			continue
		}
		label := board.Title
		if title := titles[board.CategoryID]; title != "" {
			label = title + " / " + board.Title
		}
		options = append(options, pages.Option{
			Value: strconv.FormatInt(board.ID, 10),
			Label: label,
		})
	}
	return options
}

func buildAdminForumRows(forums []store.Forum) []pages.AdminForumRow {
	byParent := make(map[int64][]store.Forum)
	for _, board := range forums {
		key := int64(0)
		if board.ParentForumID != nil {
			key = *board.ParentForumID
		}
		byParent[key] = append(byParent[key], board)
	}
	for key := range byParent {
		siblings := byParent[key]
		sort.Slice(siblings, func(i, j int) bool {
			if siblings[i].Position != siblings[j].Position {
				return siblings[i].Position < siblings[j].Position
			}
			return siblings[i].ID < siblings[j].ID
		})
		byParent[key] = siblings
	}
	rows := make([]pages.AdminForumRow, 0, len(forums))
	visited := make(map[int64]bool, len(forums))
	makeRow := func(board store.Forum, parentTitle string, isSubforum, canUp, canDown bool) pages.AdminForumRow {
		idText := strconv.FormatInt(board.ID, 10)
		return pages.AdminForumRow{
			ID:             board.ID,
			Title:          board.Title,
			Slug:           board.Slug,
			Description:    board.Description,
			ParentTitle:    parentTitle,
			IsSubforum:     isSubforum,
			IsArchived:     board.IsArchived,
			TopicCount:     board.TopicCount,
			EditHref:       "/admin/forums/" + idText + "/edit",
			MoveUpAction:   "/admin/forums/" + idText + "/move",
			MoveDownAction: "/admin/forums/" + idText + "/move",
			DeleteAction:   "/admin/forums/" + idText + "/delete",
			CanMoveUp:      canUp,
			CanMoveDown:    canDown,
		}
	}
	var walk func(parentID int64, parentTitle string, depth int)
	walk = func(parentID int64, parentTitle string, depth int) {
		siblings := byParent[parentID]
		for i, board := range siblings {
			if visited[board.ID] || depth > 4 {
				continue
			}
			visited[board.ID] = true
			rows = append(rows, makeRow(board, parentTitle, depth > 0, i > 0, i < len(siblings)-1))
			walk(board.ID, board.Title, depth+1)
		}
	}
	walk(0, "", 0)
	for _, board := range forums {
		if visited[board.ID] {
			continue
		}
		rows = append(rows, makeRow(board, "", board.ParentForumID != nil, false, false))
	}
	return rows
}

func buildAdminForumGroups(categories []store.Category, forums []store.Forum) []pages.AdminForumGroup {
	byCategory := make(map[int64][]store.Forum, len(categories))
	for _, board := range forums {
		byCategory[board.CategoryID] = append(byCategory[board.CategoryID], board)
	}
	groups := make([]pages.AdminForumGroup, 0, len(categories))
	for _, category := range categories {
		groups = append(groups, pages.AdminForumGroup{
			CategoryTitle: category.Title,
			CategoryHref:  fmt.Sprintf("/admin/categories/%d/edit", category.ID),
			Rows:          buildAdminForumRows(byCategory[category.ID]),
		})
	}
	return groups
}

func adminForumValuesFrom(board store.Forum) pages.AdminForumValues {
	values := pages.AdminForumValues{
		CategoryID:  strconv.FormatInt(board.CategoryID, 10),
		Title:       board.Title,
		Slug:        board.Slug,
		Description: board.Description,
		IsArchived:  board.IsArchived,
	}
	if board.ParentForumID != nil {
		values.ParentForumID = strconv.FormatInt(*board.ParentForumID, 10)
	}
	return values
}

func adminForumInputFromRequest(r *http.Request) (adminpkg.ForumInput, pages.AdminForumValues, pages.AdminForumErrors, bool) {
	_ = r.ParseForm()
	values := pages.AdminForumValues{
		CategoryID:    strings.TrimSpace(r.PostFormValue("category_id")),
		ParentForumID: strings.TrimSpace(r.PostFormValue("parent_forum_id")),
		Title:         r.PostFormValue("title"),
		Slug:          r.PostFormValue("slug"),
		Description:   r.PostFormValue("description"),
		IsArchived:    formCheckbox(r, "is_archived"),
		IsPrivate:     formCheckbox(r, "is_private"),
	}
	errs := pages.AdminForumErrors{}
	var categoryID int64
	if values.CategoryID == "" {
		errs.CategoryID = "Choose a category."
	} else if id, err := strconv.ParseInt(values.CategoryID, 10, 64); err != nil || id <= 0 {
		errs.CategoryID = "Choose a category."
	} else {
		categoryID = id
	}
	var parentID *int64
	if values.ParentForumID != "" {
		if id, err := strconv.ParseInt(values.ParentForumID, 10, 64); err != nil || id <= 0 {
			errs.ParentForumID = "Choose a valid parent forum or none."
		} else {
			parentID = &id
		}
	}
	input := adminpkg.ForumInput{
		CategoryID:    categoryID,
		ParentForumID: parentID,
		Title:         values.Title,
		Slug:          values.Slug,
		Description:   values.Description,
		IsArchived:    values.IsArchived,
		IsPrivate:     values.IsPrivate,
	}
	return input, values, errs, hasAdminForumErrors(errs)
}

func hasAdminForumErrors(errs pages.AdminForumErrors) bool {
	return errs.CategoryID != "" || errs.ParentForumID != "" ||
		errs.Title != "" || errs.Slug != "" || errs.Description != ""
}

func adminForumFormErrors(err error) (pages.AdminForumErrors, bool) {
	var validation *adminpkg.ValidationError
	if errors.As(err, &validation) {
		var errs pages.AdminForumErrors
		switch validation.Field {
		case "category_id":
			errs.CategoryID = validation.Message
		case "parent_forum_id":
			errs.ParentForumID = validation.Message
		case "title":
			errs.Title = validation.Message
		case "slug":
			errs.Slug = validation.Message
		case "description":
			errs.Description = validation.Message
		}
		return errs, true
	}
	switch {
	case errors.Is(err, adminpkg.ErrForumParentInvalid):
		return pages.AdminForumErrors{ParentForumID: "Choose an existing top-level forum in the same category as the parent."}, true
	case errors.Is(err, adminpkg.ErrForumCycle):
		return pages.AdminForumErrors{ParentForumID: "A forum cannot be nested under itself or one of its descendants."}, true
	case errors.Is(err, adminpkg.ErrForumDepth):
		return pages.AdminForumErrors{ParentForumID: "Subforums are limited to two levels. Choose a top-level forum as the parent."}, true
	case errors.Is(err, adminpkg.ErrValidation):
		return pages.AdminForumErrors{}, true
	default:
		return pages.AdminForumErrors{}, false
	}
}

func (h *handler) adminForums(w http.ResponseWriter, r *http.Request) {
	h.renderAdminForums(w, r, http.StatusOK, pages.AdminForumValues{}, pages.AdminForumErrors{})
}

func (h *handler) loadAdminForumOverview(r *http.Request) ([]store.Category, []store.Forum, error) {
	viewer := appauth.ViewerFromContext(r.Context())
	categories, err := h.adminBoard.ListCategories(r.Context(), viewer)
	if err != nil {
		return nil, nil, err
	}
	forums, err := h.adminBoard.ListForums(r.Context(), viewer)
	if err != nil {
		return nil, nil, err
	}
	return categories, forums, nil
}

func (h *handler) renderAdminForums(w http.ResponseWriter, r *http.Request, status int, values pages.AdminForumValues, errs pages.AdminForumErrors) {
	if !h.requireAdminBoardService(w, r) {
		return
	}
	categories, forums, err := h.loadAdminForumOverview(r)
	if err != nil {
		h.renderAdminBoardError(w, r, "admin_forums", err)
		return
	}
	h.renderAdminPage(w, r, status, "Forums", adminForumsDescription, "/admin/forums", func(page layouts.Page) templ.Component {
		return pages.AdminForums(pages.AdminForumsData{
			Page:         page,
			Groups:       buildAdminForumGroups(categories, forums),
			Categories:   adminCategoryOptions(categories),
			ParentForums: adminParentForumOptions(categories, forums, 0),
			CreateValues: values,
			CreateErrors: errs,
		})
	})
}

func (h *handler) adminForumEdit(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	board, err := h.adminBoard.GetForum(r.Context(), viewer, id)
	if err != nil {
		h.renderAdminBoardError(w, r, "admin_forum_edit", err)
		return
	}
	h.renderAdminForumEdit(w, r, http.StatusOK, board, adminForumValuesFrom(board), pages.AdminForumErrors{})
}

func (h *handler) renderAdminForumEdit(w http.ResponseWriter, r *http.Request, status int, board store.Forum, values pages.AdminForumValues, errs pages.AdminForumErrors) {
	if !h.requireAdminBoardService(w, r) {
		return
	}
	categories, forums, err := h.loadAdminForumOverview(r)
	if err != nil {
		h.renderAdminBoardError(w, r, "admin_forum_edit", err)
		return
	}
	canonical := fmt.Sprintf("/admin/forums/%d/edit", board.ID)
	h.renderAdminPage(w, r, status, "Edit forum", "Update forum details, placement, and archive state.", canonical, func(page layouts.Page) templ.Component {
		return pages.AdminForumEdit(pages.AdminForumEditData{
			Page:         page,
			ForumID:      board.ID,
			ForumTitle:   board.Title,
			Values:       values,
			Errors:       errs,
			Categories:   adminCategoryOptions(categories),
			ParentForums: adminParentForumOptions(categories, forums, board.ID),
			Action:       fmt.Sprintf("/admin/forums/%d", board.ID),
			CancelHref:   "/admin/forums",
		})
	})
}

func (h *handler) adminForumCreate(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	input, values, parseErrs, hasParseErrors := adminForumInputFromRequest(r)
	if hasParseErrors {
		h.renderAdminForums(w, r, http.StatusBadRequest, values, parseErrs)
		return
	}
	_, err := h.adminBoard.CreateForum(r.Context(), viewer, input)
	if err != nil {
		if errs, ok := adminForumFormErrors(err); ok {
			h.renderAdminForums(w, r, http.StatusBadRequest, values, errs)
			return
		}
		h.renderAdminBoardError(w, r, "admin_forum_create", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/forums", "success", "Forum created.")
}

func (h *handler) adminForumUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	input, values, parseErrs, hasParseErrors := adminForumInputFromRequest(r)
	if hasParseErrors {
		h.renderAdminForumEditByID(w, r, id, values, parseErrs)
		return
	}
	if _, err := h.adminBoard.UpdateForum(r.Context(), viewer, id, input); err != nil {
		if errs, ok := adminForumFormErrors(err); ok {
			h.renderAdminForumEditByID(w, r, id, values, errs)
			return
		}
		h.renderAdminBoardError(w, r, "admin_forum_update", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/forums", "success", "Forum updated.")
}

func (h *handler) renderAdminForumEditByID(w http.ResponseWriter, r *http.Request, id int64, values pages.AdminForumValues, errs pages.AdminForumErrors) {
	viewer := appauth.ViewerFromContext(r.Context())
	board, err := h.adminBoard.GetForum(r.Context(), viewer, id)
	if err != nil {
		h.renderAdminBoardError(w, r, "admin_forum_update", err)
		return
	}
	h.renderAdminForumEdit(w, r, http.StatusBadRequest, board, values, errs)
}

func (h *handler) adminForumDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	if err := h.adminBoard.DeleteForum(r.Context(), viewer, id); err != nil {
		h.renderAdminBoardError(w, r, "admin_forum_delete", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/forums", "success", "Forum deleted.")
}

func (h *handler) adminForumMove(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminBoardService(w, r) {
		return
	}
	_ = r.ParseForm()
	viewer := appauth.ViewerFromContext(r.Context())
	if err := h.adminBoard.MoveForum(r.Context(), viewer, id, r.PostFormValue("direction")); err != nil {
		h.renderAdminBoardError(w, r, "admin_forum_move", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/forums", "success", "Forum order updated.")
}
