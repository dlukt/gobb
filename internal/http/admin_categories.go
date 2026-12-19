package http

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/a-h/templ"
	adminpkg "github.com/dlukt/gobb/internal/admin"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

const adminCategoriesDescription = "Create, edit, reorder, and manage visibility of board categories."

func (h *handler) registerAdminCategoryRoutes() {
	h.mux.HandleFunc("GET /admin/categories", h.requireAdmin(h.adminCategories))
	h.mux.HandleFunc("POST /admin/categories", h.requireAdmin(h.adminCategoryCreate))
	h.mux.HandleFunc("GET /admin/categories/{id}/edit", h.requireAdmin(h.adminCategoryEdit))
	h.mux.HandleFunc("POST /admin/categories/{id}", h.requireAdmin(h.adminCategoryUpdate))
	h.mux.HandleFunc("POST /admin/categories/{id}/delete", h.requireAdmin(h.adminCategoryDelete))
	h.mux.HandleFunc("POST /admin/categories/{id}/move", h.requireAdmin(h.adminCategoryMove))
}

func adminCategoryInputFromRequest(r *http.Request) (adminpkg.CategoryInput, pages.AdminCategoryValues) {
	_ = r.ParseForm()
	values := pages.AdminCategoryValues{
		Title:       r.PostFormValue("title"),
		Slug:        r.PostFormValue("slug"),
		Description: r.PostFormValue("description"),
		IsVisible:   formCheckbox(r, "is_visible"),
	}
	return adminpkg.CategoryInput{
		Title:       values.Title,
		Slug:        values.Slug,
		Description: values.Description,
		IsVisible:   values.IsVisible,
	}, values
}

func adminCategoryFormErrors(err error) (pages.AdminCategoryErrors, bool) {
	var validation *adminpkg.ValidationError
	if !errors.As(err, &validation) {
		if errors.Is(err, adminpkg.ErrValidation) {
			return pages.AdminCategoryErrors{}, true
		}
		return pages.AdminCategoryErrors{}, false
	}
	var errs pages.AdminCategoryErrors
	switch validation.Field {
	case "title":
		errs.Title = validation.Message
	case "slug":
		errs.Slug = validation.Message
	case "description":
		errs.Description = validation.Message
	}
	return errs, true
}

func (h *handler) adminCategories(w http.ResponseWriter, r *http.Request) {
	h.renderAdminCategories(w, r, http.StatusOK, pages.AdminCategoryValues{IsVisible: true}, pages.AdminCategoryErrors{})
}

func (h *handler) renderAdminCategories(w http.ResponseWriter, r *http.Request, status int, values pages.AdminCategoryValues, errs pages.AdminCategoryErrors) {
	if !h.requireAdminBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	categories, err := h.adminBoard.ListCategories(r.Context(), viewer)
	if err != nil {
		h.renderAdminBoardError(w, r, "admin_categories", err)
		return
	}
	forums, err := h.adminBoard.ListForums(r.Context(), viewer)
	if err != nil {
		h.renderAdminBoardError(w, r, "admin_categories", err)
		return
	}
	forumCounts := make(map[int64]int64, len(categories))
	for _, board := range forums {
		forumCounts[board.CategoryID]++
	}
	rows := make([]pages.AdminCategoryRow, 0, len(categories))
	for i, category := range categories {
		rows = append(rows, pages.AdminCategoryRow{
			ID:             category.ID,
			Title:          category.Title,
			Slug:           category.Slug,
			Description:    category.Description,
			IsVisible:      category.IsVisible,
			ForumCount:     forumCounts[category.ID],
			EditHref:       fmt.Sprintf("/admin/categories/%d/edit", category.ID),
			MoveUpAction:   fmt.Sprintf("/admin/categories/%d/move", category.ID),
			MoveDownAction: fmt.Sprintf("/admin/categories/%d/move", category.ID),
			DeleteAction:   fmt.Sprintf("/admin/categories/%d/delete", category.ID),
			CanMoveUp:      i > 0,
			CanMoveDown:    i < len(categories)-1,
		})
	}
	h.renderAdminPage(w, r, status, "Categories", adminCategoriesDescription, "/admin/categories", func(page layouts.Page) templ.Component {
		return pages.AdminCategories(pages.AdminCategoriesData{
			Page:         page,
			Categories:   rows,
			CreateValues: values,
			CreateErrors: errs,
		})
	})
}

func (h *handler) adminCategoryEdit(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	category, err := h.adminBoard.GetCategory(r.Context(), viewer, id)
	if err != nil {
		h.renderAdminBoardError(w, r, "admin_category_edit", err)
		return
	}
	values := pages.AdminCategoryValues{
		Title:       category.Title,
		Slug:        category.Slug,
		Description: category.Description,
		IsVisible:   category.IsVisible,
	}
	h.renderAdminCategoryEdit(w, r, http.StatusOK, id, values, pages.AdminCategoryErrors{})
}

func (h *handler) renderAdminCategoryEdit(w http.ResponseWriter, r *http.Request, status int, id int64, values pages.AdminCategoryValues, errs pages.AdminCategoryErrors) {
	canonical := fmt.Sprintf("/admin/categories/%d/edit", id)
	h.renderAdminPage(w, r, status, "Edit category", "Update category details and visibility.", canonical, func(page layouts.Page) templ.Component {
		return pages.AdminCategoryEdit(pages.AdminCategoryEditData{
			Page:       page,
			CategoryID: id,
			Values:     values,
			Errors:     errs,
			Action:     fmt.Sprintf("/admin/categories/%d", id),
			CancelHref: "/admin/categories",
		})
	})
}

func (h *handler) adminCategoryCreate(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	input, values := adminCategoryInputFromRequest(r)
	_, err := h.adminBoard.CreateCategory(r.Context(), viewer, input)
	if err != nil {
		if errs, ok := adminCategoryFormErrors(err); ok {
			h.renderAdminCategories(w, r, http.StatusBadRequest, values, errs)
			return
		}
		h.renderAdminBoardError(w, r, "admin_category_create", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/categories", "success", "Category created.")
}

func (h *handler) adminCategoryUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	input, values := adminCategoryInputFromRequest(r)
	_, err := h.adminBoard.UpdateCategory(r.Context(), viewer, id, input)
	if err != nil {
		if errs, ok := adminCategoryFormErrors(err); ok {
			h.renderAdminCategoryEdit(w, r, http.StatusBadRequest, id, values, errs)
			return
		}
		h.renderAdminBoardError(w, r, "admin_category_update", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/categories", "success", "Category updated.")
}

func (h *handler) adminCategoryDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	if err := h.adminBoard.DeleteCategory(r.Context(), viewer, id); err != nil {
		h.renderAdminBoardError(w, r, "admin_category_delete", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/categories", "success", "Category deleted.")
}

func (h *handler) adminCategoryMove(w http.ResponseWriter, r *http.Request) {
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
	if err := h.adminBoard.MoveCategory(r.Context(), viewer, id, r.PostFormValue("direction")); err != nil {
		h.renderAdminBoardError(w, r, "admin_category_move", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/categories", "success", "Category order updated.")
}
