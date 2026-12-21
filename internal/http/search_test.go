package http

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	adminpkg "github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func TestSearchHTTPFlowPermissionsBoundsAndRateLimit(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		alice := wf.alice
		admin := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)
		guest := newAccountClient(fx)
		general := wf.board.Forums["general"]
		private := wf.board.Forums["private"]

		form := guest.get("/search")
		if form.Code != http.StatusOK {
			t.Fatalf("GET /search status = %d, body = %s", form.Code, form.Body.String())
		}
		if got := form.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("search Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, form)
		mustContainAll(t, form.Body.String(),
			"<h1>Search</h1>",
			`id="search-form"`,
			`action="/search"`,
			`name="q"`,
			`name="forum"`,
			`name="author"`,
			`name="sort"`,
			"General discussion",
			"Announcements",
			"Empty forum",
		)
		mustContainNone(t, form.Body.String(), "Private lounge", "Secret forum")

		recentTopic := wf.board.Topics["recent"]
		recentHref := topicHref(recentTopic) + "#post-" + strconv.FormatInt(wf.board.Posts["recent-1"].ID, 10)
		results := guest.get("/search?q=Recent")
		if results.Code != http.StatusOK {
			t.Fatalf("guest search status = %d, body = %s", results.Code, results.Body.String())
		}
		if got := results.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("search results Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, results)
		mustContainAll(t, results.Body.String(),
			"Recent discussion",
			recentHref,
			"<mark>Recent</mark>",
			"General discussion",
			"2 results",
		)
		if !strings.Contains(results.Body.String(), `href="`+testBaseURL+`/search?q=Recent"`) {
			t.Fatalf("search results missing canonical URL: %s", results.Body.String())
		}

		// Private and hidden-category results are permission-filtered.
		mustContainNone(t, guest.get("/search?q=Private").Body.String(), "Private topic", "Private lounge")
		mustContainAll(t, alice.get("/search?q=Private").Body.String(), "Private topic", "Private lounge")
		mustContainNone(t, guest.get("/search?q=Hidden").Body.String(), "Hidden topic", "Secret forum")
		mustContainAll(t, admin.get("/search?q=Hidden").Body.String(), "Hidden topic", "Secret forum")

		// Forum filter validates access and input.
		if rec := guest.get("/search?q=Private&forum=" + strconv.FormatInt(private.ID, 10)); rec.Code != http.StatusNotFound {
			t.Fatalf("guest hidden forum filter status = %d, want 404", rec.Code)
		}
		if rec := alice.get("/search?q=Private&forum=" + strconv.FormatInt(private.ID, 10)); rec.Code != http.StatusOK ||
			!strings.Contains(rec.Body.String(), "Private topic") {
			t.Fatalf("registered forum filter = %d, %s", rec.Code, rec.Body.String())
		}
		if rec := alice.get("/search?q=Recent&forum=" + strconv.FormatInt(general.ID, 10)); rec.Code != http.StatusOK ||
			!strings.Contains(rec.Body.String(), "Recent discussion") {
			t.Fatalf("general forum filter = %d, %s", rec.Code, rec.Body.String())
		}
		for _, tc := range []struct {
			path string
			want string
		}{
			{"/search?q=Recent&forum=abc", "Choose a valid forum."},
			{"/search?q=ab", "at least 3 characters"},
			{"/search?q=" + strings.Repeat("z", 201), "at most 200 characters"},
		} {
			rec := guest.get(tc.path)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("GET %s status = %d, want 400", tc.path, rec.Code)
			}
			mustContainAll(t, rec.Body.String(), tc.want)
		}
		if err := fx.store.SetSetting(ctx, "search.min_query_length", "5"); err != nil {
			t.Fatal(err)
		}
		if rec := guest.get("/search?q=abcd"); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "at least 5 characters") {
			t.Fatalf("configured min length search = %d, %s", rec.Code, rec.Body.String())
		}
		if err := fx.store.SetSetting(ctx, "search.min_query_length", "3"); err != nil {
			t.Fatal(err)
		}

		// Query text and stored content are escaped in the results page.
		xssQuery := guest.get("/search?q=" + url.QueryEscape("<script>alert(1)</script>"))
		if xssQuery.Code != http.StatusOK {
			t.Fatalf("xss query status = %d, body = %s", xssQuery.Code, xssQuery.Body.String())
		}
		mustContainNone(t, xssQuery.Body.String(), "<script>alert(1)</script>")
		mustContainAll(t, xssQuery.Body.String(), "&lt;script&gt;alert(1)&lt;/script&gt;")

		svc := forum.NewService(fx.store)
		created, err := svc.CreateTopic(ctx, wf.board.Users["alice"].Viewer(), general.ID, "HTTP Search Deletable", "uniquedeleteme <script>alert(1)</script>")
		if err != nil {
			t.Fatalf("CreateTopic: %v", err)
		}
		stored := guest.get("/search?q=uniquedeleteme")
		if stored.Code != http.StatusOK {
			t.Fatalf("stored search status = %d, body = %s", stored.Code, stored.Body.String())
		}
		mustContainAll(t, stored.Body.String(), "HTTP Search Deletable", "<mark>uniquedeleteme</mark>")
		mustContainNone(t, stored.Body.String(), "<script>alert(1)</script>")

		deleteRec := alice.postForm("/posts/"+strconv.FormatInt(created.Post.ID, 10)+"/delete", nil)
		if deleteRec.Code != http.StatusSeeOther {
			t.Fatalf("delete post status = %d, body = %s", deleteRec.Code, deleteRec.Body.String())
		}
		mustContainNone(t, guest.get("/search?q=uniquedeleteme").Body.String(), "HTTP Search Deletable")

		// Search requests are rate-limited with the configured per-client key.
		fx.limiter.reset()
		if rec := alice.get("/search?q=Recent"); rec.Code != http.StatusOK {
			t.Fatalf("alice search status = %d", rec.Code)
		}
		call := fx.limiter.lastCall()
		if call.key != "search:user:"+wf.aliceID || call.limit != 20 || call.window != time.Minute {
			t.Fatalf("search limiter call = %+v", call)
		}
		fx.limiter.allow = false
		limited := alice.get("/search?q=Recent")
		if limited.Code != http.StatusTooManyRequests || limited.Header().Get("Retry-After") != "60" {
			t.Fatalf("rate-limited search = %d Retry-After=%q", limited.Code, limited.Header().Get("Retry-After"))
		}
		fx.limiter.allow = true
		fx.limiter.reset()
		if rec := guest.get("/search"); rec.Code != http.StatusOK {
			t.Fatalf("empty search form status = %d", rec.Code)
		}
		if fx.limiter.callCount() != 0 {
			t.Fatalf("empty search form consumed limiter: %+v", fx.limiter.calls)
		}

		// Pagination uses the configured results per page and preserves filters.
		if err := fx.store.SetSetting(ctx, "search.results_per_page", "1"); err != nil {
			t.Fatal(err)
		}
		firstPage := guest.get("/search?q=Body")
		if firstPage.Code != http.StatusOK {
			t.Fatalf("paginated search status = %d", firstPage.Code)
		}
		mustContainAll(t, firstPage.Body.String(), "Page 1 of", "page=2", "q=Body")
		secondPage := guest.get("/search?q=Body&page=2")
		if secondPage.Code != http.StatusOK {
			t.Fatalf("search page 2 status = %d", secondPage.Code)
		}
		if rec := guest.get("/search?q=Body&page=99"); rec.Code != http.StatusNotFound {
			t.Fatalf("out-of-range search page status = %d, want 404", rec.Code)
		}
		if err := fx.store.SetSetting(ctx, "search.results_per_page", "20"); err != nil {
			t.Fatal(err)
		}

		// Removing the global search permission denies access.
		if err := fx.store.DeleteGlobalPermissions(ctx, wf.board.Groups["guests"].ID); err != nil {
			t.Fatal(err)
		}
		denied := guest.get("/search?q=Recent")
		if denied.Code != http.StatusForbidden {
			t.Fatalf("search without global permission status = %d, want 403", denied.Code)
		}
		mustContainAll(t, denied.Body.String(), "Permission denied")
	})
}

func TestAdminMaintenanceRebuildSearchHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		admin := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)
		alice := wf.alice
		guest := newAccountClient(fx)

		if err := fx.store.ClearPostSearch(ctx); err != nil {
			t.Fatal(err)
		}
		if rec := admin.get("/search?q=Recent"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "No results found") {
			t.Fatalf("cleared search = %d, %s", rec.Code, rec.Body.String())
		}

		for name, client := range map[string]*accountClient{"guest": guest, "member": alice} {
			if rec := client.get("/admin/maintenance"); rec.Code != http.StatusForbidden {
				t.Fatalf("%s GET /admin/maintenance status = %d, want 403", name, rec.Code)
			}
			if rec := client.postForm("/admin/maintenance/search/rebuild", nil); rec.Code != http.StatusForbidden {
				t.Fatalf("%s POST rebuild status = %d, want 403", name, rec.Code)
			}
		}

		maintenance := admin.get("/admin/maintenance")
		if maintenance.Code != http.StatusOK {
			t.Fatalf("GET /admin/maintenance status = %d, body = %s", maintenance.Code, maintenance.Body.String())
		}
		if got := maintenance.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("maintenance Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, maintenance)
		mustContainAll(t, maintenance.Body.String(),
			"Maintenance",
			"Search index",
			"Rebuild search index",
			`id="maintenance-rebuild-search-form"`,
			`action="/admin/maintenance/search/rebuild"`,
			`name="csrf_token"`,
			`aria-label="Administration"`,
		)

		if rec := admin.postFormWithoutToken("/admin/maintenance/search/rebuild", nil); rec.Code != http.StatusForbidden ||
			!strings.Contains(rec.Body.String(), "invalid csrf token") {
			t.Fatalf("rebuild without CSRF status = %d, body = %q", rec.Code, rec.Body.String())
		}
		if rec := admin.get("/search?q=Recent"); !strings.Contains(rec.Body.String(), "No results found") {
			t.Fatalf("CSRF-rejected rebuild changed index: %s", rec.Body.String())
		}

		rebuild := admin.postForm("/admin/maintenance/search/rebuild", nil)
		if rebuild.Code != http.StatusSeeOther || rebuild.Header().Get("Location") != "/admin/maintenance" {
			t.Fatalf("rebuild response = %d %q, body = %s", rebuild.Code, rebuild.Header().Get("Location"), rebuild.Body.String())
		}
		after := admin.get("/admin/maintenance")
		mustContainAll(t, after.Body.String(), "Search index rebuilt for", "posts")

		adminID := wf.board.Users["admin"].ID
		entries, total, err := fx.store.ListAuditPage(ctx, store.AuditFilter{
			Action:       adminpkg.ActionMaintenanceRebuildSearch,
			ViewerUserID: adminID,
			Limit:        10,
		})
		if err != nil || total != 1 || len(entries) != 1 {
			t.Fatalf("maintenance audit entries = %+v total=%d err=%v", entries, total, err)
		}
		if entries[0].ActorUserID != adminID || entries[0].TargetType != "system" || !strings.Contains(entries[0].Metadata, "indexed_posts") {
			t.Fatalf("maintenance audit entry = %+v", entries[0])
		}
		restored := admin.get("/search?q=Recent")
		if restored.Code != http.StatusOK || !strings.Contains(restored.Body.String(), "Recent discussion") {
			t.Fatalf("restored search = %d, %s", restored.Code, restored.Body.String())
		}
	})
}
