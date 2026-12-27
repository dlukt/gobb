//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/html"
)

const (
	e2eAdminUsername = "admin"
	e2eAdminEmail    = "admin@example.com"
	e2eAdminPassword = "AdminPassword123!"
	e2eUserUsername  = "e2e_user"
	e2eUserEmail     = "e2e-user@example.com"
	e2eUserPassword  = "UserPassword123!"
)

// TestProductionBinaryWorkflow exercises the core community flow against the
// production binary backed only by SQLite and local files.
func TestProductionBinaryWorkflow(t *testing.T) {
	bin := filepath.Join(moduleRoot(t), "bin", "server")
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("missing %s (run make build): %v", bin, err)
	}

	dataDir := t.TempDir()
	if err := os.Chmod(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Bootstrap the first administrator with the same process binary.
	createAdmin := exec.Command(bin, "create-admin",
		"--username="+e2eAdminUsername,
		"--email="+e2eAdminEmail,
		"--password="+e2eAdminPassword,
	)
	createAdmin.Env = envWith(map[string]string{
		"BASE_URL":        "http://127.0.0.1:8080",
		"DATA_DIR":        dataDir,
		"DATABASE_DRIVER": "sqlite",
		"DATABASE_URL":    "",
		"SMTP_HOST":       "",
		"APP_SECRET":      "",
		"LOG_LEVEL":       "error",
	})
	if out, err := createAdmin.CombinedOutput(); err != nil {
		t.Fatalf("create-admin failed: %v\n%s", err, out)
	}

	// Pick a loopback port just before launching the server so the configured
	// public origin matches the actual listener and HTTP cookies work.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	baseURL := "http://" + addr

	cmd := exec.Command(bin)
	cmd.Env = envWith(map[string]string{
		"ADDR":            addr,
		"BASE_URL":        baseURL,
		"DATA_DIR":        dataDir,
		"DATABASE_DRIVER": "sqlite",
		"DATABASE_URL":    "",
		"SMTP_HOST":       "",
		"APP_SECRET":      "",
		"LOG_LEVEL":       "info",
	})
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	logs := &logBuffer{}
	scanPipe := func(prefix string, r io.Reader) {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			logs.add(prefix + sc.Text())
		}
	}
	go scanPipe("stdout: ", stdout)
	go scanPipe("stderr: ", stderr)

	var waitErr error
	done := make(chan struct{})
	go func() {
		waitErr = cmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})

	waitForReady(t, baseURL, done, &waitErr, logs)

	admin := newSession(t, baseURL)
	user := newSession(t, baseURL)
	guest := newSession(t, baseURL)

	// Login as the bootstrap administrator.
	page := admin.get("/login").requireStatus(t, http.StatusOK)
	requireContains(t, page.text(), "Log in")
	admin.postForm("/login", url.Values{
		"email":    {e2eAdminEmail},
		"password": {e2eAdminPassword},
	}).requireRedirect(t, "/")
	adminPage := admin.get("/admin").requireStatus(t, http.StatusOK)
	requireContains(t, adminPage.text(), "Administration", "Signed in as", e2eAdminUsername)

	// Admin site settings: update the tagline and disable posting flood checks
	// so the workflow can create a topic and reply immediately.
	settingsPage := admin.get("/admin/settings").requireStatus(t, http.StatusOK)
	settings := parseHTMLForm(t, settingsPage.text(), "settings-form")
	if got := settings.Get("posting.flood_interval_seconds"); got != "30" {
		t.Fatalf("default flood interval = %q, want 30", got)
	}
	settings.Set("site.tagline", "E2E community")
	settings.Set("posting.flood_interval_seconds", "0")
	admin.postForm("/admin/settings", settings).requireRedirect(t, "/admin/settings")
	updatedSettings := admin.get("/admin/settings").requireStatus(t, http.StatusOK)
	requireContains(t, updatedSettings.text(), "Site settings updated.", "E2E community")
	home := admin.get("/").requireStatus(t, http.StatusOK)
	requireContains(t, home.text(), "E2E community")

	// Create the category and public forum that members will post in.
	admin.get("/admin/categories").requireStatus(t, http.StatusOK)
	admin.postForm("/admin/categories", url.Values{
		"title":       {"General"},
		"slug":        {"general"},
		"description": {"General discussion"},
		"is_visible":  {"1"},
	}).requireRedirect(t, "/admin/categories")
	categoriesPage := admin.get("/admin/categories").requireStatus(t, http.StatusOK)
	requireContains(t, categoriesPage.text(), "Category created.", "General")
	categoryID := firstMatchInt(t, categoriesPage.text(), `(?s)>General</h3>.*?href="/admin/categories/(\d+)/edit"`)

	admin.get("/admin/forums").requireStatus(t, http.StatusOK)
	admin.postForm("/admin/forums", url.Values{
		"category_id": {strconv.FormatInt(categoryID, 10)},
		"title":       {"General Forum"},
		"slug":        {"general"},
		"description": {"Talk about anything"},
	}).requireRedirect(t, "/admin/forums")
	forumsPage := admin.get("/admin/forums").requireStatus(t, http.StatusOK)
	requireContains(t, forumsPage.text(), "Forum created.", "General Forum")
	forumID := firstMatchInt(t, forumsPage.text(), `(?s)>General Forum</h3>.*?href="/admin/forums/(\d+)/edit"`)
	forumPath := fmt.Sprintf("/f/%d-general", forumID)
	boardPage := guest.get("/").requireStatus(t, http.StatusOK)
	requireContains(t, boardPage.text(), forumPath, "General Forum")

	// Register, receive the development verification link, verify, log out, and
	// log back in.
	registerPage := user.get("/register").requireStatus(t, http.StatusOK)
	requireContains(t, registerPage.text(), "Create an account")
	user.postForm("/register", url.Values{
		"email":    {e2eUserEmail},
		"username": {e2eUserUsername},
		"password": {e2eUserPassword},
	}).requireRedirect(t, "/")
	registeredHome := user.get("/").requireStatus(t, http.StatusOK)
	requireContains(t, registeredHome.text(),
		"Welcome, "+e2eUserUsername+"!",
		"Check your email to verify your account.",
		"Verify your email address",
	)

	link := logs.waitForLink(t, e2eUserEmail)
	verifyURL, err := url.Parse(link)
	if err != nil || verifyURL.Scheme != "http" || verifyURL.Host != addr ||
		verifyURL.Path != "/verify-email" || verifyURL.Query().Get("token") == "" {
		t.Fatalf("verification link = %q (parse err %v), want http://%s/verify-email?token=...", link, err, addr)
	}
	verifyPage := user.get(verifyURL.RequestURI()).requireStatus(t, http.StatusOK)
	verifyToken := inputValue(t, verifyPage.text(), "token")
	if verifyToken == "" {
		t.Fatal("verification form did not contain a token")
	}
	requireContains(t, verifyPage.text(), "Verify email")
	user.postForm("/verify-email", url.Values{
		"token": {verifyToken},
	}).requireRedirect(t, "/")
	verifiedHome := user.get("/").requireStatus(t, http.StatusOK)
	requireContains(t, verifiedHome.text(), "Your email address has been verified.")
	requireNotContains(t, verifiedHome.text(), "Verify your email address")

	user.postForm("/logout", nil).requireRedirect(t, "/")
	loggedOutHome := user.get("/").requireStatus(t, http.StatusOK)
	requireContains(t, loggedOutHome.text(), "You have been logged out.")
	loginPage := user.get("/login").requireStatus(t, http.StatusOK)
	requireContains(t, loginPage.text(), "Log in")
	user.postForm("/login", url.Values{
		"email":    {e2eUserEmail},
		"password": {e2eUserPassword},
	}).requireRedirect(t, "/")
	loginHome := user.get("/").requireStatus(t, http.StatusOK)
	requireContains(t, loginHome.text(), "Welcome back, "+e2eUserUsername+".")

	// Create a topic with an attachment, then download it as a guest.
	newTopicPage := user.get(fmt.Sprintf("/new-topic?forum=%d", forumID)).requireStatus(t, http.StatusOK)
	requireContains(t, newTopicPage.text(), "New topic", "Create topic")
	attachmentName := "notes.txt"
	attachmentData := []byte("production binary attachment\n")
	createTopic := user.postMultipart(fmt.Sprintf("/f/%d/topics", forumID), url.Values{
		"title": {"Welcome to the E2E forum"},
		"body":  {"Hello **world** from the production binary."},
	}, []e2eFile{{
		field: "attachments",
		name:  attachmentName,
		data:  attachmentData,
	}})
	createTopic.requireStatus(t, http.StatusSeeOther)
	createTopic.requireLocationPrefix(t, "/t/")
	topicPath, topicID := parseTopicPath(t, createTopic.location)
	topicPage := user.get(topicPath).requireStatus(t, http.StatusOK)
	requireContains(t, topicPage.text(),
		"Welcome to the E2E forum",
		"Hello <strong>world</strong> from the production binary.",
		attachmentName,
	)
	attachmentID := firstMatchInt(t, topicPage.text(), `href="/attachments/(\d+)"`)
	download := guest.get(fmt.Sprintf("/attachments/%d", attachmentID)).requireStatus(t, http.StatusOK)
	if !strings.HasPrefix(download.header.Get("Content-Type"), "text/plain") {
		t.Fatalf("attachment Content-Type = %q, want text/plain", download.header.Get("Content-Type"))
	}
	if !bytes.Equal(download.body, attachmentData) {
		t.Fatalf("attachment body = %q, want %q", download.body, attachmentData)
	}
	if disposition := download.header.Get("Content-Disposition"); !strings.HasPrefix(disposition, "attachment") || !strings.Contains(disposition, attachmentName) {
		t.Fatalf("attachment Content-Disposition = %q", disposition)
	}
	if got := download.header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("attachment X-Content-Type-Options = %q", got)
	}

	// Reply and edit the reply.
	reply := user.postForm(fmt.Sprintf("/t/%d/replies", topicID), url.Values{
		"body": {"Original reply **text**"},
	})
	reply.requireStatus(t, http.StatusSeeOther)
	reply.requireLocationPrefix(t, topicPath)
	postID := firstMatchInt(t, reply.location, `#post-(\d+)`)
	topicAfterReply := user.get(stripFragment(reply.location)).requireStatus(t, http.StatusOK)
	requireContains(t, topicAfterReply.text(), "Reply posted.", "Original reply", "<strong>text</strong>")

	editPage := user.get(fmt.Sprintf("/posts/%d/edit", postID)).requireStatus(t, http.StatusOK)
	requireContains(t, editPage.text(), "Edit post", "Original reply **text**")
	user.postForm(fmt.Sprintf("/posts/%d/edit", postID), url.Values{
		"body":        {"Edited reply **content**"},
		"edit_reason": {"E2E edit"},
	}).requireRedirect(t, fmt.Sprintf("%s#post-%d", topicPath, postID))
	topicAfterEdit := user.get(topicPath).requireStatus(t, http.StatusOK)
	requireContains(t, topicAfterEdit.text(), "Post updated.", "Edited reply", "<strong>content</strong>")

	// Moderate the topic as the administrator.
	adminTopic := admin.get(topicPath).requireStatus(t, http.StatusOK)
	requireContains(t, adminTopic.text(), "Moderation", fmt.Sprintf(`action="/mod/topics/%d/pin"`, topicID))
	admin.postForm(fmt.Sprintf("/mod/topics/%d/pin", topicID), url.Values{
		"pinned": {"1"},
	}).requireRedirect(t, topicPath)
	pinnedTopic := admin.get(topicPath).requireStatus(t, http.StatusOK)
	requireContains(t, pinnedTopic.text(), "Topic pinned.", "Pinned")

	// Search finds the edited reply through the full-text index.
	searchPage := guest.get("/search?q=Edited+reply").requireStatus(t, http.StatusOK)
	requireContains(t, searchPage.text(),
		"Welcome to the E2E forum",
		fmt.Sprintf(`href="%s#post-%d"`, topicPath, postID),
		"<mark>",
	)

	// Member account and profile settings persist.
	accountPage := user.get("/settings/account").requireStatus(t, http.StatusOK)
	requireContains(t, accountPage.text(), "Account settings")
	user.postForm("/settings/account", url.Values{
		"action":   {"username"},
		"username": {"e2e_member"},
	}).requireRedirect(t, "/settings/account")
	updatedAccount := user.get("/settings/account").requireStatus(t, http.StatusOK)
	requireContains(t, updatedAccount.text(), "Your username has been updated.", "e2e_member")

	user.get("/settings/profile").requireStatus(t, http.StatusOK)
	user.postMultipart("/settings/profile", url.Values{
		"bio":            {"E2E bio"},
		"location":       {"Testville"},
		"website":        {"https://example.org/e2e"},
		"signature":      {"Signed by **E2E**"},
		"timezone":       {"Europe/Berlin"},
		"theme":          {"dark"},
		"posts_per_page": {"10"},
	}, nil).requireRedirect(t, "/settings/profile")
	updatedProfile := user.get("/settings/profile").requireStatus(t, http.StatusOK)
	requireContains(t, updatedProfile.text(), "Your profile has been updated.")
	profileForm := parseHTMLFormAction(t, updatedProfile.text(), "/settings/profile")
	for key, want := range map[string]string{
		"bio":            "E2E bio",
		"location":       "Testville",
		"website":        "https://example.org/e2e",
		"signature":      "Signed by **E2E**",
		"timezone":       "Europe/Berlin",
		"theme":          "dark",
		"posts_per_page": "10",
	} {
		if got := profileForm.Get(key); got != want {
			t.Fatalf("profile form %q = %q, want %q", key, got, want)
		}
	}
}

type e2eFile struct {
	field string
	name  string
	data  []byte
}

type e2eResponse struct {
	status   int
	header   http.Header
	body     []byte
	location string
}

func (r e2eResponse) text() string { return string(r.body) }

func (r e2eResponse) requireStatus(t *testing.T, want int) e2eResponse {
	t.Helper()
	if r.status != want {
		t.Fatalf("status = %d, want %d; body = %s", r.status, want, r.body)
	}
	return r
}

func (r e2eResponse) requireRedirect(t *testing.T, wantLocation string) {
	t.Helper()
	if r.status != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303; body = %s", r.status, r.body)
	}
	if got := r.location; got != wantLocation {
		t.Fatalf("redirect location = %q, want %q", got, wantLocation)
	}
}

func (r e2eResponse) requireLocationPrefix(t *testing.T, prefix string) {
	t.Helper()
	if r.status != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303; body = %s", r.status, r.body)
	}
	if !strings.HasPrefix(r.location, prefix) {
		t.Fatalf("redirect location = %q, want prefix %q", r.location, prefix)
	}
}

type e2eSession struct {
	t      *testing.T
	base   string
	client *http.Client
	jar    *cookiejar.Jar
	csrf   string
}

func newSession(t *testing.T, base string) *e2eSession {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &e2eSession{
		t:    t,
		base: base,
		jar:  jar,
		client: &http.Client{
			Jar:     jar,
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (s *e2eSession) request(method, path, contentType string, body []byte) e2eResponse {
	s.t.Helper()
	target := path
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		target = s.base + path
	}
	req, err := http.NewRequest(method, target, bytes.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("User-Agent", "gobb-e2e")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Origin", s.base)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	if token := inputValueOrEmpty(string(data), "csrf_token"); token != "" {
		s.csrf = token
	}
	return e2eResponse{
		status:   resp.StatusCode,
		header:   resp.Header,
		body:     data,
		location: resp.Header.Get("Location"),
	}
}

func (s *e2eSession) get(path string) e2eResponse {
	return s.request(http.MethodGet, path, "", nil)
}

func (s *e2eSession) ensureCSRF() {
	if s.csrf != "" {
		return
	}
	s.get("/")
	if s.csrf == "" {
		s.t.Fatal("CSRF token was not issued")
	}
}

func (s *e2eSession) postForm(path string, values url.Values) e2eResponse {
	s.t.Helper()
	s.ensureCSRF()
	clone := make(url.Values, len(values)+1)
	for key, list := range values {
		clone[key] = append([]string(nil), list...)
	}
	if clone.Get("csrf_token") == "" {
		clone.Set("csrf_token", s.csrf)
	}
	return s.request(http.MethodPost, path, "application/x-www-form-urlencoded", []byte(clone.Encode()))
}

func (s *e2eSession) postMultipart(path string, fields url.Values, files []e2eFile) e2eResponse {
	s.t.Helper()
	s.ensureCSRF()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("csrf_token", s.csrf); err != nil {
		s.t.Fatal(err)
	}
	for key, list := range fields {
		if key == "csrf_token" {
			continue
		}
		for _, value := range list {
			if err := writer.WriteField(key, value); err != nil {
				s.t.Fatal(err)
			}
		}
	}
	for _, file := range files {
		part, err := writer.CreateFormFile(file.field, file.name)
		if err != nil {
			s.t.Fatal(err)
		}
		if _, err := part.Write(file.data); err != nil {
			s.t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		s.t.Fatal(err)
	}
	return s.request(http.MethodPost, path, writer.FormDataContentType(), body.Bytes())
}

// ambientAppEnv lists every configuration variable the server and create-admin
// read so ambient developer settings cannot leak into the isolated workflow.
var ambientAppEnv = map[string]struct{}{
	"ADDR": {}, "BASE_URL": {}, "DATA_DIR": {}, "DATABASE_DRIVER": {},
	"DATABASE_URL": {}, "APP_SECRET": {}, "AUTO_MIGRATE": {},
	"MAX_UPLOAD_BYTES": {}, "TRUSTED_PROXIES": {}, "LOG_LEVEL": {},
	"SMTP_HOST": {}, "SMTP_PORT": {}, "SMTP_USER": {}, "SMTP_PASS": {},
	"SMTP_FROM": {}, "SMTP_TLS": {}, "ADMIN_USERNAME": {},
	"ADMIN_EMAIL": {}, "ADMIN_PASSWORD": {},
}

func envWith(overrides map[string]string) []string {
	out := make([]string, 0, len(os.Environ())+len(overrides))
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if _, replaced := overrides[key]; replaced {
			continue
		}
		if _, configKey := ambientAppEnv[key]; configKey {
			continue
		}
		out = append(out, entry)
	}
	for key, value := range overrides {
		out = append(out, key+"="+value)
	}
	return out
}

type logBuffer struct {
	mu    sync.Mutex
	lines []string
}

func (b *logBuffer) add(line string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lines = append(b.lines, line)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.Join(b.lines, "\n")
}

func (b *logBuffer) waitForLink(t *testing.T, recipient string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		b.mu.Lock()
		lines := append([]string(nil), b.lines...)
		b.mu.Unlock()
		for _, line := range lines {
			if !strings.Contains(line, recipient) {
				continue
			}
			if link := extractLogLink(line); link != "" {
				return link
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for a development email link to %s; logs:\n%s", recipient, b.String())
		}
		time.Sleep(25 * time.Millisecond)
	}
}

var logLinkPattern = regexp.MustCompile(`(?:^|\s)link=("(?:[^"\\]|\\.)*"|\S+)`)

func extractLogLink(line string) string {
	match := logLinkPattern.FindStringSubmatch(line)
	if len(match) != 2 {
		return ""
	}
	value := match[1]
	if strings.HasPrefix(value, `"`) {
		if unquoted, err := strconv.Unquote(value); err == nil {
			return unquoted
		}
	}
	return value
}

func waitForReady(t *testing.T, baseURL string, done <-chan struct{}, waitErr *error, logs *logBuffer) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	deadline := time.Now().Add(15 * time.Second)
	for {
		select {
		case <-done:
			t.Fatalf("server exited before becoming ready: %v\nlogs:\n%s", *waitErr, logs.String())
		default:
		}
		resp, err := client.Get(baseURL + "/healthz")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for server readiness; logs:\n%s", logs.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func requireContains(t *testing.T, body string, needles ...string) {
	t.Helper()
	for _, needle := range needles {
		if !strings.Contains(body, needle) {
			t.Fatalf("response does not contain %q:\n%s", needle, body)
		}
	}
}

func requireNotContains(t *testing.T, body string, needle string) {
	t.Helper()
	if strings.Contains(body, needle) {
		t.Fatalf("response unexpectedly contains %q:\n%s", needle, body)
	}
}

func firstMatchInt(t *testing.T, body, pattern string) int64 {
	t.Helper()
	match := regexp.MustCompile(pattern).FindStringSubmatch(body)
	if len(match) != 2 {
		t.Fatalf("pattern %q did not match in:\n%s", pattern, body)
	}
	value, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil || value <= 0 {
		t.Fatalf("pattern %q matched invalid value %q", pattern, match[1])
	}
	return value
}

func parseTopicPath(t *testing.T, location string) (string, int64) {
	t.Helper()
	path := stripFragment(location)
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	match := regexp.MustCompile(`^/t/(\d+)-[a-z0-9-]+$`).FindStringSubmatch(path)
	if len(match) != 2 {
		t.Fatalf("topic location %q is not a canonical topic path", location)
	}
	id, err := strconv.ParseInt(match[1], 10, 64)
	if err != nil {
		t.Fatalf("parse topic id from %q: %v", location, err)
	}
	return path, id
}

func stripFragment(location string) string {
	path, _, _ := strings.Cut(location, "#")
	return path
}

func inputValue(t *testing.T, page, name string) string {
	t.Helper()
	value := inputValueOrEmpty(page, name)
	if value == "" {
		t.Fatalf("page has no input named %q with a value", name)
	}
	return value
}

func inputValueOrEmpty(page, name string) string {
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		return ""
	}
	var value string
	var walk func(*html.Node) bool
	walk = func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "input" && nodeAttr(n, "name") == name {
			value = nodeAttr(n, "value")
			return true
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if walk(child) {
				return true
			}
		}
		return false
	}
	walk(doc)
	return value
}

// parseHTMLForm extracts the current field values from a named HTML form so
// tests can edit one setting and resubmit the rest exactly as a browser would.
func parseHTMLForm(t *testing.T, page, formID string) url.Values {
	t.Helper()
	return parseHTMLFormMatching(t, page, "id "+strconv.Quote(formID), func(n *html.Node) bool {
		return nodeAttr(n, "id") == formID
	})
}

func parseHTMLFormAction(t *testing.T, page, action string) url.Values {
	t.Helper()
	return parseHTMLFormMatching(t, page, "action "+strconv.Quote(action), func(n *html.Node) bool {
		return nodeAttr(n, "action") == action
	})
}

func parseHTMLFormMatching(t *testing.T, page, label string, match func(*html.Node) bool) url.Values {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	var form *html.Node
	var find func(*html.Node)
	find = func(n *html.Node) {
		if form != nil {
			return
		}
		if n.Type == html.ElementNode && n.Data == "form" && match(n) {
			form = n
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			find(child)
		}
	}
	find(doc)
	if form == nil {
		t.Fatalf("form %s not found", label)
	}
	values := url.Values{}
	var collect func(*html.Node)
	collect = func(n *html.Node) {
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			if child.Type != html.ElementNode {
				collect(child)
				continue
			}
			switch child.Data {
			case "input":
				name := nodeAttr(child, "name")
				if name == "" {
					collect(child)
					continue
				}
				inputType := strings.ToLower(nodeAttr(child, "type"))
				switch inputType {
				case "submit", "button", "file", "reset", "image":
					// Not submitted by browsers when clicking a different control.
				case "checkbox", "radio":
					if nodeHasAttr(child, "checked") {
						value := nodeAttr(child, "value")
						if value == "" {
							value = "on"
						}
						values.Add(name, value)
					}
				default:
					values.Add(name, nodeAttr(child, "value"))
				}
			case "textarea":
				if name := nodeAttr(child, "name"); name != "" {
					values.Set(name, nodeText(child))
				}
				collect(child)
			case "select":
				if name := nodeAttr(child, "name"); name != "" {
					values.Set(name, selectedOptionValue(child))
				}
				collect(child)
			default:
				collect(child)
			}
		}
	}
	collect(form)
	if len(values) == 0 {
		t.Fatalf("form %s has no fields", label)
	}
	return values
}

func selectedOptionValue(selectNode *html.Node) string {
	var fallback string
	var selected string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "option" {
			value := nodeAttr(n, "value")
			if value == "" {
				value = nodeText(n)
			}
			if fallback == "" {
				fallback = value
			}
			if nodeHasAttr(n, "selected") {
				selected = value
			}
			return
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(selectNode)
	if selected != "" {
		return selected
	}
	return fallback
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(*html.Node) {
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			switch child.Type {
			case html.TextNode:
				b.WriteString(child.Data)
			case html.ElementNode:
				walk(child)
			}
		}
	}
	walk(n)
	return b.String()
}

func nodeAttr(n *html.Node, key string) string {
	for _, attr := range n.Attr {
		if strings.EqualFold(attr.Key, key) {
			return attr.Val
		}
	}
	return ""
}

func nodeHasAttr(n *html.Node, key string) bool {
	for _, attr := range n.Attr {
		if strings.EqualFold(attr.Key, key) {
			return true
		}
	}
	return false
}
