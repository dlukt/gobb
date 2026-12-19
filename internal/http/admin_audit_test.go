package http

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/store"
)

func TestAdminAuditHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		admin, adminID := loginHTTPAdmin(t, fx)
		guest := newAccountClient(fx)
		fx.registerUser(t, "audit-member@example.com", "auditmember", "TestPassword123!", true)
		member := loginAccountClient(t, fx, "audit-member@example.com", "TestPassword123!")

		for name, client := range map[string]*accountClient{"guest": guest, "member": member} {
			rec := client.get("/admin/audit")
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s GET /admin/audit status = %d, want 403", name, rec.Code)
			}
			mustContainAll(t, rec.Body.String(), "Administrator access required")
		}
		emptyPage := admin.get("/admin/audit")
		if emptyPage.Code != http.StatusOK {
			t.Fatalf("admin GET /admin/audit status = %d, body = %s", emptyPage.Code, emptyPage.Body.String())
		}
		if got := emptyPage.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("audit Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, emptyPage)
		mustContainAll(t, emptyPage.Body.String(),
			"Audit log",
			`id="audit-filter-form"`,
			`name="actor"`,
			`name="action"`,
			`name="target_type"`,
			`name="target_id"`,
			"No audit entries found.",
		)

		// Generate real administrative audit entries through admin routes.
		if rec := admin.postForm("/admin/ranks", url.Values{"title": {"Audit Rank"}, "min_posts": {"0"}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("create rank status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if rec := admin.postForm("/admin/categories", url.Values{
			"title": {"Audit Category"}, "slug": {"audit-category"}, "is_visible": {"1"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("create category status = %d, body = %s", rec.Code, rec.Body.String())
		}
		forumID := int64(42)
		if _, err := fx.store.InsertAudit(ctx, store.AuditEntry{
			ActorUserID: adminID,
			Action:      "topic.pin",
			TargetType:  "topic",
			TargetID:    "42",
			ForumID:     &forumID,
			Metadata:    `{"note":"<script>alert(1)</script>","topic_id":42}`,
			CreatedAt:   time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}

		page := admin.get("/admin/audit")
		if page.Code != http.StatusOK {
			t.Fatalf("admin GET /admin/audit after actions status = %d, body = %s", page.Code, page.Body.String())
		}
		assertDocumentNonce(t, page)
		body := page.Body.String()
		mustContainAll(t, body,
			"admin.rank.create",
			"admin.category.create",
			"topic.pin",
			"httpadmin",
			`href="/admin/users/`+adminID+`"`,
			"#42",
			"forum #42",
			`&#34;title&#34;: &#34;Audit Rank&#34;`,
			`&#34;note&#34;`,
			"Audit Category",
		)
		mustContainNone(t, body, `<script>alert(1)</script>`)
		if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
			t.Fatalf("audit page did not escape metadata HTML:\n%s", body)
		}

		// Filter by action substring, actor, target type, and target ID.
		rankPage := admin.get("/admin/audit?action=RANK")
		if rankPage.Code != http.StatusOK {
			t.Fatalf("rank filter status = %d", rankPage.Code)
		}
		mustContainAll(t, rankPage.Body.String(), "admin.rank.create")
		mustContainNone(t, rankPage.Body.String(), "admin.category.create", "forum #42")

		actorPage := admin.get("/admin/audit?actor=" + url.QueryEscape(strings.ToUpper("httpadmin")))
		if actorPage.Code != http.StatusOK {
			t.Fatalf("actor filter status = %d", actorPage.Code)
		}
		mustContainAll(t, actorPage.Body.String(), "admin.rank.create", "admin.category.create", "topic.pin")

		missingActor := admin.get("/admin/audit?actor=no-such-actor")
		if missingActor.Code != http.StatusOK {
			t.Fatalf("missing actor filter status = %d", missingActor.Code)
		}
		mustContainAll(t, missingActor.Body.String(), "No audit entries found.")

		topicPage := admin.get("/admin/audit?target_type=topic&target_id=42")
		if topicPage.Code != http.StatusOK {
			t.Fatalf("target filter status = %d", topicPage.Code)
		}
		mustContainAll(t, topicPage.Body.String(), "topic.pin", "forum #42")
		mustContainNone(t, topicPage.Body.String(), "admin.rank.create", "admin.category.create")

		byIDPage := admin.get("/admin/audit?actor=" + url.QueryEscape(adminID) + "&target_id=42")
		if byIDPage.Code != http.StatusOK {
			t.Fatalf("actor id filter status = %d", byIDPage.Code)
		}
		mustContainAll(t, byIDPage.Body.String(), "topic.pin")
		mustContainNone(t, byIDPage.Body.String(), "admin.rank.create")

		// The audit page remains paginated and preserves active filters.
		paged := admin.get("/admin/audit?page=99&action=topic")
		if paged.Code != http.StatusOK {
			t.Fatalf("out-of-range audit page status = %d", paged.Code)
		}
		mustContainAll(t, paged.Body.String(), "topic.pin")
		mustContainNone(t, paged.Body.String(), "admin.rank.create")

		// Multi-page audit results preserve active filters in pagination links.
		base := time.Now().UTC().Add(-2 * time.Hour)
		if err := fx.store.WithTx(ctx, func(tx store.Store) error {
			for i := 1; i <= 51; i++ {
				if _, err := tx.InsertAudit(ctx, store.AuditEntry{
					ActorUserID: adminID,
					Action:      "paging.entry",
					TargetType:  "paging",
					TargetID:    strconv.Itoa(i),
					Metadata:    `{"index":` + strconv.Itoa(i) + `}`,
					CreatedAt:   base.Add(time.Duration(i) * time.Second),
				}); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatalf("insert paginated audit entries: %v", err)
		}
		pagedTwo := admin.get("/admin/audit?action=paging.entry&page=2")
		if pagedTwo.Code != http.StatusOK {
			t.Fatalf("audit page two status = %d", pagedTwo.Code)
		}
		mustContainAll(t, pagedTwo.Body.String(),
			"51 audit entries matching this view",
			`value="paging.entry"`,
			`aria-label="Pagination"`,
			`href="/admin/audit?action=paging.entry"`,
			`&#34;index&#34;: 1`,
		)

		tooBig := admin.get("/admin/audit?page=9223372036854775807")
		if tooBig.Code != http.StatusBadRequest {
			t.Fatalf("oversized audit page status = %d, want 400", tooBig.Code)
		}
		mustContainAll(t, tooBig.Body.String(), "Invalid request")

		// The link to the actor's user detail is usable.
		userIDPath := "/admin/users/" + adminID
		if rec := admin.get(userIDPath); rec.Code != http.StatusOK {
			t.Fatalf("audit actor link target status = %d", rec.Code)
		}
	})
}
