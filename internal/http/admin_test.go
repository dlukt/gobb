package http

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/dlukt/gobb/internal/testboard"
)

func TestAdminShellAccessLayoutAndCSRF(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		_ = testboard.New(t, fx.harness)
		admin := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)
		member := loginAccountClient(t, fx, "alice@example.com", testboard.TestPassword)
		guest := newAccountClient(fx)

		for name, client := range map[string]*accountClient{"member": member, "guest": guest} {
			for _, path := range []string{"/admin", "/admin/users", "/admin/settings"} {
				rec := client.get(path)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("%s GET %s status = %d, want 403", name, path, rec.Code)
				}
				mustContainAll(t, rec.Body.String(), "Administrator access required")
				if got := rec.Header().Get("Cache-Control"); got != "no-store" {
					t.Fatalf("%s GET %s Cache-Control = %q, want no-store", name, path, got)
				}
			}
			rec := client.postForm("/admin/categories", nil)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s POST /admin/categories status = %d, want 403", name, rec.Code)
			}
			mustContainAll(t, rec.Body.String(), "Administrator access required")
		}

		rec := admin.get("/admin")
		if rec.Code != http.StatusOK {
			t.Fatalf("admin GET /admin status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("admin GET /admin Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, rec)
		body := rec.Body.String()
		mustContainAll(t, body,
			"<h1", "Administration",
			`aria-label="Administration"`,
			"Dashboard",
			"Signed in as", "admin",
			"Open Categories",
			"Open Maintenance",
		)
		if !activeLink(body, "/admin") {
			t.Error("admin dashboard did not mark the Dashboard navigation link active")
		}
		for _, href := range []string{
			"/admin/categories",
			"/admin/forums",
			"/admin/groups",
			"/admin/users",
			"/admin/ranks",
			"/admin/bans",
			"/admin/reports",
			"/admin/settings",
			"/admin/audit",
			"/admin/maintenance",
		} {
			if !strings.Contains(body, `href="`+href+`"`) {
				t.Errorf("admin dashboard missing navigation link %q", href)
			}
		}

		for _, path := range []string{"/admin/categories", "/admin/forums", "/admin/groups"} {
			sectionRec := admin.get(path)
			if sectionRec.Code != http.StatusOK {
				t.Fatalf("admin GET %s status = %d, want 200", path, sectionRec.Code)
			}
			if got := sectionRec.Header().Get("Cache-Control"); got != accountPageCacheControl {
				t.Fatalf("admin GET %s Cache-Control = %q, want %q", path, got, accountPageCacheControl)
			}
			assertDocumentNonce(t, sectionRec)
			if !activeLink(sectionRec.Body.String(), path) {
				t.Errorf("admin GET %s did not mark its sidebar link active", path)
			}
		}
		for _, path := range []string{
			"/admin/users",
			"/admin/ranks",
			"/admin/bans",
			"/admin/reports",
			"/admin/settings",
			"/admin/audit",
			"/admin/maintenance",
		} {
			sectionRec := admin.get(path)
			if sectionRec.Code != http.StatusNotImplemented {
				t.Fatalf("admin GET %s status = %d, want 501", path, sectionRec.Code)
			}
			if got := sectionRec.Header().Get("Cache-Control"); got != accountPageCacheControl {
				t.Fatalf("admin GET %s Cache-Control = %q, want %q", path, got, accountPageCacheControl)
			}
			assertDocumentNonce(t, sectionRec)
			sectionBody := sectionRec.Body.String()
			mustContainAll(t, sectionBody,
				"Not implemented yet",
				`aria-label="Administration"`,
				"Back to administration",
				`href="/admin/categories"`,
			)
			if !activeLink(sectionBody, path) {
				t.Errorf("admin GET %s did not mark its sidebar link active", path)
			}
		}

		// Admin POST actions are CSRF-protected, and the guarded shell fallback
		// is only reachable with a valid token and admin role.
		rec = admin.get("/admin")
		if rec.Code != http.StatusOK {
			t.Fatalf("admin GET /admin for CSRF setup status = %d", rec.Code)
		}
		rec = admin.postFormWithoutToken("/admin/groups", nil)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "invalid csrf token") {
			t.Fatalf("admin POST without CSRF status = %d body = %q", rec.Code, rec.Body.String())
		}
		rec = admin.postFormWithToken("/admin/groups", nil, "not-a-valid-token")
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "invalid csrf token") {
			t.Fatalf("admin POST with bad CSRF status = %d body = %q", rec.Code, rec.Body.String())
		}
		rec = admin.postForm("/admin/groups", nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("admin group POST with CSRF and empty form status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Enter a group name.", `id="create-group-form"`)
		rec = admin.postForm("/admin/users", nil)
		if rec.Code != http.StatusNotImplemented {
			t.Fatalf("admin placeholder POST with CSRF status = %d, want 501", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Users", "Not implemented yet", `aria-label="Administration"`)

		// Descendant and root POST fallbacks stay protected from non-admins.
		for _, path := range []string{"/admin/unknown", "/admin/"} {
			if rec := member.get(path); rec.Code != http.StatusForbidden {
				t.Fatalf("member GET %s status = %d, want 403", path, rec.Code)
			}
			if rec := admin.get(path); rec.Code != http.StatusNotFound {
				t.Fatalf("admin GET %s status = %d, want 404", path, rec.Code)
			}
		}
		if rec := member.postForm("/admin", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("member POST /admin status = %d, want 403", rec.Code)
		}
		if rec := admin.postForm("/admin", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("admin POST /admin status = %d, want 404", rec.Code)
		}
	})
}

func activeLink(body, href string) bool {
	pattern := regexp.MustCompile(`<a href="` + regexp.QuoteMeta(href) + `"[^>]*aria-current="page"`)
	return pattern.MatchString(body)
}
