package storetest

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/store"
)

func runAdmin(t *testing.T, factory Factory) {
	t.Helper()
	ctx := context.Background()

	t.Run("ranks", func(t *testing.T) {
		s, _ := factory(t)
		now := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
		first, err := s.CreateRank(ctx, store.Rank{Title: "New Member", MinPosts: 0, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		if first.ID == 0 || first.Title != "New Member" || first.MinPosts != 0 || !first.CreatedAt.Equal(now) || !first.UpdatedAt.Equal(now) {
			t.Fatalf("CreateRank = %+v", first)
		}
		second, err := s.CreateRank(ctx, store.Rank{Title: "Member", MinPosts: 100, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		ranks, err := s.ListRanks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(ranks) != 2 || ranks[0].ID != first.ID || ranks[1].ID != second.ID {
			t.Fatalf("ListRanks = %+v", ranks)
		}
		got, err := s.GetRankByID(ctx, second.ID)
		if err != nil || got != second {
			t.Fatalf("GetRankByID = %+v, %v", got, err)
		}
		locked, err := s.LockRankByID(ctx, second.ID)
		if err != nil || locked != second {
			t.Fatalf("LockRankByID = %+v, %v", locked, err)
		}
		updatedAt := now.Add(time.Hour)
		updated, err := s.UpdateRank(ctx, store.Rank{ID: second.ID, Title: "Senior Member", MinPosts: 250, UpdatedAt: updatedAt})
		if err != nil {
			t.Fatal(err)
		}
		if updated.Title != "Senior Member" || updated.MinPosts != 250 || !updated.CreatedAt.Equal(now) || !updated.UpdatedAt.Equal(updatedAt) {
			t.Fatalf("UpdateRank = %+v", updated)
		}
		if _, err := s.UpdateRank(ctx, store.Rank{ID: 999999, Title: "Missing"}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("UpdateRank missing error = %v, want ErrNotFound", err)
		}
		if _, err := s.GetRankByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetRankByID missing error = %v, want ErrNotFound", err)
		}
		if err := s.DeleteRank(ctx, first.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteRank(ctx, first.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second DeleteRank error = %v, want ErrNotFound", err)
		}
	})

	t.Run("admin_users", func(t *testing.T) {
		s, userID := factory(t)
		account, err := s.GetAdminUserByID(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if account.ID != userID || account.Username == "" || account.Email == "" || account.Role == "" || account.CreatedAt.IsZero() {
			t.Fatalf("GetAdminUserByID = %+v", account)
		}
		if _, err := s.GetAdminUserByID(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetAdminUserByID missing error = %v, want ErrNotFound", err)
		}
		if _, err := s.GetAdminUserByID(ctx, "not-a-uuid"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetAdminUserByID malformed error = %v, want ErrNotFound", err)
		}
		locked, err := s.LockAdminUserByID(ctx, userID)
		if err != nil || locked.ID != userID || locked.Username != account.Username {
			t.Fatalf("LockAdminUserByID = %+v, %v", locked, err)
		}
		if _, err := s.LockAdminUserByID(ctx, "not-a-uuid"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("LockAdminUserByID malformed error = %v, want ErrNotFound", err)
		}
		if err := s.WithTx(ctx, func(tx store.Store) error {
			return tx.LockBanGate(ctx)
		}); err != nil {
			t.Fatalf("LockBanGate: %v", err)
		}
		if err := s.WithTx(ctx, func(tx store.Store) error {
			return tx.LockSettingsGate(ctx)
		}); err != nil {
			t.Fatalf("LockSettingsGate: %v", err)
		}
		users, total, err := s.ListAdminUsersPage(ctx, "", 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(users) != 1 || total != 1 || users[0].ID != userID {
			t.Fatalf("ListAdminUsersPage = %+v/%d", users, total)
		}
		for _, query := range []string{strings.ToUpper(account.Username), strings.ToUpper(account.Email), account.Email[:3]} {
			found, total, err := s.ListAdminUsersPage(ctx, query, 1, 0)
			if err != nil {
				t.Fatalf("ListAdminUsersPage(%q): %v", query, err)
			}
			if len(found) != 1 || total != 1 || found[0].ID != userID {
				t.Fatalf("ListAdminUsersPage(%q) = %+v/%d, want user %s", query, found, total, userID)
			}
		}
		for _, query := range []string{"definitely-no-such-user", "%"} {
			none, total, err := s.ListAdminUsersPage(ctx, query, 1, 0)
			if err != nil || total != 0 || len(none) != 0 {
				t.Fatalf("ListAdminUsersPage(%q) = %+v/%d, %v; want no matches", query, none, total, err)
			}
		}
		none, total, err := s.ListAdminUsersPage(ctx, account.Email, 1, 1)
		if err != nil || total != 1 || len(none) != 0 {
			t.Fatalf("ListAdminUsersPage(past the last match) = %+v/%d, %v", none, total, err)
		}
	})

	t.Run("bans", func(t *testing.T) {
		s, userID := factory(t)
		account, err := s.GetAdminUserByID(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
		userBan, err := s.CreateBan(ctx, store.Ban{
			UserID:    &userID,
			Reason:    "spam",
			CreatedBy: userID,
			CreatedAt: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		if userBan.ID == 0 || userBan.UserID == nil || *userBan.UserID != userID || userBan.Reason != "spam" ||
			userBan.CreatedBy != userID || !userBan.CreatedAt.Equal(now) || userBan.RevokedAt != nil {
			t.Fatalf("CreateBan user = %+v", userBan)
		}
		if userBan.Email != nil || userBan.IP != nil || userBan.ExpiresAt != nil {
			t.Fatalf("CreateBan user optional fields = %+v", userBan)
		}
		active, err := s.HasActiveBan(ctx, store.BanCheck{UserID: userID}, now)
		if err != nil || !active {
			t.Fatalf("HasActiveBan user = %t, %v", active, err)
		}
		active, err = s.HasActiveBanForLogin(ctx, account.Email, "", now)
		if err != nil || !active {
			t.Fatalf("HasActiveBanForLogin user email = %t, %v", active, err)
		}
		active, err = s.HasActiveBanForLogin(ctx, "other@example.com", "203.0.113.1", now)
		if err != nil || active {
			t.Fatalf("HasActiveBanForLogin without match = %t, %v", active, err)
		}

		expiredAt := now.Add(-time.Minute)
		expiredEmail := "expired@example.com"
		expiredBan, err := s.CreateBan(ctx, store.Ban{
			Email:     &expiredEmail,
			ExpiresAt: &expiredAt,
			CreatedBy: userID,
			CreatedAt: now.Add(-time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		if expiredBan.ExpiresAt == nil || !expiredBan.ExpiresAt.Equal(expiredAt) {
			t.Fatalf("CreateBan expired = %+v", expiredBan)
		}
		active, err = s.HasActiveBanForLogin(ctx, expiredEmail, "", now)
		if err != nil || active {
			t.Fatalf("expired email ban active = %t, %v", active, err)
		}
		active, err = s.HasActiveBanForLogin(ctx, expiredEmail, "", now.Add(-2*time.Hour))
		if err != nil || !active {
			t.Fatalf("unexpired email ban active = %t, %v", active, err)
		}

		ip := "203.0.113.9"
		ipBan, err := s.CreateBan(ctx, store.Ban{
			IP:        &ip,
			CreatedBy: userID,
			CreatedAt: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		if ipBan.IP == nil || *ipBan.IP != ip {
			t.Fatalf("CreateBan ip = %+v", ipBan)
		}
		active, err = s.HasActiveBan(ctx, store.BanCheck{Email: "nobody@example.com", IP: ip}, now)
		if err != nil || !active {
			t.Fatalf("HasActiveBan ip = %t, %v", active, err)
		}
		active, err = s.HasActiveBanForLogin(ctx, "nobody@example.com", ip, now)
		if err != nil || !active {
			t.Fatalf("HasActiveBanForLogin ip = %t, %v", active, err)
		}

		bans, err := s.ListBans(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(bans) != 3 || bans[0].ID != ipBan.ID || bans[1].ID != expiredBan.ID || bans[2].ID != userBan.ID {
			t.Fatalf("ListBans = %+v", bans)
		}
		got, err := s.GetBanByID(ctx, userBan.ID)
		if err != nil || got.ID != userBan.ID || got.Reason != "spam" {
			t.Fatalf("GetBanByID = %+v, %v", got, err)
		}
		if _, err := s.GetBanByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetBanByID missing error = %v, want ErrNotFound", err)
		}

		revokedAt := now.Add(time.Minute)
		revoked, err := s.RevokeBan(ctx, userBan.ID, userID, revokedAt)
		if err != nil {
			t.Fatal(err)
		}
		if revoked.RevokedAt == nil || !revoked.RevokedAt.Equal(revokedAt) || revoked.RevokedBy == nil || *revoked.RevokedBy != userID {
			t.Fatalf("RevokeBan = %+v", revoked)
		}
		active, err = s.HasActiveBan(ctx, store.BanCheck{UserID: userID}, now)
		if err != nil || active {
			t.Fatalf("revoked ban active = %t, %v", active, err)
		}
		if _, err := s.RevokeBan(ctx, userBan.ID, userID, revokedAt); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second RevokeBan error = %v, want ErrNotFound", err)
		}
	})
}
