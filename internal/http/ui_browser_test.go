package http

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/forum"
)

func TestResponsiveThemeAndMotionBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the responsive UI browser test")
	}
	srv, fx, adapter, sessionToken := newWriteBrowserServer(t)
	ctx := context.Background()
	topic := fx.Topics["recent"]
	if _, err := forum.NewService(fx.Store).CreateReply(ctx, fx.Users["bob"].Viewer(), topic.ID, "@alice layout mention", nil); err != nil {
		t.Fatalf("create notification reply: %v", err)
	}
	forumPath := forumHref(fx.Forums["general"])

	runCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, chrome,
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
	wsURL, err := waitDevtools(runCtx, stderr)
	if err != nil {
		t.Fatal(err)
	}
	browser, err = dialCDP(runCtx, wsURL)
	if err != nil {
		t.Fatal(err)
	}
	var target struct {
		TargetID string `json:"targetId"`
	}
	if err := browser.call(runCtx, "Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		t.Fatal(err)
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := browser.call(runCtx, "Target.attachToTarget", map[string]any{
		"targetId": target.TargetID, "flatten": true,
	}, &attached); err != nil {
		t.Fatal(err)
	}
	session := attached.SessionID
	call := func(method string, params map[string]any) {
		t.Helper()
		if err := browser.callSession(runCtx, session, method, params, nil); err != nil {
			t.Fatal(err)
		}
	}
	run := func(expression string) {
		t.Helper()
		if err := browser.eval(runCtx, session, expression); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(expression string) {
		t.Helper()
		if err := browser.waitExpr(runCtx, session, expression); err != nil {
			t.Fatalf("browser condition failed: %s: %v", expression, err)
		}
	}
	emulateWidth := func(width int, mobile bool) {
		t.Helper()
		call("Emulation.setDeviceMetricsOverride", map[string]any{
			"width": width, "height": 844, "deviceScaleFactor": 1, "mobile": mobile,
		})
	}
	emulateMedia := func(colorScheme, reducedMotion string) {
		t.Helper()
		call("Emulation.setEmulatedMedia", map[string]any{
			"media": "screen",
			"features": []map[string]string{
				{"name": "prefers-color-scheme", "value": colorScheme},
				{"name": "prefers-reduced-motion", "value": reducedMotion},
			},
		})
	}

	assertNoMembersLinks := func(view string) {
		t.Helper()
		var menus []string
		if err := browser.evalInto(runCtx, session, `[...document.querySelectorAll("nav a[href]")]
			.filter(link => link.pathname === "/members")
			.map(link => link.closest("nav").getAttribute("aria-label"))`, &menus); err != nil {
			t.Fatal(err)
		}
		if len(menus) != 0 {
			t.Fatalf("%s navigation contains Members links in %v", view, menus)
		}
	}

	call("Page.enable", map[string]any{})
	call("Network.enable", map[string]any{})
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": `window.__uiCSP = [];
document.addEventListener("securitypolicyviolation", e => {
  const violation = e.violatedDirective + " " + e.blockedURI;
  window.__uiCSP.push(violation);
  try {
    const previous = JSON.parse(sessionStorage.getItem("__uiCSP") || "[]");
    previous.push(violation);
    sessionStorage.setItem("__uiCSP", JSON.stringify(previous));
  } catch (_) {}
});`,
	})
	emulateWidth(1280, false)
	call("Page.navigate", map[string]any{"url": srv.URL + "/"})
	wait(`document.readyState === "complete" &&
		document.querySelector('nav[aria-label="Primary"] a[href="/login"]')?.getClientRects().length > 0`)
	assertNoMembersLinks("guest desktop")

	emulateWidth(390, false)
	wait(`document.querySelector('#mobile-nav a[href="/login"]')?.getClientRects().length > 0`)
	run(`document.querySelector("header details summary").click()`)
	wait(`document.querySelector("header details")?.open &&
		document.querySelector('nav[aria-label="Mobile menu"] a[href="/login"]')?.getClientRects().length > 0`)
	assertNoMembersLinks("guest mobile")

	if err := browser.callSession(runCtx, session, "Network.setCookie", map[string]any{
		"name":     adapter.SessionCookieName(),
		"value":    sessionToken,
		"url":      srv.URL + "/",
		"path":     "/",
		"httpOnly": true,
		"sameSite": "Lax",
	}, nil); err != nil {
		t.Fatalf("set session cookie: %v", err)
	}

	emulateWidth(390, false)
	emulateMedia("light", "no-preference")
	call("Page.navigate", map[string]any{"url": srv.URL + forumPath})
	wait(`document.readyState === "complete" && document.querySelector("h1")?.textContent === "General discussion"`)

	var mobile struct {
		NavPosition  string `json:"navPosition"`
		NavBottom    int    `json:"navBottom"`
		InnerHeight  int    `json:"innerHeight"`
		Primary      string `json:"primary"`
		TableDisplay string `json:"tableDisplay"`
		CardsDisplay string `json:"cardsDisplay"`
		CardsText    string `json:"cardsText"`
		MobileBadge  string `json:"mobileBadge"`
		MenuBadge    string `json:"menuBadge"`
		Overflow     int    `json:"overflow"`
		SkipLink     string `json:"skipLink"`
		MainTarget   bool   `json:"mainTarget"`
	}
	if err := browser.evalInto(runCtx, session, `(() => {
		const nav = document.getElementById("mobile-nav");
		const rect = nav ? nav.getBoundingClientRect() : null;
		const cards = document.querySelector('[data-slot="topic-cards"]');
		const table = document.querySelector("table");
		const tableWrap = table ? table.closest("div") : null;
		return {
			navPosition: nav ? getComputedStyle(nav).position : "",
			navBottom: rect ? Math.round(rect.bottom) : 0,
			innerHeight: window.innerHeight,
			primary: getComputedStyle(document.querySelector('nav[aria-label="Primary"]')).display,
			tableDisplay: tableWrap ? getComputedStyle(tableWrap).display : "",
			cardsDisplay: cards ? getComputedStyle(cards).display : "",
			cardsText: cards?.textContent || "",
			mobileBadge: document.getElementById("notification-badge-mobile")?.getAttribute("aria-label") || "",
			menuBadge: document.getElementById("notification-badge-menu")?.getAttribute("aria-label") || "",
			overflow: document.documentElement.scrollWidth - document.documentElement.clientWidth,
			skipLink: document.querySelector('a[href="#main"]')?.textContent || "",
			mainTarget: !!document.getElementById("main"),
		};
	})()`, &mobile); err != nil {
		t.Fatal(err)
	}
	if mobile.NavPosition != "fixed" || mobile.NavBottom > mobile.InnerHeight+1 || mobile.NavBottom < mobile.InnerHeight/2 {
		t.Fatalf("mobile nav is not fixed at the bottom: %+v", mobile)
	}
	if mobile.Primary != "none" || mobile.TableDisplay != "none" || mobile.CardsDisplay == "none" {
		t.Fatalf("mobile navigation/cards visibility = %+v", mobile)
	}
	if !strings.Contains(mobile.CardsText, "Recent discussion") || mobile.MobileBadge != "1 unread notifications" || mobile.MenuBadge != "1 unread notifications" {
		t.Fatalf("mobile cards/badges = %+v", mobile)
	}
	if mobile.Overflow > 1 {
		t.Fatalf("mobile layout overflows horizontally by %dpx", mobile.Overflow)
	}
	if mobile.SkipLink != "Skip to content" || !mobile.MainTarget {
		t.Fatalf("skip link/main target = %+v", mobile)
	}

	// The header menu opens from the keyboard, contains the full navigation,
	// and dismisses with Escape or a click outside.
	run(`document.querySelector("header details summary").focus()`)
	if err := pressKey(runCtx, browser, session, "Enter", "Enter", 13, "\r"); err != nil {
		t.Fatal(err)
	}
	wait(`document.querySelector("header details")?.open && document.querySelector('nav[aria-label="Mobile menu"]')?.textContent.includes("Settings") && document.querySelector('nav[aria-label="Mobile menu"]')?.textContent.includes("Log out")`)
	assertNoMembersLinks("signed-in mobile")
	if err := pressKey(runCtx, browser, session, "Escape", "Escape", 27, ""); err != nil {
		t.Fatal(err)
	}
	wait(`!document.querySelector("header details")?.open`)
	run(`document.querySelector("header details summary").click()`)
	wait(`document.querySelector("header details")?.open`)
	run(`document.querySelector("main h1").click()`)
	wait(`!document.querySelector("header details")?.open`)

	// Tablet widths use the mobile navigation without horizontal overflow.
	emulateWidth(768, false)
	wait(`getComputedStyle(document.querySelector('nav[aria-label="Primary"]')).display === "none" &&
		getComputedStyle(document.getElementById("mobile-nav")).display !== "none"`)
	var tabletOverflow int
	if err := browser.evalInto(runCtx, session, `document.documentElement.scrollWidth - document.documentElement.clientWidth`, &tabletOverflow); err != nil {
		t.Fatal(err)
	}
	if tabletOverflow > 1 {
		t.Fatalf("tablet layout overflows horizontally by %dpx", tabletOverflow)
	}

	emulateWidth(1024, false)
	wait(`getComputedStyle(document.querySelector('nav[aria-label="Primary"]')).display !== "none" &&
		getComputedStyle(document.querySelector("table").closest("div")).display !== "none" &&
		getComputedStyle(document.querySelector('[data-slot="topic-cards"]')).display === "none" &&
		getComputedStyle(document.getElementById("mobile-nav")).display === "none"`)
	assertNoMembersLinks("signed-in desktop")

	// The theme toggle persists through complete reloads for signed-in users.
	run(`document.querySelector('form[action="/theme"] button[type="submit"]').click()`)
	wait(`document.readyState === "complete" && location.pathname === ` + strconv.Quote(forumPath) + ` && document.documentElement.classList.contains("light")`)
	call("Page.reload", map[string]any{})
	wait(`document.readyState === "complete" && document.documentElement.classList.contains("light") && document.querySelector('form[action="/theme"] button')?.getAttribute("aria-label") === "Theme: Light. Switch to dark theme."`)
	run(`document.querySelector('form[action="/theme"] button[type="submit"]').click()`)
	wait(`document.readyState === "complete" && location.pathname === ` + strconv.Quote(forumPath) + ` && document.documentElement.classList.contains("dark")`)
	call("Page.reload", map[string]any{})
	wait(`document.readyState === "complete" && document.documentElement.classList.contains("dark") && document.querySelector('form[action="/theme"] button')?.getAttribute("aria-label") === "Theme: Dark. Switch to system theme."`)

	// Returning to system follows the OS preference, and reduced motion
	// disables transitions/animations as well as the shared motion tokens.
	emulateMedia("dark", "reduce")
	run(`document.querySelector('form[action="/theme"] button[type="submit"]').click()`)
	wait(`document.readyState === "complete" && location.pathname === ` + strconv.Quote(forumPath) + ` && !document.documentElement.classList.contains("dark") && !document.documentElement.classList.contains("light")`)
	wait(`matchMedia("(prefers-color-scheme: dark)").matches && matchMedia("(prefers-reduced-motion: reduce)").matches`)
	var motion struct {
		ColorScheme string  `json:"colorScheme"`
		MotionFast  float64 `json:"motionFast"`
		Transition  float64 `json:"transition"`
		Animation   float64 `json:"animation"`
	}
	if err := browser.evalInto(runCtx, session, `(() => {
		const parseMs = value => value.split(",").map(part => {
			const trimmed = part.trim();
			if (trimmed.endsWith("ms")) return parseFloat(trimmed);
			if (trimmed.endsWith("s")) return parseFloat(trimmed) * 1000;
			return parseFloat(trimmed) || 0;
		}).reduce((max, current) => Math.max(max, current), 0);
		const root = getComputedStyle(document.documentElement);
		const button = getComputedStyle(document.querySelector('form[action="/theme"] button'));
		return {
			colorScheme: root.colorScheme,
			motionFast: parseMs(root.getPropertyValue("--motion-fast")),
			transition: parseMs(button.transitionDuration),
			animation: parseMs(button.animationDuration),
		};
	})()`, &motion); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(motion.ColorScheme, "dark") {
		t.Fatalf("system dark theme color-scheme = %q", motion.ColorScheme)
	}
	if motion.MotionFast > 0.01 || motion.Transition > 0.01 || motion.Animation > 0.01 {
		t.Fatalf("reduced motion styles = %+v", motion)
	}
	wait(`!!document.querySelector('form[action="/theme"] button[type="submit"]')`)

	// Accessible names for interactive form controls on profile settings.
	call("Page.navigate", map[string]any{"url": srv.URL + "/settings/profile"})
	wait(`document.readyState === "complete" && document.querySelector("h1")?.textContent === "Profile settings"`)
	var unnamed []string
	if err := browser.evalInto(runCtx, session, `[...document.querySelectorAll("input:not([type=hidden]), select, textarea")]
		.filter(el => !el.disabled && !el.hidden && el.getClientRects().length > 0)
		.filter(el => !(el.labels?.length || el.getAttribute("aria-label") || el.getAttribute("aria-labelledby")))
		.map(el => el.tagName + ":" + (el.name || el.id || el.type))`, &unnamed); err != nil {
		t.Fatal(err)
	}
	if len(unnamed) != 0 {
		t.Fatalf("form controls without accessible names: %v", unnamed)
	}

	var csp []string
	if err := browser.evalInto(runCtx, session, `JSON.parse(sessionStorage.getItem("__uiCSP") || "[]")`, &csp); err != nil {
		t.Fatal(err)
	}
	if len(csp) != 0 {
		t.Fatalf("responsive UI CSP violations = %v", csp)
	}
}
