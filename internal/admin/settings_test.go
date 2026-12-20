package admin_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

const defaultDateFormatForSettingsTest = "2006-01-02 15:04"

func settingsTestInputFromSettings(s admin.SiteSettings) admin.SettingsInput {
	return admin.SettingsInput{
		SiteName:                    s.SiteName,
		Tagline:                     s.Tagline,
		RegistrationEnabled:         s.RegistrationEnabled,
		RequireEmailVerification:    s.RequireEmailVerification,
		TopicsPerPage:               strconv.FormatInt(s.TopicsPerPage, 10),
		PostsPerPage:                strconv.FormatInt(s.PostsPerPage, 10),
		MinPostsPerPage:             strconv.FormatInt(s.MinPostsPerPage, 10),
		MaxPostsPerPage:             strconv.FormatInt(s.MaxPostsPerPage, 10),
		FloodIntervalSeconds:        strconv.FormatInt(s.FloodIntervalSeconds, 10),
		EditWindowMinutes:           strconv.FormatInt(s.EditWindowMinutes, 10),
		RegisterPerHour:             strconv.FormatInt(s.RegisterPerHour, 10),
		LoginPerMinute:              strconv.FormatInt(s.LoginPerMinute, 10),
		PasswordResetPerHour:        strconv.FormatInt(s.PasswordResetPerHour, 10),
		VerificationResendPerHour:   strconv.FormatInt(s.VerificationResendPerHour, 10),
		EmailChangePerHour:          strconv.FormatInt(s.EmailChangePerHour, 10),
		ChangePasswordPerMinute:     strconv.FormatInt(s.ChangePasswordPerMinute, 10),
		ReportPerHour:               strconv.FormatInt(s.ReportPerHour, 10),
		PMPerMinute:                 strconv.FormatInt(s.PMPerMinute, 10),
		SearchPerMinute:             strconv.FormatInt(s.SearchPerMinute, 10),
		MarkdownPreviewPerMinute:    strconv.FormatInt(s.MarkdownPreviewPerMinute, 10),
		UploadsPerHour:              strconv.FormatInt(s.UploadsPerHour, 10),
		MaxAttachmentBytes:          strconv.FormatInt(s.MaxAttachmentBytes, 10),
		MaxAttachmentsPerPost:       strconv.FormatInt(s.MaxAttachmentsPerPost, 10),
		AvatarMaxBytes:              strconv.FormatInt(s.AvatarMaxBytes, 10),
		AvatarMaxDimension:          strconv.FormatInt(s.AvatarMaxDimension, 10),
		SignatureMaxLength:          strconv.FormatInt(s.SignatureMaxLength, 10),
		Language:                    s.Language,
		DefaultTimezone:             s.DefaultTimezone,
		DateFormat:                  s.DateFormat,
		MinQueryLength:              strconv.FormatInt(s.MinQueryLength, 10),
		MaxQueryLength:              strconv.FormatInt(s.MaxQueryLength, 10),
		ResultsPerPage:              strconv.FormatInt(s.ResultsPerPage, 10),
		ExcerptLength:               strconv.FormatInt(s.ExcerptLength, 10),
		MarkdownAllowImages:         s.MarkdownAllowImages,
		MarkdownEnableTables:        s.MarkdownEnableTables,
		MarkdownEnableTaskLists:     s.MarkdownEnableTaskLists,
		MarkdownEnableStrikethrough: s.MarkdownEnableStrikethrough,
		MarkdownLinkify:             s.MarkdownLinkify,
	}
}

func openSettingsTestStore(t *testing.T, h *testdb.Harness) store.Store {
	t.Helper()
	var st store.Store
	switch h.Config.DatabaseDriver {
	case "sqlite":
		st = sqlitestore.New(h.DB.SQLite)
	case "postgres":
		st = postgresstore.New(h.DB.Postgres)
	default:
		t.Fatalf("unexpected driver %q", h.Config.DatabaseDriver)
	}
	return st
}

func settingsSnapshot(t *testing.T, st store.Store) map[string]string {
	t.Helper()
	values, err := st.ListSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return values
}

func TestSettingsServiceSQLite(t *testing.T) {
	testSettingsService(t, testdb.NewSQLite(t))
}

func TestSettingsServicePostgres(t *testing.T) {
	testSettingsService(t, testdb.NewPostgres(t))
}

func testSettingsService(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	st := openSettingsTestStore(t, h)
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatalf("seed.Apply: %v", err)
	}
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleAdmin); err != nil {
		t.Fatalf("promote admin: %v", err)
	}
	adminViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleAdmin}}
	memberViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleUser}}
	svc := admin.NewSettingsService(st)

	if _, err := svc.GetSettings(ctx, memberViewer); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member GetSettings error = %v, want ErrForbidden", err)
	}
	if _, err := svc.UpdateSettings(ctx, memberViewer, admin.SettingsInput{}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member UpdateSettings error = %v, want ErrForbidden", err)
	}
	if _, err := admin.NewSettingsService(nil).GetSettings(ctx, adminViewer); err == nil {
		t.Fatal("nil-store GetSettings succeeded")
	}

	defaults, err := svc.GetSettings(ctx, adminViewer)
	if err != nil {
		t.Fatalf("GetSettings defaults: %v", err)
	}
	if defaults.SiteName != "gobb" || defaults.Tagline != "" ||
		!defaults.RegistrationEnabled || !defaults.RequireEmailVerification ||
		defaults.TopicsPerPage != 30 || defaults.PostsPerPage != 20 ||
		defaults.MinPostsPerPage != 5 || defaults.MaxPostsPerPage != 100 ||
		defaults.FloodIntervalSeconds != 30 || defaults.EditWindowMinutes != 60 ||
		defaults.RegisterPerHour != 5 || defaults.LoginPerMinute != 10 ||
		defaults.MaxAttachmentBytes != 10485760 || defaults.MaxAttachmentsPerPost != 5 ||
		defaults.AvatarMaxBytes != 2097152 || defaults.AvatarMaxDimension != 256 ||
		defaults.SignatureMaxLength != 500 ||
		defaults.Language != "en" || defaults.DefaultTimezone != "UTC" ||
		defaults.DateFormat != defaultDateFormatForSettingsTest ||
		defaults.MinQueryLength != 3 || defaults.MaxQueryLength != 200 ||
		defaults.ResultsPerPage != 20 || defaults.ExcerptLength != 200 ||
		!defaults.MarkdownAllowImages || !defaults.MarkdownEnableTables ||
		!defaults.MarkdownEnableTaskLists || !defaults.MarkdownEnableStrikethrough ||
		!defaults.MarkdownLinkify {
		t.Fatalf("default settings = %+v", defaults)
	}

	input := settingsTestInputFromSettings(defaults)
	input.SiteName = "  Example Board  "
	input.Tagline = "  Discuss things  "
	input.RegistrationEnabled = false
	input.RequireEmailVerification = false
	input.TopicsPerPage = "15"
	input.PostsPerPage = "25"
	input.MinPostsPerPage = "10"
	input.MaxPostsPerPage = "50"
	input.FloodIntervalSeconds = "12"
	input.EditWindowMinutes = "0"
	input.RegisterPerHour = "7"
	input.LoginPerMinute = "12"
	input.PasswordResetPerHour = "4"
	input.VerificationResendPerHour = "3"
	input.EmailChangePerHour = "6"
	input.ChangePasswordPerMinute = "8"
	input.ReportPerHour = "9"
	input.PMPerMinute = "11"
	input.SearchPerMinute = "21"
	input.MarkdownPreviewPerMinute = "31"
	input.UploadsPerHour = "41"
	input.MaxAttachmentBytes = "2048"
	input.MaxAttachmentsPerPost = "3"
	input.AvatarMaxBytes = "4096"
	input.AvatarMaxDimension = "128"
	input.SignatureMaxLength = "300"
	input.Language = " EN "
	input.DefaultTimezone = "Europe/Berlin"
	input.DateFormat = "2006-01-02"
	input.MinQueryLength = "2"
	input.MaxQueryLength = "100"
	input.ResultsPerPage = "10"
	input.ExcerptLength = "150"
	input.MarkdownAllowImages = false
	input.MarkdownEnableTables = false
	input.MarkdownEnableTaskLists = false
	input.MarkdownEnableStrikethrough = false
	input.MarkdownLinkify = false

	updated, err := svc.UpdateSettings(ctx, adminViewer, input)
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if updated.SiteName != "Example Board" || updated.Tagline != "Discuss things" ||
		updated.RegistrationEnabled || updated.RequireEmailVerification ||
		updated.TopicsPerPage != 15 || updated.PostsPerPage != 25 ||
		updated.MinPostsPerPage != 10 || updated.MaxPostsPerPage != 50 ||
		updated.FloodIntervalSeconds != 12 || updated.EditWindowMinutes != 0 ||
		updated.RegisterPerHour != 7 || updated.LoginPerMinute != 12 ||
		updated.MaxAttachmentBytes != 2048 || updated.MaxAttachmentsPerPost != 3 ||
		updated.AvatarMaxBytes != 4096 || updated.AvatarMaxDimension != 128 ||
		updated.SignatureMaxLength != 300 || updated.Language != "en" ||
		updated.DefaultTimezone != "Europe/Berlin" || updated.DateFormat != "2006-01-02" ||
		updated.MinQueryLength != 2 || updated.MaxQueryLength != 100 ||
		updated.ResultsPerPage != 10 || updated.ExcerptLength != 150 ||
		updated.MarkdownAllowImages || updated.MarkdownEnableTables ||
		updated.MarkdownEnableTaskLists || updated.MarkdownEnableStrikethrough ||
		updated.MarkdownLinkify {
		t.Fatalf("updated settings = %+v", updated)
	}
	reloaded, err := svc.GetSettings(ctx, adminViewer)
	if err != nil || reloaded != updated {
		t.Fatalf("GetSettings after update = %+v, %v; want %+v", reloaded, err, updated)
	}

	// Verify raw decimal/boolean persistence for representative keys.
	for key, want := range map[string]string{
		admin.SettingSiteName:                    "Example Board",
		admin.SettingSiteTagline:                 "Discuss things",
		admin.SettingRegistrationEnabled:         "false",
		admin.SettingRequireEmailVerification:    "false",
		admin.SettingTopicsPerPage:               "15",
		admin.SettingPostsPerPage:                "25",
		admin.SettingFloodIntervalSeconds:        "12",
		admin.SettingEditWindowMinutes:           "0",
		admin.SettingMaxAttachmentBytes:          "2048",
		admin.SettingMaxAttachmentsPerPost:       "3",
		admin.SettingAvatarMaxBytes:              "4096",
		admin.SettingAvatarMaxDimension:          "128",
		admin.SettingLocaleLanguage:              "en",
		admin.SettingLocaleDateFormat:            "2006-01-02",
		admin.SettingMarkdownAllowImages:         "false",
		admin.SettingMarkdownEnableTables:        "false",
		admin.SettingMarkdownEnableTaskLists:     "false",
		admin.SettingMarkdownEnableStrikethrough: "false",
		admin.SettingMarkdownLinkify:             "false",
	} {
		got, err := st.GetSetting(ctx, key)
		if err != nil || got != want {
			t.Fatalf("stored %s = %q, %v; want %q", key, got, err, want)
		}
	}

	auditRows := loadBoardAuditRows(t, h, admin.ActionSettingsUpdate)
	if len(auditRows) != 1 {
		t.Fatalf("settings update audit rows = %+v, want 1", auditRows)
	}
	row := auditRows[0]
	if row.ActorUserID != h.UserID || row.TargetType != "settings" || row.TargetID != "site" {
		t.Fatalf("settings audit row = %+v", row)
	}
	metadata := boardAuditMetadata(t, row.Metadata)
	changed := metadata["changed"]
	if changed == nil {
		t.Fatalf("settings audit metadata missing changed keys: %#v", metadata)
	}

	// Invalid settings return field errors and persist nothing.
	before := settingsSnapshot(t, st)
	invalid := settingsTestInputFromSettings(updated)
	invalid.SiteName = "   "
	invalid.Tagline = "line one\nline two"
	invalid.TopicsPerPage = "0"
	invalid.PostsPerPage = "abc"
	invalid.MinPostsPerPage = "10"
	invalid.MaxPostsPerPage = "5"
	invalid.FloodIntervalSeconds = "-1"
	invalid.EditWindowMinutes = "-1"
	invalid.RegisterPerHour = "0"
	invalid.MaxAttachmentBytes = "0"
	invalid.MaxAttachmentsPerPost = "101"
	invalid.AvatarMaxDimension = "0"
	invalid.Language = "bad tag!"
	invalid.DefaultTimezone = "Mars/Olympus"
	invalid.DateFormat = " "
	invalid.MinQueryLength = "10"
	invalid.MaxQueryLength = "2"
	invalid.ResultsPerPage = "0"
	invalid.ExcerptLength = "0"
	if _, err := svc.UpdateSettings(ctx, adminViewer, invalid); !errors.Is(err, admin.ErrValidation) {
		t.Fatalf("invalid UpdateSettings error = %v, want ErrValidation", err)
	} else {
		var validation *admin.ValidationError
		if !errors.As(err, &validation) {
			t.Fatalf("invalid UpdateSettings error type = %T", err)
		}
		for _, key := range []string{
			admin.SettingSiteName,
			admin.SettingSiteTagline,
			admin.SettingTopicsPerPage,
			admin.SettingPostsPerPage,
			admin.SettingMaxPostsPerPage,
			admin.SettingFloodIntervalSeconds,
			admin.SettingEditWindowMinutes,
			admin.SettingRegisterPerHour,
			admin.SettingMaxAttachmentBytes,
			admin.SettingMaxAttachmentsPerPost,
			admin.SettingAvatarMaxDimension,
			admin.SettingLocaleLanguage,
			admin.SettingLocaleDefaultTimezone,
			admin.SettingLocaleDateFormat,
			admin.SettingSearchMaxQueryLength,
			admin.SettingSearchResultsPerPage,
			admin.SettingSearchExcerptLength,
		} {
			if validation.Fields[key] == "" {
				t.Errorf("validation missing field %q: %#v", key, validation.Fields)
			}
		}
		if !strings.Contains(validation.Fields[admin.SettingLocaleDefaultTimezone], "timezone") {
			t.Errorf("timezone validation message = %q", validation.Fields[admin.SettingLocaleDefaultTimezone])
		}
	}
	if after := settingsSnapshot(t, st); !settingsMapsEqual(before, after) {
		t.Fatalf("invalid update changed settings")
	}
	if rows := loadBoardAuditRows(t, h, admin.ActionSettingsUpdate); len(rows) != 1 {
		t.Fatalf("invalid update wrote audit rows = %+v", rows)
	}

	// Invalid persisted values remain editable through LoadSettings and can be
	// corrected by submitting the form again.
	if err := st.SetSetting(ctx, admin.SettingPostsPerPage, "1"); err != nil {
		t.Fatal(err)
	}
	loaded, fieldErrors, err := svc.LoadSettings(ctx, adminViewer)
	if err != nil {
		t.Fatalf("LoadSettings with invalid persisted value: %v", err)
	}
	if loaded.PostsPerPage != "1" || fieldErrors[admin.SettingPostsPerPage] == "" {
		t.Fatalf("LoadSettings invalid persisted value = %q, errors=%#v", loaded.PostsPerPage, fieldErrors)
	}
	if _, err := svc.GetSettings(ctx, adminViewer); !errors.Is(err, admin.ErrValidation) {
		t.Fatalf("GetSettings with invalid persisted value error = %v, want ErrValidation", err)
	}
	if _, err := svc.UpdateSettings(ctx, adminViewer, settingsTestInputFromSettings(updated)); err != nil {
		t.Fatalf("restore settings after invalid persisted value: %v", err)
	}

	// Stale administrator claims are rejected after demotion.
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleUser); err != nil {
		t.Fatalf("demote admin: %v", err)
	}
	validAgain := settingsTestInputFromSettings(updated)
	validAgain.SiteName = "Should Not Persist"
	if _, err := svc.UpdateSettings(ctx, adminViewer, validAgain); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("stale admin UpdateSettings error = %v, want ErrForbidden", err)
	}
	if got, err := st.GetSetting(ctx, admin.SettingSiteName); err != nil || got != "Example Board" {
		t.Fatalf("site name after demoted update = %q, %v", got, err)
	}
	if _, err := svc.GetSettings(ctx, adminViewer); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("stale admin GetSettings error = %v, want ErrForbidden", err)
	}
}

func settingsMapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

type demotingSettingsStore struct {
	store.Store
	demote    func() error
	triggered bool
}

func (s *demotingSettingsStore) WithTx(ctx context.Context, fn func(tx store.Store) error) error {
	return s.Store.WithTx(ctx, func(tx store.Store) error {
		if !s.triggered {
			s.triggered = true
			if err := s.demote(); err != nil {
				return err
			}
		}
		return fn(tx)
	})
}

func TestSettingsServiceDemotionRaceSQLite(t *testing.T) {
	testSettingsDemotionRace(t, testdb.NewSQLite(t))
}

func TestSettingsServiceDemotionRacePostgres(t *testing.T) {
	testSettingsDemotionRace(t, testdb.NewPostgres(t))
}

var errAuditInjected = errors.New("audit insertion failed")

type failingAuditStore struct {
	store.Store
}

func (s *failingAuditStore) WithTx(ctx context.Context, fn func(store.Store) error) error {
	return s.Store.WithTx(ctx, func(tx store.Store) error {
		return fn(&failingAuditTxStore{Store: tx})
	})
}

type failingAuditTxStore struct {
	store.Store
}

func (s *failingAuditTxStore) InsertAudit(context.Context, store.AuditEntry) (store.AuditEntry, error) {
	return store.AuditEntry{}, errAuditInjected
}

func TestSettingsServiceAuditRollbackSQLite(t *testing.T) {
	testSettingsAuditRollback(t, testdb.NewSQLite(t))
}

func TestSettingsServiceAuditRollbackPostgres(t *testing.T) {
	testSettingsAuditRollback(t, testdb.NewPostgres(t))
}

func testSettingsAuditRollback(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	st := openSettingsTestStore(t, h)
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	adminViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleAdmin}}
	defaults, err := admin.NewSettingsService(st).GetSettings(ctx, adminViewer)
	if err != nil {
		t.Fatal(err)
	}
	input := settingsTestInputFromSettings(defaults)
	input.SiteName = "Audit Failure Board"
	before := settingsSnapshot(t, st)
	if _, err := admin.NewSettingsService(&failingAuditStore{Store: st}).UpdateSettings(ctx, adminViewer, input); !errors.Is(err, errAuditInjected) {
		t.Fatalf("UpdateSettings audit failure error = %v, want injected error", err)
	}
	if after := settingsSnapshot(t, st); !settingsMapsEqual(before, after) {
		t.Fatal("settings changed after audit failure; transaction was not rolled back")
	}
	if rows := loadBoardAuditRows(t, h, admin.ActionSettingsUpdate); len(rows) != 0 {
		t.Fatalf("audit failure left audit rows = %+v", rows)
	}
}

type barrierSettingsStore struct {
	store.Store
	once    sync.Once
	entered chan struct{}
	release chan struct{}
}

func (s *barrierSettingsStore) WithTx(ctx context.Context, fn func(store.Store) error) error {
	return s.Store.WithTx(ctx, func(tx store.Store) error {
		return fn(&barrierSettingsTxStore{Store: tx, parent: s})
	})
}

type barrierSettingsTxStore struct {
	store.Store
	parent *barrierSettingsStore
}

func (s *barrierSettingsTxStore) ListSettings(ctx context.Context) (map[string]string, error) {
	first := false
	s.parent.once.Do(func() { first = true })
	if first {
		close(s.parent.entered)
		select {
		case <-s.parent.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return s.Store.ListSettings(ctx)
}

func TestSettingsServiceConcurrentUpdatesSQLite(t *testing.T) {
	testSettingsConcurrentUpdates(t, testdb.NewSQLite(t))
}

func TestSettingsServiceConcurrentUpdatesPostgres(t *testing.T) {
	testSettingsConcurrentUpdates(t, testdb.NewPostgres(t))
}

func testSettingsConcurrentUpdates(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	st := openSettingsTestStore(t, h)
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	adminViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleAdmin}}
	defaults, err := admin.NewSettingsService(st).GetSettings(ctx, adminViewer)
	if err != nil {
		t.Fatal(err)
	}
	firstInput := settingsTestInputFromSettings(defaults)
	firstInput.SiteName = "Board A"
	firstInput.MinPostsPerPage = "10"
	firstInput.MaxPostsPerPage = "50"
	firstInput.PostsPerPage = "20"
	secondInput := settingsTestInputFromSettings(defaults)
	secondInput.SiteName = "Board B"
	secondInput.MinPostsPerPage = "5"
	secondInput.MaxPostsPerPage = "10"
	secondInput.PostsPerPage = "10"

	barrier := &barrierSettingsStore{
		Store:   st,
		entered: make(chan struct{}),
		release: make(chan struct{}),
	}
	svc := admin.NewSettingsService(barrier)
	firstDone := make(chan error, 1)
	go func() {
		_, err := svc.UpdateSettings(ctx, adminViewer, firstInput)
		firstDone <- err
	}()
	select {
	case <-barrier.entered:
	case err := <-firstDone:
		t.Fatalf("first update finished before barrier: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("first update did not reach settings read")
	}
	secondDone := make(chan error, 1)
	go func() {
		_, err := svc.UpdateSettings(ctx, adminViewer, secondInput)
		secondDone <- err
	}()
	select {
	case err := <-secondDone:
		t.Fatalf("second update completed while first held the settings lock: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	close(barrier.release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first update: %v", err)
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("second update: %v", err)
	}
	final, err := admin.NewSettingsService(st).GetSettings(ctx, adminViewer)
	if err != nil {
		t.Fatalf("final settings are invalid: %v", err)
	}
	if final.SiteName != "Board B" || final.MinPostsPerPage != 5 || final.MaxPostsPerPage != 10 || final.PostsPerPage != 10 {
		t.Fatalf("final settings after concurrent updates = %+v, want second update", final)
	}
}

func testSettingsDemotionRace(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	st := openSettingsTestStore(t, h)
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	adminViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleAdmin}}
	defaults, err := admin.NewSettingsService(st).GetSettings(ctx, adminViewer)
	if err != nil {
		t.Fatal(err)
	}
	input := settingsTestInputFromSettings(defaults)
	input.SiteName = "Raced Board"
	racing := admin.NewSettingsService(&demotingSettingsStore{
		Store: st,
		demote: func() error {
			_, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleUser)
			return err
		},
	})
	if _, err := racing.UpdateSettings(ctx, adminViewer, input); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("demotion race UpdateSettings error = %v, want ErrForbidden", err)
	}
	got, err := st.GetSetting(ctx, admin.SettingSiteName)
	if err != nil || got != "gobb" {
		t.Fatalf("site name after demotion race = %q, %v; want gobb", got, err)
	}
	if rows := loadBoardAuditRows(t, h, admin.ActionSettingsUpdate); len(rows) != 0 {
		t.Fatalf("demotion race audit rows = %+v, want none", rows)
	}
}
