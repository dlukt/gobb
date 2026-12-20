package http

import (
	"errors"
	"net/http"

	"github.com/a-h/templ"
	adminpkg "github.com/dlukt/gobb/internal/admin"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

const adminSettingsDescription = "Edit site identity, registration, pagination, posting, limits, and Markdown options."

func (h *handler) registerAdminSettingsRoutes() {
	h.mux.HandleFunc("GET /admin/settings", h.requireAdmin(h.adminSettingsPage))
	h.mux.HandleFunc("POST /admin/settings", h.requireAdmin(h.adminSettingsSubmit))
}

func (h *handler) requireAdminSettingsService(w http.ResponseWriter, r *http.Request) bool {
	if h.adminSettings != nil {
		return true
	}
	h.logger.Error("admin settings service is not configured", "method", r.Method, "path", r.URL.Path)
	h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	return false
}

func (h *handler) renderAdminSettingsError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, adminpkg.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Administrator access required", "You do not have permission to access the administration area.")
	case errors.Is(err, adminpkg.ErrValidation):
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", "Check the submitted settings and try again.")
	default:
		h.logger.Error("admin settings action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}

func (h *handler) renderAdminSettings(w http.ResponseWriter, r *http.Request, status int, values map[string]string, checked map[string]bool, fieldErrors map[string]string) {
	h.renderAdminPage(w, r, status, "Site settings", adminSettingsDescription, "/admin/settings", func(page layouts.Page) templ.Component {
		return pages.AdminSettings(pages.AdminSettingsData{
			Page:    page,
			Values:  values,
			Checked: checked,
			Errors:  fieldErrors,
		})
	})
}

func (h *handler) adminSettingsPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminSettingsService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	input, fieldErrors, err := h.adminSettings.LoadSettings(r.Context(), viewer)
	if err != nil {
		h.renderAdminSettingsError(w, r, "admin_settings", err)
		return
	}
	h.renderAdminSettings(w, r, http.StatusOK, input.FormValues(), input.CheckedValues(), fieldErrors)
}

func adminSettingsInputFromRequest(r *http.Request) adminpkg.SettingsInput {
	return adminpkg.SettingsInput{
		SiteName:                    r.PostFormValue(adminpkg.SettingSiteName),
		Tagline:                     r.PostFormValue(adminpkg.SettingSiteTagline),
		RegistrationEnabled:         formCheckbox(r, adminpkg.SettingRegistrationEnabled),
		RequireEmailVerification:    formCheckbox(r, adminpkg.SettingRequireEmailVerification),
		TopicsPerPage:               r.PostFormValue(adminpkg.SettingTopicsPerPage),
		PostsPerPage:                r.PostFormValue(adminpkg.SettingPostsPerPage),
		MinPostsPerPage:             r.PostFormValue(adminpkg.SettingMinPostsPerPage),
		MaxPostsPerPage:             r.PostFormValue(adminpkg.SettingMaxPostsPerPage),
		FloodIntervalSeconds:        r.PostFormValue(adminpkg.SettingFloodIntervalSeconds),
		EditWindowMinutes:           r.PostFormValue(adminpkg.SettingEditWindowMinutes),
		RegisterPerHour:             r.PostFormValue(adminpkg.SettingRegisterPerHour),
		LoginPerMinute:              r.PostFormValue(adminpkg.SettingLoginPerMinute),
		PasswordResetPerHour:        r.PostFormValue(adminpkg.SettingPasswordResetPerHour),
		VerificationResendPerHour:   r.PostFormValue(adminpkg.SettingVerificationResendPerHour),
		EmailChangePerHour:          r.PostFormValue(adminpkg.SettingEmailChangePerHour),
		ChangePasswordPerMinute:     r.PostFormValue(adminpkg.SettingChangePasswordPerMinute),
		ReportPerHour:               r.PostFormValue(adminpkg.SettingReportPerHour),
		PMPerMinute:                 r.PostFormValue(adminpkg.SettingPMPerMinute),
		SearchPerMinute:             r.PostFormValue(adminpkg.SettingSearchPerMinute),
		MarkdownPreviewPerMinute:    r.PostFormValue(adminpkg.SettingMarkdownPreviewPerMinute),
		UploadsPerHour:              r.PostFormValue(adminpkg.SettingUploadsPerHour),
		MaxAttachmentBytes:          r.PostFormValue(adminpkg.SettingMaxAttachmentBytes),
		MaxAttachmentsPerPost:       r.PostFormValue(adminpkg.SettingMaxAttachmentsPerPost),
		AvatarMaxBytes:              r.PostFormValue(adminpkg.SettingAvatarMaxBytes),
		AvatarMaxDimension:          r.PostFormValue(adminpkg.SettingAvatarMaxDimension),
		SignatureMaxLength:          r.PostFormValue(adminpkg.SettingSignatureMaxLength),
		Language:                    r.PostFormValue(adminpkg.SettingLocaleLanguage),
		DefaultTimezone:             r.PostFormValue(adminpkg.SettingLocaleDefaultTimezone),
		DateFormat:                  r.PostFormValue(adminpkg.SettingLocaleDateFormat),
		MinQueryLength:              r.PostFormValue(adminpkg.SettingSearchMinQueryLength),
		MaxQueryLength:              r.PostFormValue(adminpkg.SettingSearchMaxQueryLength),
		ResultsPerPage:              r.PostFormValue(adminpkg.SettingSearchResultsPerPage),
		ExcerptLength:               r.PostFormValue(adminpkg.SettingSearchExcerptLength),
		MarkdownAllowImages:         formCheckbox(r, adminpkg.SettingMarkdownAllowImages),
		MarkdownEnableTables:        formCheckbox(r, adminpkg.SettingMarkdownEnableTables),
		MarkdownEnableTaskLists:     formCheckbox(r, adminpkg.SettingMarkdownEnableTaskLists),
		MarkdownEnableStrikethrough: formCheckbox(r, adminpkg.SettingMarkdownEnableStrikethrough),
		MarkdownLinkify:             formCheckbox(r, adminpkg.SettingMarkdownLinkify),
	}
}

func (h *handler) adminSettingsSubmit(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminSettingsService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	input := adminSettingsInputFromRequest(r)
	_, err := h.adminSettings.UpdateSettings(r.Context(), viewer, input)
	if err != nil {
		var validation *adminpkg.ValidationError
		if errors.As(err, &validation) {
			fieldErrors := make(map[string]string, len(validation.Fields))
			for key, message := range validation.Fields {
				fieldErrors[key] = message
			}
			if len(fieldErrors) == 0 && validation.Field != "" {
				fieldErrors[validation.Field] = validation.Message
			}
			h.renderAdminSettings(w, r, http.StatusBadRequest, input.FormValues(), input.CheckedValues(), fieldErrors)
			return
		}
		h.renderAdminSettingsError(w, r, "admin_settings_update", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/settings", "success", "Site settings updated.")
}
