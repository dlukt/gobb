package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
	"github.com/dlukt/gobb/internal/views/partials"
	"github.com/google/uuid"
)

const (
	profileBioMaxRunes      = 5000
	profileLocationMaxRunes = 200
	profileWebsiteMaxRunes  = 500
	defaultSignatureMax     = 500
)

func (h *handler) registerProfileRoutes() {
	h.mux.HandleFunc("POST /theme", h.themeSubmit)
	h.mux.HandleFunc("GET /u/{idUsername}", h.publicProfile)
	h.mux.HandleFunc("GET /settings/profile", h.settingsProfile)
	h.mux.HandleFunc("POST /settings/profile", h.settingsProfile)
	h.mux.HandleFunc("GET /settings/notifications", h.settingsNotifications)
	h.mux.HandleFunc("POST /settings/notifications", h.settingsNotifications)
}

func parseProfileSegment(segment string) (userID, username string, ok bool) {
	if len(segment) < 36 {
		return "", "", false
	}
	idPart := segment[:36]
	parsedID, err := uuid.Parse(idPart)
	if err != nil {
		return "", "", false
	}
	userID = parsedID.String()
	if len(segment) == 36 {
		return userID, "", true
	}
	if segment[36] != '-' || len(segment) == 37 {
		return "", "", false
	}
	return userID, segment[37:], true
}

func normalizeWebsite(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || utf8.RuneCountInString(raw) > profileWebsiteMaxRunes {
		return "", false
	}
	if strings.ContainsAny(raw, " \t\r\n\x00\\") {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return "", false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return "", false
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	return parsed.String(), true
}

func validProfileText(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if r == 0 || r == 0x7f || (r < 0x20 && r != '\n' && r != '\r' && r != '\t') {
			return false
		}
	}
	return true
}

func normalizeTimezone(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 64 || raw == "Local" || strings.ContainsAny(raw, " \t\r\n\x00\\") {
		return "", false
	}
	if _, err := time.LoadLocation(raw); err != nil {
		return "", false
	}
	return raw, true
}

func (h *handler) publicProfile(w http.ResponseWriter, r *http.Request) {
	userID, _, ok := parseProfileSegment(r.PathValue("idUsername"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	viewer := auth.ViewerFromContext(r.Context())
	result, err := h.forums.GetPublicProfile(r.Context(), viewer, userID)
	if err != nil {
		h.renderLookupError(w, r, err)
		return
	}
	canonical := userHref(forum.UserSummary{ID: userID, Username: result.Profile.Username})
	if r.URL.Path != canonical {
		redirectCanonical(w, r, canonical)
		return
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	ranks, err := h.store.ListRanks(r.Context())
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	markdownConfig, err := markdown.ConfigFromStore(r.Context(), h.store)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	avatarHref := ""
	if result.Profile.AvatarKey != nil {
		avatarHref = "/avatars/" + url.PathEscape(userID)
	}
	data := pages.PublicProfileData{
		MarkdownConfig: markdownConfig,
		UserID:         userID,
		AvatarHref:     avatarHref,
		Username:       result.Profile.Username,
		RankTitle:      forum.RankTitle(ranks, result.Profile.PostCount),
		JoinedAt:       formatter.TimeValue(result.Profile.JoinedAt),
		Bio:            result.Profile.Bio,
		Location:       result.Profile.Location,
		SignatureMD:    result.Profile.SignatureMD,
		SignatureHTML:  result.Profile.SignatureHTML,
		PostCount:      result.Profile.PostCount,
		TopicCount:     result.Profile.TopicCount,
		IsSelf:         viewer.IsAuthenticated() && string(viewer.User.ID) == userID,
		RecentTopics:   make([]pages.ProfileTopicItem, 0, len(result.RecentTopics)),
		RecentPosts:    make([]pages.ProfilePostItem, 0, len(result.RecentPosts)),
	}
	if website, ok := normalizeWebsite(result.Profile.Website); ok {
		data.WebsiteHref = website
	}
	for _, item := range result.RecentTopics {
		data.RecentTopics = append(data.RecentTopics, pages.ProfileTopicItem{
			Title:      item.Topic.Title,
			Href:       topicHref(item.Topic),
			ForumTitle: item.ForumTitle,
			ForumHref:  fmt.Sprintf("/f/%d-%s", item.Topic.ForumID, url.PathEscape(item.ForumSlug)),
			CreatedAt:  formatter.TimeValue(item.Topic.CreatedAt),
		})
	}
	for _, item := range result.RecentPosts {
		data.RecentPosts = append(data.RecentPosts, pages.ProfilePostItem{
			TopicTitle: item.TopicTitle,
			Permalink:  fmt.Sprintf("/p/%d", item.Post.ID),
			ForumTitle: item.ForumTitle,
			ForumHref:  fmt.Sprintf("/f/%d-%s", item.Post.ForumID, url.PathEscape(item.ForumSlug)),
			Excerpt:    item.Excerpt,
			CreatedAt:  formatter.TimeValue(item.Post.CreatedAt),
		})
	}
	breadcrumbs := []partials.Breadcrumb{
		{Label: "Forums", Href: "/"},
		{Label: result.Profile.Username},
	}
	h.renderPage(w, r, http.StatusOK, result.Profile.Username, "", canonical, func(page layouts.Page) templ.Component {
		data.Page = page
		data.Breadcrumbs = breadcrumbs
		return pages.PublicProfile(data)
	})
}

type profileSettingsValues struct {
	AvatarHref        string
	AvatarError       string
	Bio               string
	Location          string
	Website           string
	Signature         string
	Timezone          string
	Theme             string
	PostsPerPage      string
	BioError          string
	LocationError     string
	WebsiteError      string
	SignatureError    string
	TimezoneError     string
	ThemeError        string
	PostsPerPageError string
}

func profileSettingsValuesFrom(profile store.UserProfile, settings store.UserSettings) profileSettingsValues {
	values := profileSettingsValues{
		Bio:       profile.Bio,
		Location:  profile.Location,
		Website:   profile.Website,
		Signature: profile.SignatureMD,
		Timezone:  settings.Timezone,
		Theme:     settings.Theme,
	}
	if values.Timezone == "" {
		values.Timezone = "UTC"
	}
	if values.Theme == "" {
		values.Theme = "system"
	}
	if settings.PostsPerPage != nil {
		values.PostsPerPage = strconv.FormatInt(*settings.PostsPerPage, 10)
	}
	if profile.UserID != "" {
		values.AvatarHref = "/avatars/" + url.PathEscape(profile.UserID)
	}
	return values
}

func (h *handler) ensureProfileSettings(ctx context.Context, userID string) (store.UserProfile, store.UserSettings, error) {
	if h.store == nil {
		return store.UserProfile{}, store.UserSettings{}, errors.New("store is not configured")
	}
	var profile store.UserProfile
	var settings store.UserSettings
	err := h.store.WithTx(ctx, func(tx store.Store) error {
		if _, err := tx.EnsureUserProfile(ctx, userID); err != nil {
			return err
		}
		if _, err := tx.EnsureUserSettings(ctx, userID); err != nil {
			return err
		}
		var err error
		if profile, err = tx.GetUserProfile(ctx, userID); err != nil {
			return err
		}
		settings, err = tx.GetUserSettings(ctx, userID)
		return err
	})
	return profile, settings, err
}

func (h *handler) renderSettingsProfile(w http.ResponseWriter, r *http.Request, status int, values profileSettingsValues) {
	ctx := r.Context()
	signatureMax, err := h.positiveIntSetting(ctx, "profile.signature_max_length", defaultSignatureMax)
	if err != nil {
		h.renderAccountInternalError(w, r, "profile_settings", err)
		return
	}
	minPerPage, err := h.positiveIntSetting(ctx, "pagination.min_posts_per_page", defaultMinPostsPerPage)
	if err != nil {
		h.renderAccountInternalError(w, r, "profile_settings", err)
		return
	}
	maxPerPage, err := h.positiveIntSetting(ctx, "pagination.max_posts_per_page", defaultMaxPostsPerPage)
	if err != nil {
		h.renderAccountInternalError(w, r, "profile_settings", err)
		return
	}
	h.renderAccountPage(w, r, status, "Profile settings", "/settings/profile", func(page layouts.Page) templ.Component {
		userID := ""
		if viewer := auth.ViewerFromContext(r.Context()); viewer.IsAuthenticated() {
			userID = string(viewer.User.ID)
		}
		return pages.SettingsProfile(pages.SettingsProfileData{
			Page:               page,
			UserID:             userID,
			AvatarHref:         values.AvatarHref,
			AvatarError:        values.AvatarError,
			Bio:                values.Bio,
			Location:           values.Location,
			Website:            values.Website,
			Signature:          values.Signature,
			Timezone:           values.Timezone,
			Theme:              values.Theme,
			PostsPerPage:       values.PostsPerPage,
			SignatureMaxLength: signatureMax,
			MinPostsPerPage:    minPerPage,
			MaxPostsPerPage:    maxPerPage,
			BioError:           values.BioError,
			LocationError:      values.LocationError,
			WebsiteError:       values.WebsiteError,
			SignatureError:     values.SignatureError,
			TimezoneError:      values.TimezoneError,
			ThemeError:         values.ThemeError,
			PostsPerPageError:  values.PostsPerPageError,
		})
	})
}

func (h *handler) settingsProfile(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	profile, settings, err := h.ensureProfileSettings(ctx, string(viewer.User.ID))
	if err != nil {
		h.renderAccountInternalError(w, r, "profile_settings", err)
		return
	}
	if r.Method == http.MethodGet {
		h.renderSettingsProfile(w, r, http.StatusOK, profileSettingsValuesFrom(profile, settings))
		return
	}
	defer cleanupMultipartForm(r)
	if !h.parseUploadForm(w, r) {
		return
	}
	values := profileSettingsValuesFrom(profile, settings)
	avatarHeader := avatarFile(r)
	if avatarHeader != nil && !h.requireWriteAccess(w, r) {
		return
	}

	present := func(key string) (string, bool) {
		vals, ok := r.PostForm[key]
		if !ok || len(vals) == 0 {
			if ok {
				return "", true
			}
			return "", false
		}
		return vals[0], true
	}
	hasBio := false
	if raw, ok := present("bio"); ok {
		hasBio = true
		values.Bio = raw
	}
	hasLocation := false
	if raw, ok := present("location"); ok {
		hasLocation = true
		values.Location = raw
	}
	hasWebsite := false
	if raw, ok := present("website"); ok {
		hasWebsite = true
		values.Website = raw
	}
	hasSignature := false
	signatureRaw := ""
	if raw, ok := present("signature"); ok {
		hasSignature = true
		signatureRaw = raw
		values.Signature = raw
	} else if raw, ok := present("signature_md"); ok {
		hasSignature = true
		signatureRaw = raw
		values.Signature = raw
	}
	hasTimezone := false
	if raw, ok := present("timezone"); ok {
		hasTimezone = true
		values.Timezone = raw
	}
	hasTheme := false
	if raw, ok := present("theme"); ok {
		hasTheme = true
		values.Theme = raw
	}
	hasPostsPerPage := false
	if raw, ok := present("posts_per_page"); ok {
		hasPostsPerPage = true
		values.PostsPerPage = raw
	}

	bio := profile.Bio
	if hasBio {
		bio = strings.TrimSpace(values.Bio)
		if !validProfileText(bio) {
			values.BioError = "Bio contains characters that are not allowed."
		} else if utf8.RuneCountInString(bio) > profileBioMaxRunes {
			values.BioError = fmt.Sprintf("Bio must be at most %d characters.", profileBioMaxRunes)
		}
	}
	location := profile.Location
	if hasLocation {
		location = strings.TrimSpace(values.Location)
		if !validProfileText(location) {
			values.LocationError = "Location contains characters that are not allowed."
		} else if utf8.RuneCountInString(location) > profileLocationMaxRunes {
			values.LocationError = fmt.Sprintf("Location must be at most %d characters.", profileLocationMaxRunes)
		}
	}
	website := profile.Website
	if hasWebsite {
		website = ""
		if strings.TrimSpace(values.Website) != "" {
			normalized, valid := normalizeWebsite(values.Website)
			if !valid {
				values.WebsiteError = "Enter a valid http(s) website URL."
			} else {
				website = normalized
			}
		}
	}
	signature := profile.SignatureMD
	signatureHTML := profile.SignatureHTML
	if hasSignature {
		signature = strings.TrimSpace(signatureRaw)
		signatureMax, err := h.positiveIntSetting(ctx, "profile.signature_max_length", defaultSignatureMax)
		if err != nil {
			h.renderAccountInternalError(w, r, "profile_settings", err)
			return
		}
		if !validProfileText(signature) {
			values.SignatureError = "Signature contains characters that are not allowed."
		} else if utf8.RuneCountInString(signature) > int(signatureMax) {
			values.SignatureError = fmt.Sprintf("Signature must be at most %d characters.", signatureMax)
		} else if signature == "" {
			signatureHTML = ""
		} else {
			signatureHTML = markdown.Render(signature)
		}
	}
	timezone := settings.Timezone
	if hasTimezone {
		raw := strings.TrimSpace(values.Timezone)
		if raw == "" {
			defaultTimezone, err := h.stringSetting(ctx, "locale.default_timezone", "UTC")
			if err != nil {
				h.renderAccountInternalError(w, r, "profile_settings", err)
				return
			}
			if normalized, ok := normalizeTimezone(defaultTimezone); ok {
				raw = normalized
			} else {
				raw = "UTC"
			}
		}
		normalized, valid := normalizeTimezone(raw)
		if !valid {
			values.TimezoneError = "Choose a valid IANA timezone, for example UTC or Europe/Berlin."
		} else {
			timezone = normalized
		}
	}
	theme := settings.Theme
	if hasTheme {
		raw := strings.TrimSpace(values.Theme)
		if raw == "" {
			raw = "system"
		}
		switch raw {
		case "system", "light", "dark":
			theme = raw
		default:
			values.ThemeError = "Choose system, light, or dark."
		}
	}
	postsPerPage := settings.PostsPerPage
	if hasPostsPerPage {
		raw := strings.TrimSpace(values.PostsPerPage)
		postsPerPage = nil
		if raw != "" {
			value, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || value <= 0 {
				values.PostsPerPageError = "Enter a whole number of posts per page, or leave the field blank."
			} else {
				minPerPage, err := h.positiveIntSetting(ctx, "pagination.min_posts_per_page", defaultMinPostsPerPage)
				if err != nil {
					h.renderAccountInternalError(w, r, "profile_settings", err)
					return
				}
				maxPerPage, err := h.positiveIntSetting(ctx, "pagination.max_posts_per_page", defaultMaxPostsPerPage)
				if err != nil {
					h.renderAccountInternalError(w, r, "profile_settings", err)
					return
				}
				if value < minPerPage || (maxPerPage >= minPerPage && value > maxPerPage) {
					values.PostsPerPageError = fmt.Sprintf("Posts per page must be between %d and %d.", minPerPage, maxPerPage)
				} else {
					postsPerPage = &value
				}
			}
		}
	}
	if values.BioError != "" || values.LocationError != "" || values.WebsiteError != "" ||
		values.SignatureError != "" || values.TimezoneError != "" || values.ThemeError != "" ||
		values.PostsPerPageError != "" {
		h.renderSettingsProfile(w, r, http.StatusBadRequest, values)
		return
	}
	if avatarHeader != nil {
		if !h.checkUploadRateLimit(w, r, 1) {
			return
		}
		viewer := auth.ViewerFromContext(r.Context())
		file, openErr := avatarHeader.Open()
		if openErr != nil {
			h.logger.Error("open avatar upload failed", "error", openErr)
			values.AvatarError = "The uploaded image could not be read."
			h.renderSettingsProfile(w, r, http.StatusBadRequest, values)
			return
		}
		_, uploadErr := h.forums.UploadAvatar(r.Context(), viewer, file)
		_ = file.Close()
		if uploadErr != nil {
			switch {
			case errors.Is(uploadErr, forum.ErrValidation):
				values.AvatarError = errorMessage(uploadErr)
				h.renderSettingsProfile(w, r, http.StatusBadRequest, values)
			case errors.Is(uploadErr, forum.ErrForbidden):
				h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to upload an avatar.")
			case errors.Is(uploadErr, forum.ErrMediaUnavailable):
				h.logger.Error("media storage is not configured", "action", "upload_avatar")
				h.renderAccountInternalError(w, r, "profile_settings", uploadErr)
			default:
				h.logger.Error("upload avatar failed", "error", uploadErr)
				h.renderAccountInternalError(w, r, "profile_settings", uploadErr)
			}
			return
		}
	}

	now := time.Now().UTC()
	profileUpdate := profile
	profileUpdate.Bio = bio
	profileUpdate.Location = location
	profileUpdate.Website = website
	profileUpdate.SignatureMD = signature
	profileUpdate.SignatureHTML = signatureHTML
	profileUpdate.UpdatedAt = now
	settingsUpdate := settings
	settingsUpdate.Timezone = timezone
	settingsUpdate.Theme = theme
	settingsUpdate.PostsPerPage = postsPerPage
	settingsUpdate.UpdatedAt = now
	err = h.store.WithTx(ctx, func(tx store.Store) error {
		if _, err := tx.UpdateUserProfile(ctx, profileUpdate); err != nil {
			return err
		}
		if _, err := tx.UpdateUserSettings(ctx, settingsUpdate); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		h.renderAccountInternalError(w, r, "profile_settings", err)
		return
	}
	h.setThemeCookie(w, theme)
	h.redirectWithFlash(w, r, "/settings/profile", "success", "Your profile has been updated.")
}

func (h *handler) settingsNotifications(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	_, settings, err := h.ensureProfileSettings(ctx, string(viewer.User.ID))
	if err != nil {
		h.renderAccountInternalError(w, r, "notification_settings", err)
		return
	}
	if r.Method == http.MethodGet {
		h.renderAccountPage(w, r, http.StatusOK, "Notification preferences", "/settings/notifications", func(page layouts.Page) templ.Component {
			return pages.SettingsNotifications(pages.SettingsNotificationsData{
				Page:             page,
				AutoSubscribeOwn: settings.AutoSubscribeOwn,
				NotifyReply:      settings.NotifyReply,
				NotifyQuote:      settings.NotifyQuote,
				NotifyMention:    settings.NotifyMention,
				NotifyPM:         settings.NotifyPM,
			})
		})
		return
	}
	_ = r.ParseForm()
	settings.AutoSubscribeOwn = formCheckbox(r, "auto_subscribe_own")
	settings.NotifyReply = formCheckbox(r, "notify_reply")
	settings.NotifyQuote = formCheckbox(r, "notify_quote")
	settings.NotifyMention = formCheckbox(r, "notify_mention")
	settings.NotifyPM = formCheckbox(r, "notify_pm")
	settings.UpdatedAt = time.Now().UTC()
	if _, err := h.store.UpdateUserSettings(ctx, settings); err != nil {
		h.renderAccountInternalError(w, r, "notification_settings", err)
		return
	}
	h.redirectWithFlash(w, r, "/settings/notifications", "success", "Your notification preferences have been updated.")
}

func formCheckbox(r *http.Request, key string) bool {
	values, ok := r.PostForm[key]
	if !ok || len(values) == 0 {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(values[0])) {
	case "", "0", "false", "off", "no":
		return false
	default:
		return true
	}
}

func (h *handler) stringSetting(ctx context.Context, key, fallback string) (string, error) {
	if h.store == nil {
		return fallback, nil
	}
	raw, err := h.store.GetSetting(ctx, key)
	switch {
	case err == nil:
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			return trimmed, nil
		}
		return fallback, nil
	case errors.Is(err, store.ErrNotFound):
		return fallback, nil
	default:
		return "", err
	}
}
