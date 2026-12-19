package http

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	adminpkg "github.com/dlukt/gobb/internal/admin"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

func (h *handler) registerAdminRankRoutes() {
	h.mux.HandleFunc("GET /admin/ranks", h.requireAdmin(h.adminRanksList))
	h.mux.HandleFunc("POST /admin/ranks", h.requireAdmin(h.adminRankCreate))
	h.mux.HandleFunc("GET /admin/ranks/{id}/edit", h.requireAdmin(h.adminRankEdit))
	h.mux.HandleFunc("POST /admin/ranks/{id}", h.requireAdmin(h.adminRankUpdate))
	h.mux.HandleFunc("POST /admin/ranks/{id}/delete", h.requireAdmin(h.adminRankDelete))
}

func (h *handler) requireAdminRankService(w http.ResponseWriter, r *http.Request) bool {
	if h.adminRanks != nil {
		return true
	}
	h.logger.Error("admin rank service is not configured", "method", r.Method, "path", r.URL.Path)
	h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	return false
}

func (h *handler) renderAdminRankError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, adminpkg.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Administrator access required", "You do not have permission to access the administration area.")
	case errors.Is(err, store.ErrNotFound):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	case errors.Is(err, adminpkg.ErrValidation):
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", err.Error())
	default:
		h.logger.Error("admin rank action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}

func adminRankValuesFromRank(rank store.Rank) pages.AdminRankValues {
	return pages.AdminRankValues{
		Title:    rank.Title,
		MinPosts: strconv.FormatInt(rank.MinPosts, 10),
	}
}

func adminRankValuesFromRequest(r *http.Request) (pages.AdminRankValues, adminpkg.RankInput, pages.AdminRankErrors) {
	values := pages.AdminRankValues{
		Title:    r.PostFormValue("title"),
		MinPosts: strings.TrimSpace(r.PostFormValue("min_posts")),
	}
	errs := pages.AdminRankErrors{}
	var minPosts int64
	if values.MinPosts == "" {
		errs.MinPosts = "Enter a minimum post count."
	} else if parsed, err := strconv.ParseInt(values.MinPosts, 10, 64); err != nil {
		errs.MinPosts = "Enter a whole number of posts."
	} else {
		minPosts = parsed
	}
	return values, adminpkg.RankInput{Title: values.Title, MinPosts: minPosts}, errs
}

func adminRankFormErrors(err error) (pages.AdminRankErrors, bool) {
	var validation *adminpkg.ValidationError
	if !errors.As(err, &validation) {
		if errors.Is(err, adminpkg.ErrValidation) {
			return pages.AdminRankErrors{}, true
		}
		return pages.AdminRankErrors{}, false
	}
	var errs pages.AdminRankErrors
	switch validation.Field {
	case "title":
		errs.Title = validation.Message
	case "min_posts":
		errs.MinPosts = validation.Message
	}
	return errs, true
}

func (h *handler) adminRanksList(w http.ResponseWriter, r *http.Request) {
	h.renderAdminRanks(w, r, http.StatusOK, pages.AdminRankValues{}, pages.AdminRankErrors{})
}

func (h *handler) renderAdminRanks(w http.ResponseWriter, r *http.Request, status int, values pages.AdminRankValues, errs pages.AdminRankErrors) {
	if !h.requireAdminRankService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	ranks, err := h.adminRanks.ListRanks(r.Context(), viewer)
	if err != nil {
		h.renderAdminRankError(w, r, "admin_ranks", err)
		return
	}
	rows := make([]pages.AdminRankRow, 0, len(ranks))
	for _, rank := range ranks {
		idText := strconv.FormatInt(rank.ID, 10)
		rows = append(rows, pages.AdminRankRow{
			ID:           rank.ID,
			Title:        rank.Title,
			MinPosts:     rank.MinPosts,
			EditHref:     "/admin/ranks/" + idText + "/edit",
			DeleteAction: "/admin/ranks/" + idText + "/delete",
		})
	}
	h.renderAdminPage(w, r, status, "Ranks", "Configure rank titles and post-count thresholds.", "/admin/ranks", func(page layouts.Page) templ.Component {
		return pages.AdminRanks(pages.AdminRanksData{
			Page:         page,
			Ranks:        rows,
			CreateValues: values,
			CreateErrors: errs,
		})
	})
}

func (h *handler) adminRankCreate(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminRankService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	values, input, parseErrs := adminRankValuesFromRequest(r)
	if parseErrs.MinPosts != "" {
		h.renderAdminRanks(w, r, http.StatusBadRequest, values, parseErrs)
		return
	}
	if _, err := h.adminRanks.CreateRank(r.Context(), viewer, input); err != nil {
		if errs, ok := adminRankFormErrors(err); ok {
			h.renderAdminRanks(w, r, http.StatusBadRequest, values, errs)
			return
		}
		h.renderAdminRankError(w, r, "admin_rank_create", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/ranks", "success", "Rank created.")
}

func (h *handler) adminRankEdit(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminRankService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	rank, err := h.adminRanks.GetRank(r.Context(), viewer, id)
	if err != nil {
		h.renderAdminRankError(w, r, "admin_rank_edit", err)
		return
	}
	h.renderAdminRankEdit(w, r, http.StatusOK, rank, adminRankValuesFromRank(rank), pages.AdminRankErrors{})
}

func (h *handler) renderAdminRankEdit(w http.ResponseWriter, r *http.Request, status int, rank store.Rank, values pages.AdminRankValues, errs pages.AdminRankErrors) {
	canonical := fmt.Sprintf("/admin/ranks/%d/edit", rank.ID)
	h.renderAdminPage(w, r, status, "Edit rank", "Update the rank title and minimum post threshold.", canonical, func(page layouts.Page) templ.Component {
		return pages.AdminRankEdit(pages.AdminRankEditData{
			Page:       page,
			RankID:     rank.ID,
			Values:     values,
			Errors:     errs,
			Action:     fmt.Sprintf("/admin/ranks/%d", rank.ID),
			CancelHref: "/admin/ranks",
		})
	})
}

func (h *handler) adminRankUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminRankService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	values, input, parseErrs := adminRankValuesFromRequest(r)
	if parseErrs.MinPosts != "" {
		rank, err := h.adminRanks.GetRank(r.Context(), viewer, id)
		if err != nil {
			h.renderAdminRankError(w, r, "admin_rank_update", err)
			return
		}
		h.renderAdminRankEdit(w, r, http.StatusBadRequest, rank, values, parseErrs)
		return
	}
	if _, err := h.adminRanks.UpdateRank(r.Context(), viewer, id, input); err != nil {
		if errs, ok := adminRankFormErrors(err); ok {
			rank, loadErr := h.adminRanks.GetRank(r.Context(), viewer, id)
			if loadErr != nil {
				h.renderAdminRankError(w, r, "admin_rank_update", loadErr)
				return
			}
			h.renderAdminRankEdit(w, r, http.StatusBadRequest, rank, values, errs)
			return
		}
		h.renderAdminRankError(w, r, "admin_rank_update", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/ranks", "success", "Rank updated.")
}

func (h *handler) adminRankDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminRankService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	if err := h.adminRanks.DeleteRank(r.Context(), viewer, id); err != nil {
		h.renderAdminRankError(w, r, "admin_rank_delete", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/ranks", "success", "Rank deleted.")
}
