package http

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestAdminUserPaginationHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		admin, _ := loginHTTPAdmin(t, fx)
		seedAdminUserPaginationAccounts(t, fx, 205)

		checkPage := func(path string, want ...string) string {
			t.Helper()
			rec := admin.get(path)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, body = %s", path, rec.Code, rec.Body.String())
			}
			mustContainAll(t, rec.Body.String(), want...)
			return rec.Body.String()
		}

		first := checkPage("/admin/users",
			"Showing 1–50 of 206 users", "Page 1 of 5", "http-admin@example.com", "pageduser049</a>",
			`href="/admin/users?page=2" rel="next"`,
		)
		mustContainNone(t, first, "pageduser050</a>", "pageduser205</a>", `rel="prev"`)
		last := checkPage("/admin/users?page=5",
			"Showing 201–206 of 206 users", "Page 5 of 5", "pageduser200</a>", "pageduser205</a>",
			`href="/admin/users?page=4" rel="prev"`,
		)
		mustContainNone(t, last, "pageduser199</a>", `rel="next"`)

		const query = "q=%2BFILTER"
		filteredFirst := checkPage("/admin/users?"+query,
			"Showing 1–50 of 205 users", "pageduser001</a>", "pageduser050</a>",
			`value="+FILTER"`, `href="/admin/users?page=2&amp;`+query+`" rel="next"`,
		)
		mustContainNone(t, filteredFirst, "http-admin@example.com", "pageduser051</a>", "pageduser205</a>")
		filteredSecond := checkPage("/admin/users?page=2&"+query,
			"Showing 51–100 of 205 users", "pageduser051</a>", "pageduser100</a>",
			`href="/admin/users?`+query+`" rel="prev"`, `href="/admin/users?page=3&amp;`+query+`" rel="next"`,
		)
		mustContainNone(t, filteredSecond, "pageduser050</a>", "pageduser101</a>")
		filteredLast := checkPage("/admin/users?page=5&"+query,
			"Showing 201–205 of 205 users", "Page 5 of 5", "pageduser201</a>", "pageduser205</a>",
			`value="+FILTER"`, `href="/admin/users?page=4&amp;`+query+`" rel="prev"`,
		)
		mustContainNone(t, filteredLast, "pageduser200</a>", `rel="next"`)

		checkPage("/admin/users?q=pageduser205", "Showing 1 of 1 user", "pageduser205</a>")
		for _, path := range []string{
			"/admin/users?page=6",
			"/admin/users?page=6&" + query,
			"/admin/users?page=9223372036854775807",
		} {
			if rec := admin.get(path); rec.Code != http.StatusNotFound {
				t.Fatalf("GET %s status = %d, want 404", path, rec.Code)
			}
		}
	})
}

func seedAdminUserPaginationAccounts(t *testing.T, fx *accountFixture, count int) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)
	var err error
	if db := fx.harness.DB.SQLite; db != nil {
		_, err = db.ExecContext(ctx, `
			WITH RECURSIVE accounts(n) AS (
				VALUES(1) UNION ALL SELECT n + 1 FROM accounts WHERE n < ?
			)
			INSERT INTO users (id, username, email, password_hash, role, created_at, updated_at)
			SELECT printf('00000000-0000-4000-8000-%012d', n), printf('pageduser%03d', n),
				printf('fixture+filter%03d@example.com', n), 'fixture', 'user', ?, ?
			FROM accounts`, count, now, now)
	} else {
		_, err = fx.harness.DB.Postgres.Exec(ctx, `
			INSERT INTO users (username, email, password_hash, role)
			SELECT 'pageduser' || lpad(n::text, 3, '0'),
				'fixture+filter' || lpad(n::text, 3, '0') || '@example.com', 'fixture', 'user'
			FROM generate_series(1, $1::integer) AS accounts(n)`, count)
	}
	if err != nil {
		t.Fatalf("seed pagination accounts: %v", err)
	}
}
