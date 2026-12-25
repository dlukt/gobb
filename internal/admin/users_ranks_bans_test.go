package admin_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestRankAdminSQLite(t *testing.T) {
	testRankAdmin(t, testdb.NewSQLite(t))
}

func TestRankAdminPostgres(t *testing.T) {
	testRankAdmin(t, testdb.NewPostgres(t))
}

func testRankAdmin(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := newGroupAdminFixture(t, h)
	ranks := admin.NewRankService(fx.st)

	if _, err := ranks.ListRanks(ctx, fx.member); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member ListRanks error = %v, want ErrForbidden", err)
	}
	if _, err := ranks.CreateRank(ctx, fx.member, admin.RankInput{Title: "No", MinPosts: 0}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member CreateRank error = %v, want ErrForbidden", err)
	}
	seeded, err := ranks.ListRanks(ctx, fx.admin)
	if err != nil {
		t.Fatal(err)
	}
	if len(seeded) != 6 {
		t.Fatalf("seeded ranks = %+v, want 6", seeded)
	}

	created, err := ranks.CreateRank(ctx, fx.admin, admin.RankInput{Title: " Contributor ", MinPosts: 50})
	if err != nil {
		t.Fatalf("CreateRank: %v", err)
	}
	if created.ID == 0 || created.Title != "Contributor" || created.MinPosts != 50 {
		t.Fatalf("created rank = %+v", created)
	}
	if _, err := ranks.CreateRank(ctx, fx.admin, admin.RankInput{Title: "", MinPosts: 1}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "title" {
		t.Fatalf("blank rank title error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := ranks.CreateRank(ctx, fx.admin, admin.RankInput{Title: "Bad", MinPosts: -1}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "min_posts" {
		t.Fatalf("negative rank min_posts error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := ranks.CreateRank(ctx, fx.admin, admin.RankInput{Title: strings.Repeat("a", 101), MinPosts: 0}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "title" {
		t.Fatalf("long rank title error = %v (field %q)", err, boardValidationField(err))
	}

	updated, err := ranks.UpdateRank(ctx, fx.admin, created.ID, admin.RankInput{Title: "Contributor Plus", MinPosts: 75})
	if err != nil {
		t.Fatalf("UpdateRank: %v", err)
	}
	if updated.Title != "Contributor Plus" || updated.MinPosts != 75 {
		t.Fatalf("updated rank = %+v", updated)
	}
	if _, err := ranks.UpdateRank(ctx, fx.admin, 999999, admin.RankInput{Title: "Missing", MinPosts: 0}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update missing rank error = %v, want ErrNotFound", err)
	}

	actions := []struct {
		action string
		count  int
	}{
		{admin.ActionRankCreate, 1},
		{admin.ActionRankUpdate, 1},
	}
	for _, tc := range actions {
		rows := loadBoardAuditRows(t, h, tc.action)
		if len(rows) != tc.count {
			t.Fatalf("%s audit rows = %+v, want %d", tc.action, rows, tc.count)
		}
		if rows[0].ActorUserID != fx.adminID || rows[0].TargetType != "rank" || rows[0].TargetID == "" {
			t.Fatalf("%s audit row = %+v", tc.action, rows[0])
		}
	}

	if err := ranks.DeleteRank(ctx, fx.admin, created.ID); err != nil {
		t.Fatalf("DeleteRank: %v", err)
	}
	if err := ranks.DeleteRank(ctx, fx.admin, created.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second DeleteRank error = %v, want ErrNotFound", err)
	}
	deletes := loadBoardAuditRows(t, h, admin.ActionRankDelete)
	if len(deletes) != 1 || deletes[0].TargetID != boardAuditID(created.ID) {
		t.Fatalf("rank delete audit rows = %+v", deletes)
	}
}

func boardAuditID(id int64) string {
	return strconvFormatInt(id)
}

func strconvFormatInt(id int64) string {
	// Keep the test helper dependency-free.
	if id == 0 {
		return "0"
	}
	digits := make([]byte, 0, 20)
	for id > 0 {
		digits = append(digits, byte('0'+id%10))
		id /= 10
	}
	for i, j := 0, len(digits)-1; i < j; i, j = i+1, j-1 {
		digits[i], digits[j] = digits[j], digits[i]
	}
	return string(digits)
}

func TestUserAdminSQLite(t *testing.T) {
	testUserAdmin(t, testdb.NewSQLite(t))
}

func TestUserAdminPostgres(t *testing.T) {
	testUserAdmin(t, testdb.NewPostgres(t))
}

func testUserAdmin(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := newGroupAdminFixture(t, h)
	users := admin.NewUserService(fx.st, h.Auth)
	groups := admin.NewGroupService(fx.st, h.Auth)

	if _, err := users.ListUsers(ctx, fx.member, "", 1); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member ListUsers error = %v, want ErrForbidden", err)
	}
	if _, err := users.GetUser(ctx, fx.member, fx.memberID); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member GetUser error = %v, want ErrForbidden", err)
	}
	if _, err := users.UpdateUsername(ctx, fx.member, fx.memberID, "nope"); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member UpdateUsername error = %v, want ErrForbidden", err)
	}

	accounts, err := users.ListUsers(ctx, fx.admin, "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts.Users) != 3 || accounts.Total != 3 || accounts.First != 1 || accounts.Last != 3 {
		t.Fatalf("ListUsers = %+v, want 3", accounts)
	}
	found, err := users.ListUsers(ctx, fx.admin, strings.ToUpper(fx.memberName), 1)
	if err != nil || found.Total != 1 || len(found.Users) != 1 || found.Users[0].ID != fx.memberID {
		t.Fatalf("ListUsers search username = %+v, %v", found, err)
	}
	found, err = users.ListUsers(ctx, fx.admin, "TARGET@EXAMPLE.COM", 1)
	if err != nil || found.Total != 1 || len(found.Users) != 1 || found.Users[0].ID != fx.memberID {
		t.Fatalf("ListUsers search email = %+v, %v", found, err)
	}

	detail, err := users.GetUser(ctx, fx.admin, fx.memberID)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if detail.User.ID != fx.memberID || detail.User.Username != fx.memberName || detail.User.Email != fx.memberEmail {
		t.Fatalf("GetUser account = %+v", detail.User)
	}
	if len(detail.AllGroups) != len(adminSystemGroups()) {
		t.Fatalf("GetUser AllGroups = %+v", detail.AllGroups)
	}
	foundRegistered := false
	for _, group := range detail.Groups {
		if group.Slug == "registered" {
			foundRegistered = true
		}
	}
	if !foundRegistered {
		t.Fatalf("GetUser groups = %+v, want registered", detail.Groups)
	}

	previousName := fx.memberName
	updated, err := users.UpdateUsername(ctx, fx.admin, fx.memberID, "renamedtarget")
	if err != nil {
		t.Fatalf("UpdateUsername: %v", err)
	}
	if updated.Username != "renamedtarget" {
		t.Fatalf("UpdateUsername returned %+v", updated)
	}
	account, err := fx.st.GetUserAccountByID(ctx, fx.memberID)
	if err != nil || account.Username != "renamedtarget" {
		t.Fatalf("account after username update = %+v, %v", account, err)
	}
	if _, err := users.UpdateUsername(ctx, fx.admin, fx.memberID, fx.second.Username); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "username" {
		t.Fatalf("duplicate username error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := users.UpdateUsername(ctx, fx.admin, fx.memberID, "x"); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "username" {
		t.Fatalf("invalid username error = %v (field %q)", err, boardValidationField(err))
	}
	usernameAudits := loadBoardAuditRows(t, h, admin.ActionUserUsernameUpdate)
	if len(usernameAudits) != 1 {
		t.Fatalf("username audit rows = %+v, want 1", usernameAudits)
	}
	metadata := boardAuditMetadata(t, usernameAudits[0].Metadata)
	if metadata["previous_username"] != previousName || metadata["username"] != "renamedtarget" {
		t.Fatalf("username audit metadata = %+v", metadata)
	}

	// Role changes synchronize Administrators group membership in both directions.
	if err := users.SetRole(ctx, fx.admin, fx.memberID, "admin"); err != nil {
		t.Fatalf("SetRole admin: %v", err)
	}
	state, err := fx.st.GetUserAuthState(ctx, fx.memberID)
	if err != nil || state.Role != string(core.RoleAdmin) {
		t.Fatalf("role state after promote = %+v, %v", state, err)
	}
	admins := fx.groupBySlug(t, "administrators")
	isMember, err := fx.st.HasUserGroup(ctx, fx.memberID, admins.ID)
	if err != nil || !isMember {
		t.Fatalf("admin membership after promote = %t, %v", isMember, err)
	}
	if err := users.SetRole(ctx, fx.admin, fx.memberID, "bogus"); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "role" {
		t.Fatalf("invalid role error = %v (field %q)", err, boardValidationField(err))
	}
	if err := users.SetRole(ctx, fx.admin, fx.memberID, "user"); err != nil {
		t.Fatalf("SetRole user: %v", err)
	}
	state, err = fx.st.GetUserAuthState(ctx, fx.memberID)
	if err != nil || state.Role != string(core.RoleUser) {
		t.Fatalf("role state after demote = %+v, %v", state, err)
	}
	isMember, err = fx.st.HasUserGroup(ctx, fx.memberID, admins.ID)
	if err != nil || isMember {
		t.Fatalf("admin membership after demote = %t, %v", isMember, err)
	}

	// Session revocation invalidates existing tokens.
	login, err := h.Auth.Login(ctx, core.LoginCommand{Email: fx.memberEmail, Password: "TestPassword123!"})
	if err != nil {
		t.Fatalf("login target: %v", err)
	}
	if _, _, err := h.Auth.AuthenticateSession(ctx, login.Token); err != nil {
		t.Fatalf("target session before revoke: %v", err)
	}
	if err := users.RevokeSessions(ctx, fx.admin, fx.memberID); err != nil {
		t.Fatalf("RevokeSessions: %v", err)
	}
	if _, _, err := h.Auth.AuthenticateSession(ctx, login.Token); err == nil {
		t.Fatal("revoked session still authenticated")
	}
	revokeAudits := loadBoardAuditRows(t, h, admin.ActionUserSessionsRevoke)
	if len(revokeAudits) != 1 || revokeAudits[0].TargetID != fx.memberID {
		t.Fatalf("session revoke audit rows = %+v", revokeAudits)
	}

	// Group assignment wrappers preserve group membership and admin role sync.
	custom, err := groups.CreateGroup(ctx, fx.admin, admin.GroupInput{Name: "Helpers"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.AddGroup(ctx, fx.admin, fx.memberID, custom.ID); err != nil {
		t.Fatalf("AddGroup custom: %v", err)
	}
	isMember, err = fx.st.HasUserGroup(ctx, fx.memberID, custom.ID)
	if err != nil || !isMember {
		t.Fatalf("custom membership after add = %t, %v", isMember, err)
	}
	if err := users.RemoveGroup(ctx, fx.admin, fx.memberID, custom.ID); err != nil {
		t.Fatalf("RemoveGroup custom: %v", err)
	}
	isMember, err = fx.st.HasUserGroup(ctx, fx.memberID, custom.ID)
	if err != nil || isMember {
		t.Fatalf("custom membership after remove = %t, %v", isMember, err)
	}
	if _, err := users.AddGroup(ctx, fx.admin, fx.memberID, admins.ID); err != nil {
		t.Fatalf("AddGroup administrators: %v", err)
	}
	state, err = fx.st.GetUserAuthState(ctx, fx.memberID)
	if err != nil || state.Role != string(core.RoleAdmin) {
		t.Fatalf("role after admin group add = %+v, %v", state, err)
	}
	if err := users.RemoveGroup(ctx, fx.admin, fx.memberID, admins.ID); err != nil {
		t.Fatalf("RemoveGroup administrators: %v", err)
	}
	state, err = fx.st.GetUserAuthState(ctx, fx.memberID)
	if err != nil || state.Role != string(core.RoleUser) {
		t.Fatalf("role after admin group remove = %+v, %v", state, err)
	}
}

func adminSystemGroups() []string {
	return []string{"guests", "registered", "moderators", "administrators"}
}

func TestBanAdminSQLite(t *testing.T) {
	testBanAdmin(t, testdb.NewSQLite(t))
}

func TestBanAdminPostgres(t *testing.T) {
	testBanAdmin(t, testdb.NewPostgres(t))
}

func testBanAdmin(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := newGroupAdminFixture(t, h)
	bans := admin.NewBanService(fx.st, h.Auth)

	if _, err := bans.ListBans(ctx, fx.member); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member ListBans error = %v, want ErrForbidden", err)
	}
	if _, err := bans.CreateBan(ctx, fx.member, admin.BanInput{User: fx.memberID}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member CreateBan error = %v, want ErrForbidden", err)
	}

	if _, err := bans.CreateBan(ctx, fx.admin, admin.BanInput{}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "target" {
		t.Fatalf("empty ban error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := bans.CreateBan(ctx, fx.admin, admin.BanInput{Email: "not-an-email"}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "email" {
		t.Fatalf("invalid ban email error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := bans.CreateBan(ctx, fx.admin, admin.BanInput{IP: "not-an-ip"}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "ip" {
		t.Fatalf("invalid ban ip error = %v (field %q)", err, boardValidationField(err))
	}
	if _, err := bans.CreateBan(ctx, fx.admin, admin.BanInput{User: "missing-user"}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "user" {
		t.Fatalf("missing ban user error = %v (field %q)", err, boardValidationField(err))
	}
	past := time.Now().UTC().Add(-time.Minute)
	if _, err := bans.CreateBan(ctx, fx.admin, admin.BanInput{User: fx.memberID, ExpiresAt: &past}); !errors.Is(err, admin.ErrValidation) || boardValidationField(err) != "expires_at" {
		t.Fatalf("past ban expiry error = %v (field %q)", err, boardValidationField(err))
	}

	// A user ban revokes active sessions and is enforced by store checks.
	login, err := h.Auth.Login(ctx, core.LoginCommand{Email: fx.memberEmail, Password: "TestPassword123!"})
	if err != nil {
		t.Fatalf("login target: %v", err)
	}
	if _, _, err := h.Auth.AuthenticateSession(ctx, login.Token); err != nil {
		t.Fatalf("target session before ban: %v", err)
	}
	future := time.Now().UTC().Add(time.Hour)
	userBan, err := bans.CreateBan(ctx, fx.admin, admin.BanInput{
		User:      fx.memberName,
		Reason:    "spam",
		ExpiresAt: &future,
	})
	if err != nil {
		t.Fatalf("CreateBan user: %v", err)
	}
	if userBan.UserID == nil || *userBan.UserID != fx.memberID || userBan.Email != nil || userBan.IP != nil ||
		userBan.Reason != "spam" || userBan.ExpiresAt == nil {
		t.Fatalf("user ban = %+v", userBan)
	}
	if _, _, err := h.Auth.AuthenticateSession(ctx, login.Token); err == nil {
		t.Fatal("banned user's session still authenticated")
	}
	active, err := fx.st.HasActiveBan(ctx, store.BanCheck{UserID: fx.memberID}, time.Now().UTC())
	if err != nil || !active {
		t.Fatalf("user ban active = %t, %v", active, err)
	}
	active, err = fx.st.HasActiveBanForLogin(ctx, fx.memberEmail, "", time.Now().UTC())
	if err != nil || !active {
		t.Fatalf("user ban login active = %t, %v", active, err)
	}
	auditRows := loadBoardAuditRows(t, h, admin.ActionBanCreate)
	if len(auditRows) != 1 || auditRows[0].TargetType != "ban" || auditRows[0].ActorUserID != fx.adminID {
		t.Fatalf("ban create audit rows = %+v", auditRows)
	}
	metadata := boardAuditMetadata(t, auditRows[0].Metadata)
	if metadata["user_id"] != fx.memberID || metadata["username"] != fx.memberName || metadata["reason"] != "spam" {
		t.Fatalf("ban create metadata = %+v", metadata)
	}

	// Email ban normalizes case and revokes the matching account's sessions.
	login, err = h.Auth.Login(ctx, core.LoginCommand{Email: fx.memberEmail, Password: "TestPassword123!"})
	if err != nil {
		t.Fatalf("second login target: %v", err)
	}
	emailBan, err := bans.CreateBan(ctx, fx.admin, admin.BanInput{Email: strings.ToUpper(fx.memberEmail)})
	if err != nil {
		t.Fatalf("CreateBan email: %v", err)
	}
	if emailBan.Email == nil || *emailBan.Email != strings.ToLower(fx.memberEmail) || emailBan.UserID != nil {
		t.Fatalf("email ban = %+v", emailBan)
	}
	if _, _, err := h.Auth.AuthenticateSession(ctx, login.Token); err == nil {
		t.Fatal("email-banned user's session still authenticated")
	}

	// IP bans normalize the address and match the store check.
	ipBan, err := bans.CreateBan(ctx, fx.admin, admin.BanInput{IP: " 2001:0db8:0000:0000:0000:0000:0000:0001 "})
	if err != nil {
		t.Fatalf("CreateBan ip: %v", err)
	}
	if ipBan.IP == nil || *ipBan.IP != "2001:db8::1" {
		t.Fatalf("ip ban = %+v", ipBan)
	}
	active, err = fx.st.HasActiveBan(ctx, store.BanCheck{IP: "2001:db8::1"}, time.Now().UTC())
	if err != nil || !active {
		t.Fatalf("ip ban active = %t, %v", active, err)
	}

	// Expired bans are inactive even before explicit revocation.
	expiredAt := time.Now().UTC().Add(-time.Hour)
	expiredEmail := "expired-ban@example.com"
	expiredBan, err := fx.st.CreateBan(ctx, store.Ban{
		Email:     &expiredEmail,
		ExpiresAt: &expiredAt,
		CreatedBy: fx.adminID,
		CreatedAt: time.Now().UTC().Add(-2 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	active, err = fx.st.HasActiveBanForLogin(ctx, expiredEmail, "", time.Now().UTC())
	if err != nil || active {
		t.Fatalf("expired ban active = %t, %v", active, err)
	}
	listed, err := bans.ListBans(ctx, fx.admin)
	if err != nil || len(listed) != 4 {
		t.Fatalf("ListBans = %+v, %v, want 4", listed, err)
	}

	// Revoking deactivates the ban and records an audit entry.
	if _, err := bans.RevokeBan(ctx, fx.member, userBan.ID); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member RevokeBan error = %v, want ErrForbidden", err)
	}
	revoked, err := bans.RevokeBan(ctx, fx.admin, userBan.ID)
	if err != nil {
		t.Fatalf("RevokeBan: %v", err)
	}
	if revoked.RevokedAt == nil || revoked.RevokedBy == nil || *revoked.RevokedBy != fx.adminID {
		t.Fatalf("revoked ban = %+v", revoked)
	}
	active, err = fx.st.HasActiveBan(ctx, store.BanCheck{UserID: fx.memberID}, time.Now().UTC())
	if err != nil || active {
		t.Fatalf("revoked ban active = %t, %v", active, err)
	}
	if _, err := bans.RevokeBan(ctx, fx.admin, userBan.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second RevokeBan error = %v, want ErrNotFound", err)
	}
	revokeAudits := loadBoardAuditRows(t, h, admin.ActionBanRevoke)
	if len(revokeAudits) != 1 || revokeAudits[0].TargetID != boardAuditID(userBan.ID) {
		t.Fatalf("ban revoke audit rows = %+v", revokeAudits)
	}
	if _, err := bans.RevokeBan(ctx, fx.admin, expiredBan.ID); err != nil {
		t.Fatalf("RevokeBan expired: %v", err)
	}
	if _, err := bans.RevokeBan(ctx, fx.admin, 999999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("RevokeBan missing error = %v, want ErrNotFound", err)
	}
}

func TestConcurrentAdminRenamesSQLite(t *testing.T) {
	testConcurrentAdminRenames(t, testdb.NewSQLite(t))
}

func TestConcurrentAdminRenamesPostgres(t *testing.T) {
	testConcurrentAdminRenames(t, testdb.NewPostgres(t))
}

func testConcurrentAdminRenames(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	fx := newGroupAdminFixture(t, h)
	users := admin.NewUserService(fx.st, h.Auth)
	groups := admin.NewGroupService(fx.st, h.Auth)
	if err := groups.SetUserRole(ctx, fx.admin, fx.second.ID, core.RoleAdmin); err != nil {
		t.Fatalf("promote second admin: %v", err)
	}
	secondViewer := &auth.Viewer{User: &core.UserPublic{
		ID:         core.ID(fx.second.ID),
		Username:   fx.second.Username,
		Role:       core.RoleAdmin,
		IsVerified: true,
	}}
	firstOriginal := fx.adminID
	secondOriginal := fx.second.ID
	firstBefore, err := fx.st.GetAdminUserByID(ctx, firstOriginal)
	if err != nil {
		t.Fatal(err)
	}
	secondBefore, err := fx.st.GetAdminUserByID(ctx, secondOriginal)
	if err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	results := make(chan error, 2)
	go func() {
		<-start
		_, err := users.UpdateUsername(ctx, fx.admin, secondOriginal, "secondrenamed")
		results <- err
	}()
	go func() {
		<-start
		_, err := users.UpdateUsername(ctx, secondViewer, firstOriginal, "adminrenamed")
		results <- err
	}()
	close(start)
	for i := 0; i < 2; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatalf("concurrent rename %d: %v", i, err)
			}
		case <-ctx.Done():
			t.Fatal("concurrent admin renames timed out (possible deadlock)")
		}
	}
	firstAccount, err := fx.st.GetAdminUserByID(ctx, firstOriginal)
	if err != nil || firstAccount.Username != "adminrenamed" {
		t.Fatalf("first admin after rename = %+v, %v", firstAccount, err)
	}
	secondAccount, err := fx.st.GetAdminUserByID(ctx, secondOriginal)
	if err != nil || secondAccount.Username != "secondrenamed" {
		t.Fatalf("second admin after rename = %+v, %v", secondAccount, err)
	}
	audits := loadBoardAuditRows(t, h, admin.ActionUserUsernameUpdate)
	if len(audits) != 2 {
		t.Fatalf("rename audit rows = %+v, want 2", audits)
	}
	seenPrevious := map[string]bool{}
	for _, row := range audits {
		meta := boardAuditMetadata(t, row.Metadata)
		previous, _ := meta["previous_username"].(string)
		seenPrevious[previous] = true
	}
	if !seenPrevious[firstBefore.Username] || !seenPrevious[secondBefore.Username] {
		t.Fatalf("rename audit previous usernames = %+v, want %q and %q", seenPrevious, firstBefore.Username, secondBefore.Username)
	}
}
