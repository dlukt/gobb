package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/admin"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func TestAdminUserHTTPFlow(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		admin, _ := loginHTTPAdmin(t, fx)
		target := fx.registerUser(t, "target-admin@example.com", "targetadmin", "TestPassword123!", true)
		fx.registerUser(t, "second-admin@example.com", "secondadmin", "TestPassword123!", true)
		targetID := string(target.User.ID)
		targetPath := "/admin/users/" + targetID

		guest := newAccountClient(fx)
		if rec := guest.get("/admin/users"); rec.Code != http.StatusForbidden {
			t.Fatalf("guest GET /admin/users status = %d, want 403", rec.Code)
		}
		if rec := guest.postForm("/admin/users/"+targetID+"/username", url.Values{"username": {"nope"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("guest POST username status = %d, want 403", rec.Code)
		}
		memberClient := loginAccountClient(t, fx, "target-admin@example.com", "TestPassword123!")
		if rec := memberClient.get("/admin/users/" + targetID); rec.Code != http.StatusForbidden {
			t.Fatalf("member GET user detail status = %d, want 403", rec.Code)
		}

		rec := admin.get("/admin/users")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /admin/users status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("users Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, rec)
		mustContainAll(t, rec.Body.String(),
			`id="user-search-form"`,
			`name="q"`,
			"targetadmin",
			"target-admin@example.com",
			"secondadmin",
			`href="`+targetPath+`"`,
		)
		rec = admin.get("/admin/users?q=targetadmin")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /admin/users?q status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "targetadmin", "target-admin@example.com")
		mustContainNone(t, rec.Body.String(), "secondadmin")
		rec = admin.get("/admin/users?q=no-such-user")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /admin/users search miss status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "No users found.")

		if rec := admin.get("/admin/users/not-a-uuid"); rec.Code != http.StatusNotFound {
			t.Fatalf("GET malformed user detail status = %d, want 404", rec.Code)
		}
		if rec := admin.get("/admin/users/00000000-0000-0000-0000-000000000000"); rec.Code != http.StatusNotFound {
			t.Fatalf("GET missing user detail status = %d, want 404", rec.Code)
		}

		rec = admin.get(targetPath)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET user detail status = %d, body = %s", rec.Code, rec.Body.String())
		}
		assertDocumentNonce(t, rec)
		mustContainAll(t, rec.Body.String(),
			"User: targetadmin",
			"target-admin@example.com",
			`id="update-username-form"`,
			`action="`+targetPath+`/username"`,
			`id="update-role-form"`,
			`action="`+targetPath+`/role"`,
			`id="revoke-sessions-form"`,
			`action="`+targetPath+`/sessions/revoke"`,
			`id="add-group-form"`,
			`action="`+targetPath+`/groups"`,
			"Registered",
			`id="ban-user-form"`,
			`action="`+targetPath+`/ban"`,
			"View public profile",
		)

		// CSRF rejection and username validation/update.
		if rec := admin.postFormWithoutToken(targetPath+"/username", url.Values{"username": {"renamed"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("username update without CSRF status = %d, want 403", rec.Code)
		}
		rec = admin.postForm(targetPath+"/username", url.Values{"username": {"targetrenamed"}})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != targetPath {
			t.Fatalf("username update status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
		}
		account, err := fx.store.GetAdminUserByID(ctx, targetID)
		if err != nil || account.Username != "targetrenamed" {
			t.Fatalf("username after update = %+v, %v", account, err)
		}
		rec = admin.get(targetPath)
		mustContainAll(t, rec.Body.String(), "Username updated.", "targetrenamed")
		rec = admin.postForm(targetPath+"/username", url.Values{"username": {"secondadmin"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("duplicate username status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "That username is already taken.", `value="secondadmin"`)
		rec = admin.postForm(targetPath+"/username", url.Values{"username": {"x"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid username status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Usernames must be 3")
		if rec := admin.postForm("/admin/users/00000000-0000-0000-0000-000000000000/username", url.Values{"username": {"validname"}}); rec.Code != http.StatusNotFound {
			t.Fatalf("update missing username status = %d, want 404", rec.Code)
		}

		// Role updates synchronize the auth role and Administrators membership.
		rec = admin.postForm(targetPath+"/role", url.Values{"role": {"admin"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("promote role status = %d body = %s", rec.Code, rec.Body.String())
		}
		state, err := fx.store.GetUserAuthState(ctx, targetID)
		if err != nil || state.Role != string(core.RoleAdmin) {
			t.Fatalf("role after promote = %+v, %v", state, err)
		}
		admins, err := fx.store.GetGroupBySlug(ctx, "administrators")
		if err != nil {
			t.Fatal(err)
		}
		if member, err := fx.store.HasUserGroup(ctx, targetID, admins.ID); err != nil || !member {
			t.Fatalf("administrators membership after promote = %t, %v", member, err)
		}
		rec = admin.get(targetPath)
		mustContainAll(t, rec.Body.String(), "Role updated.", "Administrator")
		rec = admin.postForm(targetPath+"/role", url.Values{"role": {"bogus"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid role status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Choose a valid role.")
		rec = admin.postForm(targetPath+"/role", url.Values{"role": {"user"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("demote role status = %d body = %s", rec.Code, rec.Body.String())
		}
		state, err = fx.store.GetUserAuthState(ctx, targetID)
		if err != nil || state.Role != string(core.RoleUser) {
			t.Fatalf("role after demote = %+v, %v", state, err)
		}
		if member, err := fx.store.HasUserGroup(ctx, targetID, admins.ID); err != nil || member {
			t.Fatalf("administrators membership after demote = %t, %v", member, err)
		}

		// Session revocation invalidates the target's existing session.
		targetClient := loginAccountClient(t, fx, "target-admin@example.com", "TestPassword123!")
		if rec := targetClient.get("/"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `action="/logout"`) {
			t.Fatalf("target session before revocation status = %d", rec.Code)
		}
		rec = admin.postForm(targetPath+"/sessions/revoke", nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != targetPath {
			t.Fatalf("revoke sessions status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
		}
		rec = targetClient.get("/")
		if rec.Code != http.StatusOK {
			t.Fatalf("target after revoke status = %d", rec.Code)
		}
		mustContainNone(t, rec.Body.String(), `action="/logout"`)
		mustContainAll(t, rec.Body.String(), `href="/login"`)
		rec = admin.get(targetPath)
		mustContainAll(t, rec.Body.String(), "Sessions revoked.")

		// Group assignment add/remove and Administrators role synchronization.
		custom, err := fx.store.CreateGroup(ctx, store.Group{Name: "Helpers", Slug: "helpers"})
		if err != nil {
			t.Fatal(err)
		}
		rec = admin.postForm(targetPath+"/groups", url.Values{"group_id": {strconv.FormatInt(custom.ID, 10)}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("add group status = %d body = %s", rec.Code, rec.Body.String())
		}
		if member, err := fx.store.HasUserGroup(ctx, targetID, custom.ID); err != nil || !member {
			t.Fatalf("custom membership after HTTP add = %t, %v", member, err)
		}
		removePath := targetPath + "/groups/" + strconv.FormatInt(custom.ID, 10) + "/remove"
		rec = admin.get(targetPath)
		mustContainAll(t, rec.Body.String(), "Group membership added.", "Helpers", `action="`+removePath+`"`)
		if rec := admin.postForm(targetPath+"/groups", url.Values{"group_id": {"abc"}}); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid group id status = %d, want 400", rec.Code)
		}
		rec = admin.postForm(targetPath+"/groups", url.Values{"group_id": {"999999"}})
		if rec.Code != http.StatusNotFound {
			t.Fatalf("missing group add status = %d, want 404", rec.Code)
		}
		if rec := admin.postForm(removePath, nil); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != targetPath {
			t.Fatalf("remove group status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
		}
		if member, err := fx.store.HasUserGroup(ctx, targetID, custom.ID); err != nil || member {
			t.Fatalf("custom membership after HTTP remove = %t, %v", member, err)
		}
		if rec := admin.postForm(removePath, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("remove missing group membership status = %d, want 404", rec.Code)
		}
		rec = admin.postForm(targetPath+"/groups", url.Values{"group_id": {strconv.FormatInt(admins.ID, 10)}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("add administrators membership status = %d body = %s", rec.Code, rec.Body.String())
		}
		state, err = fx.store.GetUserAuthState(ctx, targetID)
		if err != nil || state.Role != string(core.RoleAdmin) {
			t.Fatalf("role after HTTP admin group add = %+v, %v", state, err)
		}
		if rec := admin.postForm(targetPath+"/groups/"+strconv.FormatInt(admins.ID, 10)+"/remove", nil); rec.Code != http.StatusSeeOther {
			t.Fatalf("remove administrators membership status = %d body = %s", rec.Code, rec.Body.String())
		}
		state, err = fx.store.GetUserAuthState(ctx, targetID)
		if err != nil || state.Role != string(core.RoleUser) {
			t.Fatalf("role after HTTP admin group remove = %+v, %v", state, err)
		}

		// Ban from the user detail page.
		rec = admin.postForm(targetPath+"/ban", url.Values{"reason": {"Rule break"}})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != targetPath {
			t.Fatalf("ban user status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
		}
		active, err := fx.store.HasActiveBan(ctx, store.BanCheck{UserID: targetID}, time.Now().UTC())
		if err != nil || !active {
			t.Fatalf("user active ban after HTTP ban = %t, %v", active, err)
		}
		rec = admin.get(targetPath)
		mustContainAll(t, rec.Body.String(), "User banned.")
	})
}

func TestAdminRankHTTPFlow(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		admin, _ := loginHTTPAdmin(t, fx)
		guest := newAccountClient(fx)

		if rec := guest.get("/admin/ranks"); rec.Code != http.StatusForbidden {
			t.Fatalf("guest GET /admin/ranks status = %d, want 403", rec.Code)
		}
		if rec := guest.postForm("/admin/ranks", url.Values{"title": {"Guest"}, "min_posts": {"0"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("guest POST /admin/ranks status = %d, want 403", rec.Code)
		}
		if rec := admin.postFormWithoutToken("/admin/ranks", url.Values{"title": {"No CSRF"}, "min_posts": {"0"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("rank create without CSRF status = %d, want 403", rec.Code)
		}

		rec := admin.get("/admin/ranks")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /admin/ranks status = %d, body = %s", rec.Code, rec.Body.String())
		}
		assertDocumentNonce(t, rec)
		mustContainAll(t, rec.Body.String(),
			"Ranks",
			`id="create-rank-form"`,
			`action="/admin/ranks"`,
			`name="title"`,
			`name="min_posts"`,
			"New Member",
			"Junior Member",
			"Member",
			"Senior Member",
			"Veteran",
			"Legend",
		)

		rec = admin.postForm("/admin/ranks", url.Values{"title": {"Trusted <Contributor>"}, "min_posts": {"50"}})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/ranks" {
			t.Fatalf("rank create status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
		}
		ranks, err := fx.store.ListRanks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var created store.Rank
		for _, rank := range ranks {
			if rank.Title == "Trusted <Contributor>" {
				created = rank
			}
		}
		if created.ID == 0 || created.MinPosts != 50 {
			t.Fatalf("created rank = %+v", created)
		}
		rec = admin.get("/admin/ranks")
		mustContainAll(t, rec.Body.String(), "Rank created.", "Trusted &lt;Contributor&gt;")
		mustContainNone(t, rec.Body.String(), "Trusted <Contributor>")

		rec = admin.postForm("/admin/ranks", url.Values{"title": {""}, "min_posts": {"0"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("blank rank create status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Enter a rank title.")
		rec = admin.postForm("/admin/ranks", url.Values{"title": {"Bad"}, "min_posts": {"abc"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("non-numeric rank min_posts status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Enter a whole number of posts.")
		rec = admin.postForm("/admin/ranks", url.Values{"title": {"Bad"}, "min_posts": {"-1"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("negative rank min_posts status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Minimum posts must be zero or greater.")

		editPath := "/admin/ranks/" + strconv.FormatInt(created.ID, 10) + "/edit"
		rec = admin.get(editPath)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET rank edit status = %d, body = %s", rec.Code, rec.Body.String())
		}
		mustContainAll(t, rec.Body.String(), `id="edit-rank-form"`, "Trusted &lt;Contributor&gt;", "Save rank")
		if rec := admin.get("/admin/ranks/999999/edit"); rec.Code != http.StatusNotFound {
			t.Fatalf("GET missing rank edit status = %d, want 404", rec.Code)
		}
		rec = admin.postForm("/admin/ranks/"+strconv.FormatInt(created.ID, 10), url.Values{"title": {"Contributor Plus"}, "min_posts": {"75"}})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/ranks" {
			t.Fatalf("rank update status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
		}
		updated, err := fx.store.GetRankByID(ctx, created.ID)
		if err != nil || updated.Title != "Contributor Plus" || updated.MinPosts != 75 {
			t.Fatalf("updated rank = %+v, %v", updated, err)
		}
		if rec := admin.postForm("/admin/ranks/999999", url.Values{"title": {"Missing"}, "min_posts": {"0"}}); rec.Code != http.StatusNotFound {
			t.Fatalf("update missing rank status = %d, want 404", rec.Code)
		}

		if rec := admin.postForm("/admin/ranks/999999/delete", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("delete missing rank status = %d, want 404", rec.Code)
		}
		rec = admin.postForm("/admin/ranks/"+strconv.FormatInt(created.ID, 10)+"/delete", nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/ranks" {
			t.Fatalf("rank delete status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
		}
		if _, err := fx.store.GetRankByID(ctx, created.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("deleted rank lookup error = %v, want ErrNotFound", err)
		}
		rec = admin.get("/admin/ranks")
		mustContainAll(t, rec.Body.String(), "Rank deleted.")
		mustContainNone(t, rec.Body.String(), "Contributor Plus")
	})
}

func TestRankTitlesUseConfiguredRanks(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		board := testboard.New(t, fx.harness)
		if _, err := fx.store.EnsureUserProfile(ctx, board.Users["alice"].ID); err != nil {
			t.Fatal(err)
		}
		setProfileCounts(t, fx, board.Users["alice"].ID, 130, 0)
		admin := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)
		ranks, err := fx.store.ListRanks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var memberRank store.Rank
		for _, rank := range ranks {
			if rank.Title == "Member" {
				memberRank = rank
			}
		}
		if memberRank.ID == 0 {
			t.Fatalf("seeded Member rank missing: %+v", ranks)
		}
		rec := admin.postForm("/admin/ranks/"+strconv.FormatInt(memberRank.ID, 10), url.Values{
			"title": {"Pro Member"}, "min_posts": {"100"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("update Member rank status = %d body = %s", rec.Code, rec.Body.String())
		}
		aliceProfile := "/u/" + board.Users["alice"].ID + "-alice"
		guest := newAccountClient(fx)
		rec = guest.get(aliceProfile)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET alice profile status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Pro Member")
		rec = guest.get(topicHref(board.Topics["recent"]))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET topic status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Pro Member")
		mustContainNone(t, rec.Body.String(), "Junior Member")
	})
}

func TestLastUsableAdministratorHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := t.Context()
		client, adminID := loginHTTPAdmin(t, fx)
		group, err := fx.store.GetGroupBySlug(ctx, admin.AdministratorsGroupSlug)
		if err != nil {
			t.Fatal(err)
		}
		if err := fx.store.EnsureUserGroup(ctx, adminID, group.ID); err != nil {
			t.Fatal(err)
		}
		groupID := strconv.FormatInt(group.ID, 10)
		userPath := "/admin/users/" + adminID
		for _, tc := range []struct {
			name   string
			path   string
			values url.Values
		}{
			{name: "role", path: userPath + "/role", values: url.Values{"role": {"user"}}},
			{name: "user group removal", path: userPath + "/groups/" + groupID + "/remove"},
			{name: "group member removal", path: "/admin/groups/" + groupID + "/members/" + adminID + "/remove"},
			{name: "ban from user detail", path: userPath + "/ban"},
			{name: "user ban", path: "/admin/bans", values: url.Values{"user": {adminID}}},
			{name: "email ban", path: "/admin/bans", values: url.Values{"email": {"HTTP-ADMIN@example.com"}}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				rec := client.postForm(tc.path, tc.values)
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("POST %s status = %d, want 400", tc.path, rec.Code)
				}
				mustContainAll(t, rec.Body.String(), "This change would leave the board without a usable administrator.")
				if rec := client.get("/admin"); rec.Code != http.StatusOK {
					t.Fatalf("GET /admin status = %d after rejected change, want 200", rec.Code)
				}
			})
		}
		if member, err := fx.store.HasUserGroup(ctx, adminID, group.ID); err != nil || !member {
			t.Fatalf("administrator group membership = %v, %v, want retained", member, err)
		}
		if bans, err := fx.store.ListBans(ctx); err != nil || len(bans) != 0 {
			t.Fatalf("bans = %v, %v, want none", bans, err)
		}
	})
}

func TestAdminBanHTTPFlow(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		admin, adminID := loginHTTPAdmin(t, fx)
		target := fx.registerUser(t, "ban-target@example.com", "bantarget", "TestPassword123!", true)
		targetID := string(target.User.ID)
		targetClient := loginAccountClient(t, fx, "ban-target@example.com", "TestPassword123!")

		guest := newAccountClient(fx)
		if rec := guest.get("/admin/bans"); rec.Code != http.StatusForbidden {
			t.Fatalf("guest GET /admin/bans status = %d, want 403", rec.Code)
		}
		if rec := guest.postForm("/admin/bans", url.Values{"user": {"bantarget"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("guest POST /admin/bans status = %d, want 403", rec.Code)
		}

		rec := admin.get("/admin/bans")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /admin/bans status = %d, body = %s", rec.Code, rec.Body.String())
		}
		assertDocumentNonce(t, rec)
		mustContainAll(t, rec.Body.String(),
			"Bans",
			`id="create-ban-form"`,
			`action="/admin/bans"`,
			`name="user"`,
			`name="email"`,
			`name="ip"`,
			`name="reason"`,
			`name="expires_at"`,
			"New ban",
		)
		if rec := admin.postFormWithoutToken("/admin/bans", url.Values{"user": {"bantarget"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("ban create without CSRF status = %d, want 403", rec.Code)
		}

		// Validation failures render field errors without creating bans.
		for _, tc := range []struct {
			values url.Values
			want   string
		}{
			{url.Values{}, "Enter a user, email address, or IP address to ban."},
			{url.Values{"user": {"no-such-user"}}, "User not found."},
			{url.Values{"email": {"not-an-email"}}, "Enter a valid email address."},
			{url.Values{"ip": {"not-an-ip"}}, "Enter a valid IP address."},
			{url.Values{"user": {"bantarget"}, "expires_at": {"not-a-date"}}, "Enter a valid expiry date"},
			{url.Values{"user": {"bantarget"}, "expires_at": {"2020-01-02T15:04"}}, "Expiry must be in the future."},
		} {
			rec = admin.postForm("/admin/bans", tc.values)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("invalid ban %v status = %d, want 400 body = %s", tc.values, rec.Code, rec.Body.String())
			}
			mustContainAll(t, rec.Body.String(), tc.want)
		}
		if bans, err := fx.store.ListBans(ctx); err != nil || len(bans) != 0 {
			t.Fatalf("bans after rejected forms = %+v, %v", bans, err)
		}

		// Create a user ban with expiry through the HTTP form.
		rec = admin.postForm("/admin/bans", url.Values{
			"user":       {"bantarget"},
			"reason":     {"Spam and abuse"},
			"expires_at": {"2035-01-02T15:04"},
		})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/bans" {
			t.Fatalf("create user ban status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
		}
		bans, err := fx.store.ListBans(ctx)
		if err != nil || len(bans) != 1 {
			t.Fatalf("bans after create = %+v, %v", bans, err)
		}
		userBan := bans[0]
		if userBan.UserID == nil || *userBan.UserID != targetID || userBan.Reason != "Spam and abuse" ||
			userBan.ExpiresAt == nil || !userBan.ExpiresAt.Equal(time.Date(2035, 1, 2, 15, 4, 0, 0, time.UTC)) {
			t.Fatalf("created user ban = %+v", userBan)
		}
		rec = admin.get("/admin/bans")
		mustContainAll(t, rec.Body.String(),
			"Ban created.",
			"@bantarget",
			"Spam and abuse",
			"Active",
			"Revoke",
			`action="/admin/bans/`+strconv.FormatInt(userBan.ID, 10)+`/revoke"`,
		)

		// The target's existing session and new logins are blocked.
		rec = targetClient.get("/")
		if rec.Code != http.StatusOK {
			t.Fatalf("banned target session status = %d", rec.Code)
		}
		mustContainNone(t, rec.Body.String(), `action="/logout"`)
		bannedLogin := newAccountClient(fx)
		bannedLogin.ensureCSRF()
		rec = bannedLogin.postForm("/login", url.Values{
			"email": {"ban-target@example.com"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("banned login status = %d, want 403 body = %s", rec.Code, rec.Body.String())
		}
		mustContainAll(t, rec.Body.String(), "Sign-in is unavailable for this account or network.")
		if bannedLogin.sessionToken() != "" {
			t.Fatal("banned login set a session cookie")
		}
		fx.limiter.reset()

		// Unban restores login and records a revoked status.
		rec = admin.postForm("/admin/bans/"+strconv.FormatInt(userBan.ID, 10)+"/revoke", nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/bans" {
			t.Fatalf("revoke ban status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
		}
		if active, err := fx.store.HasActiveBan(ctx, store.BanCheck{UserID: targetID}, time.Now().UTC()); err != nil || active {
			t.Fatalf("revoked ban active = %t, %v", active, err)
		}
		rec = admin.get("/admin/bans")
		mustContainAll(t, rec.Body.String(), "Ban revoked.", "@bantarget", "Revoked")
		if rec := admin.postForm("/admin/bans/"+strconv.FormatInt(userBan.ID, 10)+"/revoke", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("second revoke ban status = %d, want 404", rec.Code)
		}
		rec = targetClient.postForm("/login", url.Values{
			"email": {"ban-target@example.com"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("login after unban status = %d body = %s", rec.Code, rec.Body.String())
		}
		fx.limiter.reset()

		// Email bans normalize case, revoke matching sessions, and block login.
		emailTarget := fx.registerUser(t, "emailban@example.com", "emailban", "TestPassword123!", true)
		emailClient := loginAccountClient(t, fx, "emailban@example.com", "TestPassword123!")
		rec = admin.postForm("/admin/bans", url.Values{"email": {"EMAILBAN@EXAMPLE.COM"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("create email ban status = %d body = %s", rec.Code, rec.Body.String())
		}
		bans, err = fx.store.ListBans(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var emailBan store.Ban
		for _, ban := range bans {
			if ban.Email != nil && *ban.Email == "emailban@example.com" {
				emailBan = ban
			}
		}
		if emailBan.ID == 0 {
			t.Fatalf("email ban not recorded: %+v", bans)
		}
		_ = emailTarget
		rec = emailClient.get("/")
		mustContainNone(t, rec.Body.String(), `action="/logout"`)
		blockedEmail := newAccountClient(fx)
		blockedEmail.ensureCSRF()
		rec = blockedEmail.postForm("/login", url.Values{
			"email": {"emailban@example.com"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("email-banned login status = %d, want 403", rec.Code)
		}

		// IP bans block login and session use from that address only.
		ipTarget := fx.registerUser(t, "ipban@example.com", "ipban", "TestPassword123!", false)
		_ = ipTarget
		bannedIP := "203.0.113.50"
		rec = admin.postForm("/admin/bans", url.Values{"ip": {bannedIP}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("create ip ban status = %d body = %s", rec.Code, rec.Body.String())
		}
		ipClient := newAccountClient(fx)
		ipClient.remoteAddr = bannedIP + ":40000"
		ipClient.ensureCSRF()
		rec = ipClient.postForm("/login", url.Values{
			"email": {"ipban@example.com"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("ip-banned login status = %d, want 403 body = %s", rec.Code, rec.Body.String())
		}
		// A session created from a not-yet-banned IP is rejected once that IP is
		// banned.
		sessionIP := "203.0.113.60"
		sessionClient := newAccountClient(fx)
		sessionClient.remoteAddr = sessionIP + ":40000"
		sessionClient.ensureCSRF()
		rec = sessionClient.postForm("/login", url.Values{
			"email": {"ipban@example.com"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("login before IP ban status = %d body = %s", rec.Code, rec.Body.String())
		}
		if rec = admin.postForm("/admin/bans", url.Values{"ip": {sessionIP}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("create session IP ban status = %d body = %s", rec.Code, rec.Body.String())
		}
		rec = sessionClient.get("/")
		if rec.Code != http.StatusOK {
			t.Fatalf("session from banned IP status = %d", rec.Code)
		}
		mustContainNone(t, rec.Body.String(), `action="/logout"`)
		// Another IP can still use the account.
		otherClient := loginAccountClient(t, fx, "ipban@example.com", "TestPassword123!")
		if rec := otherClient.get("/"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `action="/logout"`) {
			t.Fatalf("login from unbanned IP failed: status %d", rec.Code)
		}
		fx.limiter.reset()

		// Expired bans are inactive for login enforcement.
		fx.registerUser(t, "expiredban@example.com", "expiredban", "TestPassword123!", true)
		expiredEmail := "expiredban@example.com"
		expiredAt := time.Now().UTC().Add(-time.Hour)
		if _, err := fx.store.CreateBan(ctx, store.Ban{
			Email:     &expiredEmail,
			ExpiresAt: &expiredAt,
			CreatedBy: adminID,
			CreatedAt: time.Now().UTC().Add(-2 * time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		expiredClient := loginAccountClient(t, fx, "expiredban@example.com", "TestPassword123!")
		if rec := expiredClient.get("/"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `action="/logout"`) {
			t.Fatalf("expired ban blocked login")
		}
		rec = admin.get("/admin/bans")
		mustContainAll(t, rec.Body.String(), "Expired")
	})
}

func TestSiteWideBansRequireAdministrator(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		grantHTTPModerator(t, wf, "bob", wf.board.Forums["general"])
		moderator := loginAccountClient(t, fx, "bob@example.com", testboard.TestPassword)
		administrator := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)
		administratorID := wf.board.Users["admin"].ID

		if rec := moderator.get("/mod/reports"); rec.Code != http.StatusOK {
			t.Fatalf("forum moderator GET /mod/reports status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if rec := moderator.get("/admin/bans"); rec.Code != http.StatusForbidden {
			t.Fatalf("forum moderator GET /admin/bans status = %d, want 403", rec.Code)
		}
		if rec := moderator.postForm("/admin/users/"+wf.aliceID+"/ban", url.Values{"reason": {"Spam"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("forum moderator profile ban status = %d, body = %s", rec.Code, rec.Body.String())
		} else {
			mustContainAll(t, rec.Body.String(), "Administrator access required")
		}

		for i, tc := range []struct {
			field string
			value string
		}{
			{field: "user", value: wf.aliceID},
			{field: "email", value: "spam@example.com"},
			{field: "ip", value: "203.0.113.11"},
		} {
			t.Run(tc.field, func(t *testing.T) {
				form := url.Values{tc.field: {tc.value}}
				if rec := moderator.postForm("/admin/bans", form); rec.Code != http.StatusForbidden {
					t.Fatalf("forum moderator create ban status = %d, body = %s", rec.Code, rec.Body.String())
				} else {
					mustContainAll(t, rec.Body.String(), "Administrator access required")
				}
				if bans, err := fx.store.ListBans(ctx); err != nil || len(bans) != i {
					t.Fatalf("bans after denied creation = %+v, %v; want %d", bans, err, i)
				}
				if rec := administrator.postForm("/admin/bans", form); rec.Code != http.StatusSeeOther {
					t.Fatalf("administrator create ban status = %d, body = %s", rec.Code, rec.Body.String())
				}
				bans, err := fx.store.ListBans(ctx)
				if err != nil || len(bans) != i+1 || bans[0].CreatedBy != administratorID || bans[0].RevokedAt != nil {
					t.Fatalf("bans after administrator creation = %+v, %v", bans, err)
				}

				banID := bans[0].ID
				revokePath := "/admin/bans/" + strconv.FormatInt(banID, 10) + "/revoke"
				if rec := moderator.postForm(revokePath, nil); rec.Code != http.StatusForbidden {
					t.Fatalf("forum moderator revoke ban status = %d, body = %s", rec.Code, rec.Body.String())
				} else {
					mustContainAll(t, rec.Body.String(), "Administrator access required")
				}
				if ban, err := fx.store.GetBanByID(ctx, banID); err != nil || ban.RevokedAt != nil {
					t.Fatalf("ban after denied revocation = %+v, %v", ban, err)
				}
				if rec := administrator.postForm(revokePath, nil); rec.Code != http.StatusSeeOther {
					t.Fatalf("administrator revoke ban status = %d, body = %s", rec.Code, rec.Body.String())
				}
				if ban, err := fx.store.GetBanByID(ctx, banID); err != nil || ban.RevokedAt == nil || ban.RevokedBy == nil || *ban.RevokedBy != administratorID {
					t.Fatalf("ban after administrator revocation = %+v, %v", ban, err)
				}
			})
		}
	})
}

func newTrustedProxyClient(t *testing.T, fx *accountFixture, trusted []netip.Prefix) *accountClient {
	t.Helper()
	secret := []byte("0123456789abcdef0123456789abcdef")
	adapter, err := appauth.NewAdapter(appauth.AdapterConfig{
		Service:        fx.harness.Auth,
		BaseURL:        testBaseURL,
		AppSecret:      secret,
		TrustedProxies: trusted,
		Hooks: appauth.Hooks{
			IsBanned: func(ctx context.Context, user core.UserPublic, clientIP string) (bool, error) {
				return fx.store.HasActiveBan(ctx, store.BanCheck{
					UserID: string(user.ID),
					Email:  user.Email,
					IP:     clientIP,
				}, time.Now().UTC())
			},
			RequireEmailVerification: func(ctx context.Context) (bool, error) {
				raw, err := fx.store.GetSetting(ctx, "verification.require_email")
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
		t.Fatalf("NewAdapter trusted: %v", err)
	}
	handler, err := NewHandler(Config{
		BaseURL:        testBaseURL,
		Auth:           adapter,
		Store:          fx.store,
		AppSecret:      secret,
		TrustedProxies: trusted,
		Logger:         discardTestLogger(),
		RateLimiter:    fx.limiter,
	})
	if err != nil {
		t.Fatalf("NewHandler trusted: %v", err)
	}
	return &accountClient{
		t:              t,
		handler:        handler,
		baseURL:        testBaseURL,
		csrfCookieName: adapter.CSRFCookieName(),
		sessionName:    adapter.SessionCookieName(),
		cookies:        make(map[string]*http.Cookie),
	}
}

func TestTrustedProxyBanEnforcement(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		admin, _ := loginHTTPAdmin(t, fx)
		fx.registerUser(t, "proxyban@example.com", "proxyban", "TestPassword123!", true)
		rec := admin.postForm("/admin/bans", url.Values{"ip": {"198.51.100.23"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("create proxy IP ban status = %d body = %s", rec.Code, rec.Body.String())
		}

		// Untrusted peers cannot spoof the banned IP via forwarding headers.
		untrusted := newAccountClient(fx)
		untrusted.remoteAddr = "192.0.2.1:1234"
		untrusted.extraHeaders = map[string]string{"X-Forwarded-For": "198.51.100.23"}
		untrusted.ensureCSRF()
		rec = untrusted.postForm("/login", url.Values{
			"email": {"proxyban@example.com"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("untrusted spoofed-header login status = %d body = %s", rec.Code, rec.Body.String())
		}
		fx.limiter.reset()

		trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
		blocked := newTrustedProxyClient(t, fx, trusted)
		blocked.remoteAddr = "10.0.0.5:1234"
		blocked.extraHeaders = map[string]string{"X-Forwarded-For": "198.51.100.23"}
		blocked.ensureCSRF()
		rec = blocked.postForm("/login", url.Values{
			"email": {"proxyban@example.com"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("trusted proxy banned-forwarded-IP login status = %d body = %s", rec.Code, rec.Body.String())
		}

		// A session created through the trusted proxy works for a clean client
		// IP but is rejected once the forwarded client IP is banned.
		clean := newTrustedProxyClient(t, fx, trusted)
		clean.remoteAddr = "10.0.0.6:1234"
		clean.extraHeaders = map[string]string{"X-Forwarded-For": "198.51.100.24"}
		clean.ensureCSRF()
		rec = clean.postForm("/login", url.Values{
			"email": {"proxyban@example.com"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("trusted proxy clean login status = %d body = %s", rec.Code, rec.Body.String())
		}
		fx.limiter.reset()
		rec = clean.get("/")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `action="/logout"`) {
			t.Fatalf("clean trusted-proxy session not authenticated: %d %s", rec.Code, rec.Body.String())
		}
		clean.extraHeaders = map[string]string{"X-Forwarded-For": "198.51.100.23"}
		rec = clean.get("/")
		if rec.Code != http.StatusOK {
			t.Fatalf("banned trusted-proxy session status = %d", rec.Code)
		}
		mustContainNone(t, rec.Body.String(), `action="/logout"`)
	})
}

func TestTrustedProxyRateLimitSubject(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		badLogin := url.Values{"email": {""}, "password": {""}}

		trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
		proxied := newTrustedProxyClient(t, fx, trusted)
		proxied.remoteAddr = "10.0.0.5:1234"
		proxied.extraHeaders = map[string]string{"X-Forwarded-For": "203.0.113.50"}
		proxied.ensureCSRF()
		fx.limiter.reset()
		rec := proxied.postForm("/login", badLogin)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("trusted proxy login status = %d, want 400", rec.Code)
		}
		if call := fx.limiter.lastCall(); call.key != "login:ip:203.0.113.50" {
			t.Fatalf("trusted proxy rate-limit key = %q, want login:ip:203.0.113.50", call.key)
		}

		// Untrusted peers cannot spoof a separate rate-limit bucket.
		untrusted := newAccountClient(fx)
		untrusted.remoteAddr = "192.0.2.44:1234"
		untrusted.extraHeaders = map[string]string{"X-Forwarded-For": "203.0.113.50"}
		untrusted.ensureCSRF()
		fx.limiter.reset()
		rec = untrusted.postForm("/login", badLogin)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("untrusted login status = %d, want 400", rec.Code)
		}
		if call := fx.limiter.lastCall(); call.key != "login:ip:192.0.2.44" {
			t.Fatalf("untrusted peer rate-limit key = %q, want login:ip:192.0.2.44", call.key)
		}
	})
}

func TestBanBlocksPostingHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		board := testboard.New(t, fx.harness)
		admin := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)
		alice := loginAccountClient(t, fx, "alice@example.com", testboard.TestPassword)
		general := board.Forums["general"]
		topicsBefore := general.TopicCount

		rec := admin.postForm("/admin/bans", url.Values{"user": {"alice"}, "reason": {"Posting block"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("create alice ban status = %d body = %s", rec.Code, rec.Body.String())
		}
		rec = alice.postForm("/f/"+strconv.FormatInt(general.ID, 10)+"/topics", url.Values{
			"title": {"Banned topic attempt"}, "body": {"Should not be created"},
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("banned session create topic status = %d, want 403 body = %s", rec.Code, rec.Body.String())
		}
		if alice.sessionToken() != "" {
			t.Fatal("banned session cookie was not cleared")
		}
		updated, err := fx.store.GetForumByID(ctx, general.ID)
		if err != nil {
			t.Fatal(err)
		}
		if updated.TopicCount != topicsBefore {
			t.Fatalf("banned topic attempt changed topic count from %d to %d", topicsBefore, updated.TopicCount)
		}
		if _, err := fx.store.GetTopicBySlug(ctx, general.ID, "banned-topic-attempt"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("banned topic lookup error = %v, want ErrNotFound", err)
		}
	})
}

type loginGateSignalStore struct {
	store.Store
	once    sync.Once
	reached chan struct{}
	proceed chan struct{}
}

func (s *loginGateSignalStore) WithTx(ctx context.Context, fn func(tx store.Store) error) error {
	s.once.Do(func() {
		close(s.reached)
		<-s.proceed
	})
	return s.Store.WithTx(ctx, fn)
}

func TestLoginAndBanCreationRace(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		_, adminID := loginHTTPAdmin(t, fx)
		fx.registerUser(t, "race-target@example.com", "racetarget", "TestPassword123!", true)
		targetID := fx.userIDByUsername(t, "racetarget")

		wrapped := &loginGateSignalStore{
			Store:   fx.store,
			reached: make(chan struct{}),
			proceed: make(chan struct{}),
		}
		secret := []byte("0123456789abcdef0123456789abcdef")
		handler, err := NewHandler(Config{
			BaseURL:   testBaseURL,
			Auth:      fx.adapter,
			Store:     wrapped,
			AppSecret: secret,
			Logger:    discardTestLogger(),
		})
		if err != nil {
			t.Fatal(err)
		}
		loginClient := &accountClient{
			t:              t,
			handler:        handler,
			baseURL:        testBaseURL,
			csrfCookieName: fx.adapter.CSRFCookieName(),
			sessionName:    fx.adapter.SessionCookieName(),
			cookies:        make(map[string]*http.Cookie),
		}
		loginClient.ensureCSRF()

		loginRec := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			loginRec <- loginClient.postForm("/login", url.Values{
				"email": {"race-target@example.com"}, "password": {"TestPassword123!"},
			})
		}()
		// The auth service has created a session and the handler is paused
		// immediately before its post-login ban revalidation.
		<-wrapped.reached

		adminViewer := &appauth.Viewer{User: &core.UserPublic{
			ID:         core.ID(adminID),
			Username:   "httpadmin",
			Role:       core.RoleAdmin,
			IsVerified: true,
		}}
		bans := admin.NewBanService(fx.store, fx.harness.Auth)
		if _, err := bans.CreateBan(ctx, adminViewer, admin.BanInput{User: "racetarget"}); err != nil {
			t.Fatalf("concurrent ban create: %v", err)
		}
		close(wrapped.proceed)

		rec := <-loginRec
		if rec.Code != http.StatusForbidden {
			t.Fatalf("login racing with ban status = %d, want 403; body = %s", rec.Code, rec.Body.String())
		}
		if loginClient.sessionToken() != "" {
			t.Fatal("rejected race login set a session cookie")
		}
		active, err := fx.store.HasActiveBan(ctx, store.BanCheck{UserID: targetID}, time.Now().UTC())
		if err != nil || !active {
			t.Fatalf("race ban active = %t, %v", active, err)
		}
	})
}
