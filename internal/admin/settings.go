package admin

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode/utf8"

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
)

// Site setting keys exposed by the admin settings form.
const (
	SettingSiteName                    = "site.name"
	SettingSiteTagline                 = "site.tagline"
	SettingRegistrationEnabled         = "registration.enabled"
	SettingRequireEmailVerification    = "verification.require_email"
	SettingTopicsPerPage               = "pagination.topics_per_page"
	SettingPostsPerPage                = "pagination.posts_per_page"
	SettingMinPostsPerPage             = "pagination.min_posts_per_page"
	SettingMaxPostsPerPage             = "pagination.max_posts_per_page"
	SettingFloodIntervalSeconds        = "posting.flood_interval_seconds"
	SettingEditWindowMinutes           = "posting.edit_window_minutes"
	SettingRegisterPerHour             = "rate_limit.register_per_hour"
	SettingLoginPerMinute              = "rate_limit.login_per_minute"
	SettingPasswordResetPerHour        = "rate_limit.password_reset_per_hour"
	SettingVerificationResendPerHour   = "rate_limit.verification_resend_per_hour"
	SettingEmailChangePerHour          = "rate_limit.email_change_per_hour"
	SettingChangePasswordPerMinute     = "rate_limit.change_password_per_minute"
	SettingReportPerHour               = "rate_limit.report_per_hour"
	SettingPMPerMinute                 = "rate_limit.pm_per_minute"
	SettingSearchPerMinute             = "rate_limit.search_per_minute"
	SettingMarkdownPreviewPerMinute    = "rate_limit.markdown_preview_per_minute"
	SettingUploadsPerHour              = "rate_limit.uploads_per_hour"
	SettingMaxAttachmentBytes          = "uploads.max_attachment_bytes"
	SettingMaxAttachmentsPerPost       = "uploads.max_attachments_per_post"
	SettingAvatarMaxBytes              = "uploads.avatar_max_bytes"
	SettingAvatarMaxDimension          = "uploads.avatar_max_dimension"
	SettingSignatureMaxLength          = "profile.signature_max_length"
	SettingLocaleLanguage              = "locale.language"
	SettingLocaleDefaultTimezone       = "locale.default_timezone"
	SettingLocaleDateFormat            = "locale.date_format"
	SettingSearchMinQueryLength        = "search.min_query_length"
	SettingSearchMaxQueryLength        = "search.max_query_length"
	SettingSearchResultsPerPage        = "search.results_per_page"
	SettingSearchExcerptLength         = "search.excerpt_length"
	SettingMarkdownAllowImages         = markdown.SettingAllowImages
	SettingMarkdownEnableTables        = markdown.SettingEnableTables
	SettingMarkdownEnableTaskLists     = markdown.SettingEnableTaskLists
	SettingMarkdownEnableStrikethrough = markdown.SettingEnableStrikethrough
	SettingMarkdownLinkify             = markdown.SettingLinkify
)

const (
	// ActionSettingsUpdate is the audit action recorded by settings updates.
	ActionSettingsUpdate = "admin.settings.update"

	maxSiteNameRunes    = 100
	maxSiteTaglineRunes = 300
	maxPageSize         = 1000
	maxRateLimit        = 1_000_000
	maxFloodSeconds     = 31_536_000
	maxEditWindowMins   = 1_000_000
	maxUploadBytes      = int64(1) << 40
	maxAttachments      = 100
	maxAvatarDimension  = 8192
	maxSignatureLength  = 10000
	maxSearchLength     = 10000
	maxDateFormatRunes  = 100
)

// SiteSettings is the validated, typed view of all administrator-editable site
// settings.
type SiteSettings struct {
	SiteName                    string
	Tagline                     string
	RegistrationEnabled         bool
	RequireEmailVerification    bool
	TopicsPerPage               int64
	PostsPerPage                int64
	MinPostsPerPage             int64
	MaxPostsPerPage             int64
	FloodIntervalSeconds        int64
	EditWindowMinutes           int64
	RegisterPerHour             int64
	LoginPerMinute              int64
	PasswordResetPerHour        int64
	VerificationResendPerHour   int64
	EmailChangePerHour          int64
	ChangePasswordPerMinute     int64
	ReportPerHour               int64
	PMPerMinute                 int64
	SearchPerMinute             int64
	MarkdownPreviewPerMinute    int64
	UploadsPerHour              int64
	MaxAttachmentBytes          int64
	MaxAttachmentsPerPost       int64
	AvatarMaxBytes              int64
	AvatarMaxDimension          int64
	SignatureMaxLength          int64
	Language                    string
	DefaultTimezone             string
	DateFormat                  string
	MinQueryLength              int64
	MaxQueryLength              int64
	ResultsPerPage              int64
	ExcerptLength               int64
	MarkdownAllowImages         bool
	MarkdownEnableTables        bool
	MarkdownEnableTaskLists     bool
	MarkdownEnableStrikethrough bool
	MarkdownLinkify             bool
}

// SettingsInput is the raw form model for site settings. Numeric values are
// decimal strings, matching their persistence format.
type SettingsInput struct {
	SiteName                    string
	Tagline                     string
	RegistrationEnabled         bool
	RequireEmailVerification    bool
	TopicsPerPage               string
	PostsPerPage                string
	MinPostsPerPage             string
	MaxPostsPerPage             string
	FloodIntervalSeconds        string
	EditWindowMinutes           string
	RegisterPerHour             string
	LoginPerMinute              string
	PasswordResetPerHour        string
	VerificationResendPerHour   string
	EmailChangePerHour          string
	ChangePasswordPerMinute     string
	ReportPerHour               string
	PMPerMinute                 string
	SearchPerMinute             string
	MarkdownPreviewPerMinute    string
	UploadsPerHour              string
	MaxAttachmentBytes          string
	MaxAttachmentsPerPost       string
	AvatarMaxBytes              string
	AvatarMaxDimension          string
	SignatureMaxLength          string
	Language                    string
	DefaultTimezone             string
	DateFormat                  string
	MinQueryLength              string
	MaxQueryLength              string
	ResultsPerPage              string
	ExcerptLength               string
	MarkdownAllowImages         bool
	MarkdownEnableTables        bool
	MarkdownEnableTaskLists     bool
	MarkdownEnableStrikethrough bool
	MarkdownLinkify             bool
}

// FormValues returns the non-boolean settings keyed by setting name for form
// rendering.
func (s SiteSettings) FormValues() map[string]string {
	return map[string]string{
		SettingSiteName:                  s.SiteName,
		SettingSiteTagline:               s.Tagline,
		SettingTopicsPerPage:             strconv.FormatInt(s.TopicsPerPage, 10),
		SettingPostsPerPage:              strconv.FormatInt(s.PostsPerPage, 10),
		SettingMinPostsPerPage:           strconv.FormatInt(s.MinPostsPerPage, 10),
		SettingMaxPostsPerPage:           strconv.FormatInt(s.MaxPostsPerPage, 10),
		SettingFloodIntervalSeconds:      strconv.FormatInt(s.FloodIntervalSeconds, 10),
		SettingEditWindowMinutes:         strconv.FormatInt(s.EditWindowMinutes, 10),
		SettingRegisterPerHour:           strconv.FormatInt(s.RegisterPerHour, 10),
		SettingLoginPerMinute:            strconv.FormatInt(s.LoginPerMinute, 10),
		SettingPasswordResetPerHour:      strconv.FormatInt(s.PasswordResetPerHour, 10),
		SettingVerificationResendPerHour: strconv.FormatInt(s.VerificationResendPerHour, 10),
		SettingEmailChangePerHour:        strconv.FormatInt(s.EmailChangePerHour, 10),
		SettingChangePasswordPerMinute:   strconv.FormatInt(s.ChangePasswordPerMinute, 10),
		SettingReportPerHour:             strconv.FormatInt(s.ReportPerHour, 10),
		SettingPMPerMinute:               strconv.FormatInt(s.PMPerMinute, 10),
		SettingSearchPerMinute:           strconv.FormatInt(s.SearchPerMinute, 10),
		SettingMarkdownPreviewPerMinute:  strconv.FormatInt(s.MarkdownPreviewPerMinute, 10),
		SettingUploadsPerHour:            strconv.FormatInt(s.UploadsPerHour, 10),
		SettingMaxAttachmentBytes:        strconv.FormatInt(s.MaxAttachmentBytes, 10),
		SettingMaxAttachmentsPerPost:     strconv.FormatInt(s.MaxAttachmentsPerPost, 10),
		SettingAvatarMaxBytes:            strconv.FormatInt(s.AvatarMaxBytes, 10),
		SettingAvatarMaxDimension:        strconv.FormatInt(s.AvatarMaxDimension, 10),
		SettingSignatureMaxLength:        strconv.FormatInt(s.SignatureMaxLength, 10),
		SettingLocaleLanguage:            s.Language,
		SettingLocaleDefaultTimezone:     s.DefaultTimezone,
		SettingLocaleDateFormat:          s.DateFormat,
		SettingSearchMinQueryLength:      strconv.FormatInt(s.MinQueryLength, 10),
		SettingSearchMaxQueryLength:      strconv.FormatInt(s.MaxQueryLength, 10),
		SettingSearchResultsPerPage:      strconv.FormatInt(s.ResultsPerPage, 10),
		SettingSearchExcerptLength:       strconv.FormatInt(s.ExcerptLength, 10),
	}
}

// CheckedValues returns the boolean settings keyed by setting name.
func (s SiteSettings) CheckedValues() map[string]bool {
	return map[string]bool{
		SettingRegistrationEnabled:         s.RegistrationEnabled,
		SettingRequireEmailVerification:    s.RequireEmailVerification,
		SettingMarkdownAllowImages:         s.MarkdownAllowImages,
		SettingMarkdownEnableTables:        s.MarkdownEnableTables,
		SettingMarkdownEnableTaskLists:     s.MarkdownEnableTaskLists,
		SettingMarkdownEnableStrikethrough: s.MarkdownEnableStrikethrough,
		SettingMarkdownLinkify:             s.MarkdownLinkify,
	}
}

// FormValues returns the submitted non-boolean values keyed by setting name.
func (in SettingsInput) FormValues() map[string]string {
	return map[string]string{
		SettingSiteName:                  in.SiteName,
		SettingSiteTagline:               in.Tagline,
		SettingTopicsPerPage:             in.TopicsPerPage,
		SettingPostsPerPage:              in.PostsPerPage,
		SettingMinPostsPerPage:           in.MinPostsPerPage,
		SettingMaxPostsPerPage:           in.MaxPostsPerPage,
		SettingFloodIntervalSeconds:      in.FloodIntervalSeconds,
		SettingEditWindowMinutes:         in.EditWindowMinutes,
		SettingRegisterPerHour:           in.RegisterPerHour,
		SettingLoginPerMinute:            in.LoginPerMinute,
		SettingPasswordResetPerHour:      in.PasswordResetPerHour,
		SettingVerificationResendPerHour: in.VerificationResendPerHour,
		SettingEmailChangePerHour:        in.EmailChangePerHour,
		SettingChangePasswordPerMinute:   in.ChangePasswordPerMinute,
		SettingReportPerHour:             in.ReportPerHour,
		SettingPMPerMinute:               in.PMPerMinute,
		SettingSearchPerMinute:           in.SearchPerMinute,
		SettingMarkdownPreviewPerMinute:  in.MarkdownPreviewPerMinute,
		SettingUploadsPerHour:            in.UploadsPerHour,
		SettingMaxAttachmentBytes:        in.MaxAttachmentBytes,
		SettingMaxAttachmentsPerPost:     in.MaxAttachmentsPerPost,
		SettingAvatarMaxBytes:            in.AvatarMaxBytes,
		SettingAvatarMaxDimension:        in.AvatarMaxDimension,
		SettingSignatureMaxLength:        in.SignatureMaxLength,
		SettingLocaleLanguage:            in.Language,
		SettingLocaleDefaultTimezone:     in.DefaultTimezone,
		SettingLocaleDateFormat:          in.DateFormat,
		SettingSearchMinQueryLength:      in.MinQueryLength,
		SettingSearchMaxQueryLength:      in.MaxQueryLength,
		SettingSearchResultsPerPage:      in.ResultsPerPage,
		SettingSearchExcerptLength:       in.ExcerptLength,
	}
}

// CheckedValues returns the submitted boolean settings keyed by setting name.
func (in SettingsInput) CheckedValues() map[string]bool {
	return map[string]bool{
		SettingRegistrationEnabled:         in.RegistrationEnabled,
		SettingRequireEmailVerification:    in.RequireEmailVerification,
		SettingMarkdownAllowImages:         in.MarkdownAllowImages,
		SettingMarkdownEnableTables:        in.MarkdownEnableTables,
		SettingMarkdownEnableTaskLists:     in.MarkdownEnableTaskLists,
		SettingMarkdownEnableStrikethrough: in.MarkdownEnableStrikethrough,
		SettingMarkdownLinkify:             in.MarkdownLinkify,
	}
}

func (s SiteSettings) settingValues() map[string]string {
	values := s.FormValues()
	for key, checked := range s.CheckedValues() {
		values[key] = strconv.FormatBool(checked)
	}
	return values
}

func defaultSettingsMap() map[string]string {
	defaults := make(map[string]string, len(seed.DefaultSettings))
	for _, setting := range seed.DefaultSettings {
		defaults[setting.Key] = setting.Value
	}
	return defaults
}

// SettingsService reads and updates site settings for the admin panel.
type SettingsService struct {
	Store store.Store
}

// NewSettingsService returns a settings administration service backed by st.
func NewSettingsService(st store.Store) *SettingsService {
	return &SettingsService{Store: st}
}

func (s *SettingsService) requireReady() error {
	if s == nil || s.Store == nil {
		return errors.New("admin settings service requires a store")
	}
	return nil
}

// GetSettings returns validated settings with documented defaults applied for
// missing keys.
func (s *SettingsService) GetSettings(ctx context.Context, viewer *appauth.Viewer) (SiteSettings, error) {
	input, fieldErrors, err := s.loadStoredInput(ctx, viewer)
	if err != nil {
		return SiteSettings{}, err
	}
	if len(fieldErrors) > 0 {
		firstField, firstMessage := firstSettingError(fieldErrors)
		return SiteSettings{}, &ValidationError{Field: firstField, Message: firstMessage, Fields: fieldErrors}
	}
	return validateSettingsInput(input)
}

// LoadSettings returns the persisted form values with documented defaults
// applied for missing keys plus field validation errors. Invalid persisted
// values are returned in the form so administrators can correct them instead of
// being locked out of the settings page.
func (s *SettingsService) LoadSettings(ctx context.Context, viewer *appauth.Viewer) (SettingsInput, map[string]string, error) {
	input, fieldErrors, err := s.loadStoredInput(ctx, viewer)
	if err != nil {
		return SettingsInput{}, nil, err
	}
	if _, validationErr := validateSettingsInput(input); validationErr != nil {
		var validation *ValidationError
		if !errors.As(validationErr, &validation) {
			return SettingsInput{}, nil, validationErr
		}
		for key, message := range validation.Fields {
			if fieldErrors[key] == "" {
				fieldErrors[key] = message
			}
		}
	}
	return input, fieldErrors, nil
}

func (s *SettingsService) loadStoredInput(ctx context.Context, viewer *appauth.Viewer) (SettingsInput, map[string]string, error) {
	if err := RequireAdmin(viewer); err != nil {
		return SettingsInput{}, nil, err
	}
	if err := s.requireReady(); err != nil {
		return SettingsInput{}, nil, err
	}
	if err := requireAdminState(ctx, s.Store, viewer); err != nil {
		return SettingsInput{}, nil, err
	}
	stored, err := s.Store.ListSettings(ctx)
	if err != nil {
		return SettingsInput{}, nil, err
	}
	input, fieldErrors := settingsInputFromStored(stored)
	return input, fieldErrors, nil
}

func settingsInputFromStored(stored map[string]string) (SettingsInput, map[string]string) {
	defaults := defaultSettingsMap()
	lookup := func(key string) string {
		if value, ok := stored[key]; ok {
			return value
		}
		if value, ok := defaults[key]; ok {
			return value
		}
		return ""
	}
	fieldErrors := make(map[string]string)
	parseBool := func(key string) bool {
		raw := strings.TrimSpace(lookup(key))
		value, err := strconv.ParseBool(raw)
		if err != nil {
			fieldErrors[key] = "Choose enabled or disabled."
			return false
		}
		return value
	}
	var input SettingsInput
	input.SiteName = lookup(SettingSiteName)
	input.Tagline = lookup(SettingSiteTagline)
	input.RegistrationEnabled = parseBool(SettingRegistrationEnabled)
	input.RequireEmailVerification = parseBool(SettingRequireEmailVerification)
	input.TopicsPerPage = lookup(SettingTopicsPerPage)
	input.PostsPerPage = lookup(SettingPostsPerPage)
	input.MinPostsPerPage = lookup(SettingMinPostsPerPage)
	input.MaxPostsPerPage = lookup(SettingMaxPostsPerPage)
	input.FloodIntervalSeconds = lookup(SettingFloodIntervalSeconds)
	input.EditWindowMinutes = lookup(SettingEditWindowMinutes)
	input.RegisterPerHour = lookup(SettingRegisterPerHour)
	input.LoginPerMinute = lookup(SettingLoginPerMinute)
	input.PasswordResetPerHour = lookup(SettingPasswordResetPerHour)
	input.VerificationResendPerHour = lookup(SettingVerificationResendPerHour)
	input.EmailChangePerHour = lookup(SettingEmailChangePerHour)
	input.ChangePasswordPerMinute = lookup(SettingChangePasswordPerMinute)
	input.ReportPerHour = lookup(SettingReportPerHour)
	input.PMPerMinute = lookup(SettingPMPerMinute)
	input.SearchPerMinute = lookup(SettingSearchPerMinute)
	input.MarkdownPreviewPerMinute = lookup(SettingMarkdownPreviewPerMinute)
	input.UploadsPerHour = lookup(SettingUploadsPerHour)
	input.MaxAttachmentBytes = lookup(SettingMaxAttachmentBytes)
	input.MaxAttachmentsPerPost = lookup(SettingMaxAttachmentsPerPost)
	input.AvatarMaxBytes = lookup(SettingAvatarMaxBytes)
	input.AvatarMaxDimension = lookup(SettingAvatarMaxDimension)
	input.SignatureMaxLength = lookup(SettingSignatureMaxLength)
	input.Language = lookup(SettingLocaleLanguage)
	input.DefaultTimezone = lookup(SettingLocaleDefaultTimezone)
	input.DateFormat = lookup(SettingLocaleDateFormat)
	input.MinQueryLength = lookup(SettingSearchMinQueryLength)
	input.MaxQueryLength = lookup(SettingSearchMaxQueryLength)
	input.ResultsPerPage = lookup(SettingSearchResultsPerPage)
	input.ExcerptLength = lookup(SettingSearchExcerptLength)
	input.MarkdownAllowImages = parseBool(SettingMarkdownAllowImages)
	input.MarkdownEnableTables = parseBool(SettingMarkdownEnableTables)
	input.MarkdownEnableTaskLists = parseBool(SettingMarkdownEnableTaskLists)
	input.MarkdownEnableStrikethrough = parseBool(SettingMarkdownEnableStrikethrough)
	input.MarkdownLinkify = parseBool(SettingMarkdownLinkify)
	return input, fieldErrors
}

func validSettingText(value string) bool {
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

func parseSettingInt(errs map[string]string, key, raw, label string, min, max int64) int64 {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		errs[key] = fmt.Sprintf("Enter a value for %s.", label)
		return 0
	}
	value, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil {
		errs[key] = fmt.Sprintf("%s must be a whole number.", label)
		return 0
	}
	if value < min || value > max {
		errs[key] = fmt.Sprintf("%s must be between %d and %d.", label, min, max)
		return 0
	}
	return value
}

func validateSettingsInput(in SettingsInput) (SiteSettings, error) {
	errs := make(map[string]string)
	var settings SiteSettings

	name := strings.TrimSpace(in.SiteName)
	switch {
	case name == "":
		errs[SettingSiteName] = "Enter a site name."
	case !validSettingText(name) || strings.ContainsAny(name, "\r\n\t"):
		errs[SettingSiteName] = "Site name must be a single line of valid text."
	case utf8.RuneCountInString(name) > maxSiteNameRunes:
		errs[SettingSiteName] = fmt.Sprintf("Site name must be at most %d characters.", maxSiteNameRunes)
	}
	settings.SiteName = name

	tagline := strings.TrimSpace(in.Tagline)
	switch {
	case !validSettingText(tagline) || strings.ContainsAny(tagline, "\r\n\t"):
		errs[SettingSiteTagline] = "Site tagline must be a single line of valid text."
	case utf8.RuneCountInString(tagline) > maxSiteTaglineRunes:
		errs[SettingSiteTagline] = fmt.Sprintf("Site tagline must be at most %d characters.", maxSiteTaglineRunes)
	}
	settings.Tagline = tagline

	settings.RegistrationEnabled = in.RegistrationEnabled
	settings.RequireEmailVerification = in.RequireEmailVerification

	settings.TopicsPerPage = parseSettingInt(errs, SettingTopicsPerPage, in.TopicsPerPage, "Topics per page", 1, maxPageSize)
	settings.PostsPerPage = parseSettingInt(errs, SettingPostsPerPage, in.PostsPerPage, "Posts per page", 1, maxPageSize)
	settings.MinPostsPerPage = parseSettingInt(errs, SettingMinPostsPerPage, in.MinPostsPerPage, "Minimum posts per page", 1, maxPageSize)
	settings.MaxPostsPerPage = parseSettingInt(errs, SettingMaxPostsPerPage, in.MaxPostsPerPage, "Maximum posts per page", 1, maxPageSize)
	if _, bad := errs[SettingMinPostsPerPage]; !bad {
		if _, badMax := errs[SettingMaxPostsPerPage]; !badMax && settings.MinPostsPerPage > settings.MaxPostsPerPage {
			errs[SettingMaxPostsPerPage] = "Maximum posts per page must be greater than or equal to the minimum."
		}
	}
	if _, bad := errs[SettingPostsPerPage]; !bad {
		if _, badMin := errs[SettingMinPostsPerPage]; !badMin {
			if _, badMax := errs[SettingMaxPostsPerPage]; !badMax {
				if settings.PostsPerPage < settings.MinPostsPerPage || settings.PostsPerPage > settings.MaxPostsPerPage {
					errs[SettingPostsPerPage] = fmt.Sprintf("Default posts per page must be between %d and %d.", settings.MinPostsPerPage, settings.MaxPostsPerPage)
				}
			}
		}
	}

	settings.FloodIntervalSeconds = parseSettingInt(errs, SettingFloodIntervalSeconds, in.FloodIntervalSeconds, "Flood-control interval", 0, maxFloodSeconds)
	settings.EditWindowMinutes = parseSettingInt(errs, SettingEditWindowMinutes, in.EditWindowMinutes, "Edit window", 0, maxEditWindowMins)

	settings.RegisterPerHour = parseSettingInt(errs, SettingRegisterPerHour, in.RegisterPerHour, "Registration limit", 1, maxRateLimit)
	settings.LoginPerMinute = parseSettingInt(errs, SettingLoginPerMinute, in.LoginPerMinute, "Login limit", 1, maxRateLimit)
	settings.PasswordResetPerHour = parseSettingInt(errs, SettingPasswordResetPerHour, in.PasswordResetPerHour, "Password reset limit", 1, maxRateLimit)
	settings.VerificationResendPerHour = parseSettingInt(errs, SettingVerificationResendPerHour, in.VerificationResendPerHour, "Verification resend limit", 1, maxRateLimit)
	settings.EmailChangePerHour = parseSettingInt(errs, SettingEmailChangePerHour, in.EmailChangePerHour, "Email change limit", 1, maxRateLimit)
	settings.ChangePasswordPerMinute = parseSettingInt(errs, SettingChangePasswordPerMinute, in.ChangePasswordPerMinute, "Change password limit", 1, maxRateLimit)
	settings.ReportPerHour = parseSettingInt(errs, SettingReportPerHour, in.ReportPerHour, "Report limit", 1, maxRateLimit)
	settings.PMPerMinute = parseSettingInt(errs, SettingPMPerMinute, in.PMPerMinute, "Private message limit", 1, maxRateLimit)
	settings.SearchPerMinute = parseSettingInt(errs, SettingSearchPerMinute, in.SearchPerMinute, "Search limit", 1, maxRateLimit)
	settings.MarkdownPreviewPerMinute = parseSettingInt(errs, SettingMarkdownPreviewPerMinute, in.MarkdownPreviewPerMinute, "Markdown preview limit", 1, maxRateLimit)
	settings.UploadsPerHour = parseSettingInt(errs, SettingUploadsPerHour, in.UploadsPerHour, "Upload limit", 1, maxRateLimit)

	settings.MaxAttachmentBytes = parseSettingInt(errs, SettingMaxAttachmentBytes, in.MaxAttachmentBytes, "Maximum attachment size", 1, maxUploadBytes)
	settings.MaxAttachmentsPerPost = parseSettingInt(errs, SettingMaxAttachmentsPerPost, in.MaxAttachmentsPerPost, "Maximum attachments per post", 1, maxAttachments)
	settings.AvatarMaxBytes = parseSettingInt(errs, SettingAvatarMaxBytes, in.AvatarMaxBytes, "Maximum avatar size", 1, maxUploadBytes)
	settings.AvatarMaxDimension = parseSettingInt(errs, SettingAvatarMaxDimension, in.AvatarMaxDimension, "Avatar dimension", 1, maxAvatarDimension)
	settings.SignatureMaxLength = parseSettingInt(errs, SettingSignatureMaxLength, in.SignatureMaxLength, "Signature maximum length", 1, maxSignatureLength)

	language := strings.ToLower(strings.TrimSpace(in.Language))
	if language == "" || len(language) > 16 || !validLanguageTag(language) {
		errs[SettingLocaleLanguage] = "Enter a valid language code, for example en."
	}
	settings.Language = language

	timezone := strings.TrimSpace(in.DefaultTimezone)
	if !validTimezoneSetting(timezone) {
		errs[SettingLocaleDefaultTimezone] = "Enter a valid IANA timezone, for example UTC."
	}
	settings.DefaultTimezone = timezone

	dateFormat := strings.TrimSpace(in.DateFormat)
	switch {
	case dateFormat == "":
		errs[SettingLocaleDateFormat] = "Enter a date format."
	case !validSettingText(dateFormat) || strings.ContainsAny(dateFormat, "\r\n\t"):
		errs[SettingLocaleDateFormat] = "Date format must be a single line of valid text."
	case utf8.RuneCountInString(dateFormat) > maxDateFormatRunes:
		errs[SettingLocaleDateFormat] = fmt.Sprintf("Date format must be at most %d characters.", maxDateFormatRunes)
	}
	settings.DateFormat = dateFormat

	settings.MinQueryLength = parseSettingInt(errs, SettingSearchMinQueryLength, in.MinQueryLength, "Minimum query length", 1, maxSearchLength)
	settings.MaxQueryLength = parseSettingInt(errs, SettingSearchMaxQueryLength, in.MaxQueryLength, "Maximum query length", 1, maxSearchLength)
	if _, badMin := errs[SettingSearchMinQueryLength]; !badMin {
		if _, badMax := errs[SettingSearchMaxQueryLength]; !badMax && settings.MinQueryLength > settings.MaxQueryLength {
			errs[SettingSearchMaxQueryLength] = "Maximum query length must be greater than or equal to the minimum."
		}
	}
	settings.ResultsPerPage = parseSettingInt(errs, SettingSearchResultsPerPage, in.ResultsPerPage, "Search results per page", 1, maxPageSize)
	settings.ExcerptLength = parseSettingInt(errs, SettingSearchExcerptLength, in.ExcerptLength, "Search excerpt length", 1, maxSearchLength)

	settings.MarkdownAllowImages = in.MarkdownAllowImages
	settings.MarkdownEnableTables = in.MarkdownEnableTables
	settings.MarkdownEnableTaskLists = in.MarkdownEnableTaskLists
	settings.MarkdownEnableStrikethrough = in.MarkdownEnableStrikethrough
	settings.MarkdownLinkify = in.MarkdownLinkify

	if len(errs) > 0 {
		firstField, firstMessage := firstSettingError(errs)
		return SiteSettings{}, &ValidationError{
			Field:   firstField,
			Message: firstMessage,
			Fields:  errs,
		}
	}
	return settings, nil
}

func validLanguageTag(value string) bool {
	if value == "" || strings.HasPrefix(value, "-") || strings.HasSuffix(value, "-") || strings.Contains(value, "--") {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

func validTimezoneSetting(value string) bool {
	if value == "" || len(value) > 64 || value == "Local" || strings.ContainsAny(value, " \t\r\n\x00\\") {
		return false
	}
	_, err := time.LoadLocation(value)
	return err == nil
}

func firstSettingError(errs map[string]string) (string, string) {
	keys := make([]string, 0, len(errs))
	for key := range errs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	first := keys[0]
	return first, errs[first]
}

// UpdateSettings validates and persists site settings, auditing the changed
// values atomically. Validation failures leave stored values untouched.
func (s *SettingsService) UpdateSettings(ctx context.Context, viewer *appauth.Viewer, in SettingsInput) (SiteSettings, error) {
	if err := RequireAdmin(viewer); err != nil {
		return SiteSettings{}, err
	}
	if err := s.requireReady(); err != nil {
		return SiteSettings{}, err
	}
	settings, err := validateSettingsInput(in)
	if err != nil {
		return SiteSettings{}, err
	}
	desired := settings.settingValues()
	keys := make([]string, 0, len(desired))
	for key := range desired {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	defaults := defaultSettingsMap()
	err = s.Store.WithTx(ctx, func(tx store.Store) error {
		if err := requireAdminState(ctx, tx, viewer); err != nil {
			return err
		}
		if err := tx.LockSettingsGate(ctx); err != nil {
			return err
		}
		current, err := tx.ListSettings(ctx)
		if err != nil {
			return err
		}
		changed := make([]string, 0, len(desired))
		previousChanged := make(map[string]string)
		updatedChanged := make(map[string]string)
		for _, key := range keys {
			value := desired[key]
			previous, existed := current[key]
			if !existed {
				previous = defaults[key]
			}
			if !existed || previous != value {
				if err := tx.SetSetting(ctx, key, value); err != nil {
					return err
				}
				changed = append(changed, key)
				previousChanged[key] = previous
				updatedChanged[key] = value
			}
		}
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionSettingsUpdate,
			TargetType: "settings",
			TargetID:   "site",
			Metadata: map[string]any{
				"changed":  changed,
				"previous": previousChanged,
				"updated":  updatedChanged,
			},
		})
		return err
	})
	if err != nil {
		return SiteSettings{}, err
	}
	return settings, nil
}
