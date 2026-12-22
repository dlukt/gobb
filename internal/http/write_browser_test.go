package http

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
	"github.com/dlukt/gobb/internal/testdb"
)

func newWriteBrowserServer(t *testing.T) (*httptest.Server, *testboard.Fixture, *appauth.Adapter, string) {
	t.Helper()
	mailer := &captureMailer{}
	harness := testdb.NewSQLiteWithMailer(t, mailer)
	fx := testboard.New(t, harness)
	ctx := context.Background()
	token := mailer.waitToken(t, "verification", "alice@example.com", 1)
	if _, err := harness.Auth.VerifyEmail(ctx, core.VerifyEmailCommand{Token: token}); err != nil {
		t.Fatalf("verify alice: %v", err)
	}
	result, err := harness.Auth.Login(ctx, core.LoginCommand{
		Email:    "alice@example.com",
		Password: testboard.TestPassword,
	})
	if err != nil {
		t.Fatalf("login alice: %v", err)
	}
	srv := httptest.NewUnstartedServer(nil)
	baseURL := "http://" + srv.Listener.Addr().String()
	secret := []byte("0123456789abcdef0123456789abcdef")
	adapter, err := appauth.NewAdapter(appauth.AdapterConfig{
		Service:   harness.Auth,
		BaseURL:   baseURL,
		AppSecret: secret,
		Hooks: appauth.Hooks{
			RequireEmailVerification: func(ctx context.Context) (bool, error) {
				raw, err := fx.Store.GetSetting(ctx, "verification.require_email")
				if errors.Is(err, store.ErrNotFound) {
					return true, nil
				}
				if err != nil {
					return false, err
				}
				return strconv.ParseBool(strings.TrimSpace(raw))
			},
		},
		Logger: discardTestLogger(),
	})
	if err != nil {
		t.Fatalf("NewAdapter: %v", err)
	}
	handler, err := NewHandler(Config{
		BaseURL:   baseURL,
		Auth:      adapter,
		Store:     fx.Store,
		AppSecret: secret,
		Logger:    discardTestLogger(),
		DataDir:   harness.Config.DataDir,
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	srv.Config.Handler = handler
	srv.Start()
	t.Cleanup(srv.Close)
	return srv, fx, adapter, result.Token
}

func TestWritePreviewAndQuoteBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the write browser test")
	}
	srv, fx, adapter, sessionToken := newWriteBrowserServer(t)
	topic := fx.Topics["recent"]
	firstPost := fx.Posts["recent-1"]
	topicPath := topicHref(topic)

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chrome,
		"--headless=new", "--disable-gpu", "--no-sandbox",
		"--remote-debugging-port=0", "--remote-allow-origins=*",
		"--user-data-dir="+t.TempDir(), "about:blank",
	)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var browser *cdpConn
	defer func() {
		if browser != nil {
			closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer closeCancel()
			_ = browser.call(closeCtx, "Browser.close", map[string]any{}, nil)
			browser.Close()
		}
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}()
	wsURL, err := waitDevtools(ctx, stderr)
	if err != nil {
		t.Fatal(err)
	}
	browser, err = dialCDP(ctx, wsURL)
	if err != nil {
		t.Fatal(err)
	}
	var target struct {
		TargetID string `json:"targetId"`
	}
	if err := browser.call(ctx, "Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		t.Fatal(err)
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := browser.call(ctx, "Target.attachToTarget", map[string]any{
		"targetId": target.TargetID, "flatten": true,
	}, &attached); err != nil {
		t.Fatal(err)
	}
	session := attached.SessionID
	call := func(method string, params map[string]any) {
		t.Helper()
		if err := browser.callSession(ctx, session, method, params, nil); err != nil {
			t.Fatal(err)
		}
	}
	run := func(expression string) {
		t.Helper()
		if err := browser.eval(ctx, session, expression); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(expression string) {
		t.Helper()
		if err := browser.waitExpr(ctx, session, expression); err != nil {
			t.Fatal(err)
		}
	}
	call("Page.enable", map[string]any{})
	call("Network.enable", map[string]any{})
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": `window.__writeCSP = [];
document.addEventListener("securitypolicyviolation", e =>
  window.__writeCSP.push(e.violatedDirective + " " + e.blockedURI));`,
	})
	if err := browser.callSession(ctx, session, "Network.setCookie", map[string]any{
		"name":     adapter.SessionCookieName(),
		"value":    sessionToken,
		"url":      srv.URL + "/",
		"path":     "/",
		"httpOnly": true,
		"sameSite": "Lax",
	}, nil); err != nil {
		t.Fatalf("set session cookie: %v", err)
	}
	call("Page.navigate", map[string]any{"url": srv.URL + topicPath})
	wait(`document.readyState === "complete" && document.querySelector("h1")?.textContent === "Recent discussion" && !!document.getElementById("reply-body")`)
	wait(`document.querySelector('a[aria-label="Quote post #1"]') !== null`)

	run(`document.querySelector('a[aria-label="Quote post #1"]').click()`)
	wait(`location.pathname === ` + strconv.Quote(topicPath) +
		` && location.search === "?quote=` + strconv.FormatInt(firstPost.ID, 10) + `"` +
		` && document.getElementById("reply-body")?.value.includes("> **alice wrote:**")`)
	var quoted struct {
		Value     string   `json:"value"`
		ReplyTo   string   `json:"replyTo"`
		CSP       []string `json:"csp"`
		FormOk    bool     `json:"formOk"`
		QuoteHref string   `json:"quoteHref"`
	}
	if err := browser.evalInto(ctx, session, `({
		value: document.getElementById("reply-body").value,
		replyTo: document.querySelector('input[name="reply_to_post_id"]')?.value || "",
		csp: window.__writeCSP || [],
		formOk: document.getElementById("reply-form")?.getAttribute("action") === "/t/`+strconv.FormatInt(topic.ID, 10)+`/replies",
		quoteHref: document.querySelector('a[aria-label="Quote post #1"]')?.getAttribute("href") || ""
	})`, &quoted); err != nil {
		t.Fatal(err)
	}
	if !quoted.FormOk {
		t.Fatal("reply form action did not match the topic replies endpoint")
	}
	if quoted.ReplyTo != strconv.FormatInt(firstPost.ID, 10) {
		t.Fatalf("reply_to_post_id = %q, want %d", quoted.ReplyTo, firstPost.ID)
	}
	if !strings.Contains(quoted.Value, "> **alice wrote:**") ||
		!strings.Contains(quoted.Value, "> Body for Recent discussion") {
		t.Fatalf("quoted textarea = %q", quoted.Value)
	}
	if quoted.QuoteHref != topicPath+"?quote="+strconv.FormatInt(firstPost.ID, 10) {
		t.Fatalf("quote link href = %q", quoted.QuoteHref)
	}
	if len(quoted.CSP) != 0 {
		t.Fatalf("quote page CSP violations = %v", quoted.CSP)
	}

	previewSource := "## Preview\n\n**Bold** <script>alert(1)</script> [bad](javascript:alert(1))\n\n- item"
	run(fmt.Sprintf(`(() => {
		const t = document.getElementById("reply-body");
		t.value = %s;
		t.dispatchEvent(new Event("input", {bubbles: true}));
	})()`, strconv.Quote(previewSource)))
	wait(`document.getElementById("markdown-preview")?.innerHTML.includes("<strong>Bold</strong>")`)
	var preview struct {
		HTML string   `json:"html"`
		Text string   `json:"text"`
		CSP  []string `json:"csp"`
	}
	if err := browser.evalInto(ctx, session, `({
		html: document.getElementById("markdown-preview")?.innerHTML || "",
		text: document.getElementById("markdown-preview")?.textContent || "",
		csp: window.__writeCSP || []
	})`, &preview); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(preview.HTML, "<h2>Preview</h2>") || !strings.Contains(preview.HTML, "<li>item</li>") {
		t.Fatalf("preview HTML = %q", preview.HTML)
	}
	if strings.Contains(strings.ToLower(preview.HTML), "<script") || strings.Contains(preview.HTML, "javascript:") {
		t.Fatalf("preview rendered unsafe content: %q", preview.HTML)
	}
	if len(preview.CSP) != 0 {
		t.Fatalf("preview CSP violations = %v", preview.CSP)
	}

	// The Preview button uses the same endpoint and patch target.
	run(`(() => {
		const t = document.getElementById("reply-body");
		t.value = "*Button preview*";
		t.dispatchEvent(new Event("input", {bubbles: true}));
		document.querySelector('#reply-form button[type="button"]').click();
	})()`)
	wait(`document.getElementById("markdown-preview")?.innerHTML.includes("<em>Button preview</em>")`)

	// A slow preview request exposes the pending status and busy/disabled
	// button state, then clears both once the patch arrives.
	call("Network.emulateNetworkConditions", map[string]any{
		"offline": false, "latency": 400,
		"downloadThroughput": -1, "uploadThroughput": -1,
	})
	run(`(() => {
		const t = document.getElementById("reply-body");
		t.value = "Delayed preview";
		t.dispatchEvent(new Event("input", {bubbles: true}));
	})()`)
	wait(`[...document.querySelectorAll('#reply-form [role="status"]')].some(el => el.textContent.includes("Updating preview") && !el.hidden) &&
		document.querySelector('#reply-form button[type="button"]')?.getAttribute("aria-busy") === "true" &&
		document.querySelector('#reply-form button[type="button"]')?.hasAttribute("disabled")`)
	wait(`document.getElementById("markdown-preview")?.innerHTML.includes("Delayed preview") &&
		[...document.querySelectorAll('#reply-form [role="status"]')].every(el => !el.textContent.includes("Updating preview") || el.hidden) &&
		document.querySelector('#reply-form button[type="button"]')?.getAttribute("aria-busy") === "false" &&
		!document.querySelector('#reply-form button[type="button"]')?.hasAttribute("disabled")`)
	call("Network.emulateNetworkConditions", map[string]any{
		"offline": false, "latency": 0,
		"downloadThroughput": -1, "uploadThroughput": -1,
	})

	var cspAfter []string
	if err := browser.evalInto(ctx, session, `window.__writeCSP || []`, &cspAfter); err != nil {
		t.Fatal(err)
	}
	if len(cspAfter) != 0 {
		t.Fatalf("button preview CSP violations = %v", cspAfter)
	}
}
