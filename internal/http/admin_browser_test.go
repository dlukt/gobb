package http

import (
	"context"
	"errors"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

func newAdminBrowserServer(t *testing.T) (*httptest.Server, *appauth.Adapter, string) {
	t.Helper()
	mailer := &captureMailer{}
	harness := testdb.NewSQLiteWithMailer(t, mailer)
	ctx := context.Background()
	st := sqlitestore.New(harness.DB.SQLite)
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatalf("seed.Apply: %v", err)
	}
	registered, err := harness.Auth.Register(ctx, core.RegisterCommand{
		Email:    "browser-admin@example.com",
		Username: "browseradmin",
		Password: "TestPassword123!",
	})
	if err != nil {
		t.Fatalf("register browser admin: %v", err)
	}
	token := mailer.waitToken(t, "verification", "browser-admin@example.com", 1)
	if _, err := harness.Auth.VerifyEmail(ctx, core.VerifyEmailCommand{Token: token}); err != nil {
		t.Fatalf("verify browser admin: %v", err)
	}
	if _, err := harness.Auth.UpdateRole(ctx, registered.User.ID, core.RoleAdmin); err != nil {
		t.Fatalf("promote browser admin: %v", err)
	}
	login, err := harness.Auth.Login(ctx, core.LoginCommand{
		Email:    "browser-admin@example.com",
		Password: "TestPassword123!",
	})
	if err != nil {
		t.Fatalf("login browser admin: %v", err)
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
				raw, err := st.GetSetting(ctx, "verification.require_email")
				if errors.Is(err, store.ErrNotFound) {
					return true, nil
				}
				if err != nil {
					return false, err
				}
				return strings.EqualFold(strings.TrimSpace(raw), "true"), nil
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
		Store:     st,
		AppSecret: secret,
		Logger:    discardTestLogger(),
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	srv.Config.Handler = handler
	srv.Start()
	t.Cleanup(srv.Close)
	return srv, adapter, login.Token
}

func TestAdminBoardCRUDBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the admin CRUD browser test")
	}
	srv, adapter, sessionToken := newAdminBrowserServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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
		"source": `window.__adminCSP = [];
document.addEventListener("securitypolicyviolation", e => {
  const violation = e.violatedDirective + " " + e.blockedURI;
  window.__adminCSP.push(violation);
  try {
    const previous = JSON.parse(sessionStorage.getItem("__adminCSP") || "[]");
    previous.push(violation);
    sessionStorage.setItem("__adminCSP", JSON.stringify(previous));
  } catch (_) {}
});`,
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
	call("Page.navigate", map[string]any{"url": srv.URL + "/admin/categories"})
	wait(`document.readyState === "complete" && document.querySelector("h1")?.textContent === "Categories" && !!document.getElementById("create-category-form")`)

	run(`(() => {
		const f = document.getElementById("create-category-form");
		f.elements.title.value = "General";
		f.elements.slug.value = "general";
		f.elements.description.value = "General talk";
		f.requestSubmit();
	})()`)
	wait(`location.pathname === "/admin/categories" && document.body.textContent.includes("Category created.") && document.body.textContent.includes("General")`)

	run(`(() => {
		const f = document.getElementById("create-category-form");
		f.elements.title.value = "Second";
		f.elements.slug.value = "second";
		f.requestSubmit();
	})()`)
	wait(`location.pathname === "/admin/categories" && document.body.textContent.includes("Second") && document.body.textContent.includes("Category created.")`)

	run(`document.querySelector('button[aria-label="Move Second up"]').click()`)
	wait(`location.pathname === "/admin/categories" && document.body.textContent.includes("Category order updated.")`)
	var categoryOrder []string
	if err := browser.evalInto(ctx, session, `[...document.querySelectorAll('main section[aria-labelledby="category-list-heading"] h3')].map(h => h.textContent.trim())`, &categoryOrder); err != nil {
		t.Fatal(err)
	}
	if len(categoryOrder) != 2 || categoryOrder[0] != "Second" || categoryOrder[1] != "General" {
		t.Fatalf("category order after browser move = %v", categoryOrder)
	}

	run(`(() => {
		const row = [...document.querySelectorAll('main section[aria-labelledby="category-list-heading"] li')]
			.find(li => li.querySelector("h3")?.textContent.trim() === "General");
		row.querySelector('a[href$="/edit"]').click();
	})()`)
	wait(`location.pathname.endsWith("/edit") && !!document.getElementById("edit-category-form") && document.getElementById("edit-category-form").elements.title.value === "General"`)
	run(`(() => {
		const f = document.getElementById("edit-category-form");
		f.elements.title.value = "General Updated";
		f.elements.is_visible.checked = false;
		f.requestSubmit();
	})()`)
	wait(`location.pathname === "/admin/categories" && document.body.textContent.includes("Category updated.") && document.body.textContent.includes("General Updated") && document.body.textContent.includes("Hidden")`)

	run(`location.href = "/admin/forums"`)
	wait(`location.pathname === "/admin/forums" && document.querySelector("h1")?.textContent === "Forums" && !!document.getElementById("create-forum-form")`)

	run(`(() => {
		const f = document.getElementById("create-forum-form");
		const category = [...f.elements.category_id.options].find(o => o.textContent.includes("General Updated"));
		f.elements.category_id.value = category.value;
		f.elements.title.value = "Discussion";
		f.elements.slug.value = "discussion";
		f.elements.description.value = "Discussion forum";
		f.requestSubmit();
	})()`)
	wait(`location.pathname === "/admin/forums" && document.body.textContent.includes("Forum created.") && document.body.textContent.includes("Discussion")`)

	run(`(() => {
		const f = document.getElementById("create-forum-form");
		const category = [...f.elements.category_id.options].find(o => o.textContent.includes("General Updated"));
		f.elements.category_id.value = category.value;
		const parent = [...f.elements.parent_forum_id.options].find(o => o.textContent.includes("Discussion"));
		f.elements.parent_forum_id.value = parent.value;
		f.elements.title.value = "Subforum";
		f.elements.slug.value = "subforum";
		f.requestSubmit();
	})()`)
	wait(`location.pathname === "/admin/forums" && document.body.textContent.includes("Forum created.") && document.body.textContent.includes("Subforum of Discussion")`)

	run(`(() => {
		const row = [...document.querySelectorAll('main section[aria-labelledby="forum-list-heading"] li')]
			.find(li => li.querySelector("h3")?.textContent.trim() === "Discussion");
		row.querySelector('a[href$="/edit"]').click();
	})()`)
	wait(`location.pathname.endsWith("/edit") && !!document.getElementById("edit-forum-form") && document.getElementById("edit-forum-form").elements.title.value === "Discussion"`)
	run(`(() => {
		const f = document.getElementById("edit-forum-form");
		f.elements.title.value = "Discussion Updated";
		f.elements.is_archived.checked = true;
		f.requestSubmit();
	})()`)
	wait(`location.pathname === "/admin/forums" && document.body.textContent.includes("Forum updated.") && document.body.textContent.includes("Discussion Updated") && document.body.textContent.includes("Archived") && document.body.textContent.includes("Subforum of Discussion Updated")`)

	run(`document.querySelector('button[aria-label="Delete Subforum"]').click()`)
	wait(`location.pathname === "/admin/forums" && document.body.textContent.includes("Forum deleted.") && !document.body.textContent.includes("Subforum of")`)
	run(`document.querySelector('button[aria-label="Delete Discussion Updated"]').click()`)
	wait(`location.pathname === "/admin/forums" && document.body.textContent.includes("Forum deleted.") && !document.body.textContent.includes("Discussion Updated")`)

	run(`location.href = "/admin/categories"`)
	wait(`location.pathname === "/admin/categories" && document.querySelector("h1")?.textContent === "Categories"`)
	run(`document.querySelector('button[aria-label="Delete Second"]').click()`)
	wait(`location.pathname === "/admin/categories" && document.body.textContent.includes("Category deleted.") && !document.body.textContent.includes("Second")`)
	run(`document.querySelector('button[aria-label="Delete General Updated"]').click()`)
	wait(`location.pathname === "/admin/categories" && document.body.textContent.includes("Category deleted.") && document.body.textContent.includes("No categories yet")`)

	var csp []string
	if err := browser.evalInto(ctx, session, `JSON.parse(sessionStorage.getItem("__adminCSP") || "[]")`, &csp); err != nil {
		t.Fatal(err)
	}
	if len(csp) != 0 {
		t.Fatalf("admin CRUD CSP violations = %v", csp)
	}
}
