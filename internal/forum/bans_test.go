package forum_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestWriteRejectsActiveBans(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Ban Checks", "ban-checks", false)
		adminID := fx.Users["admin"].ID
		alice := fx.Users["alice"]
		bob := fx.Users["bob"]
		admin := fx.Users["admin"]

		aliceID := alice.ID
		if _, err := fx.Store.CreateBan(ctx, store.Ban{UserID: &aliceID, CreatedBy: adminID}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateTopic(ctx, alice.Viewer(), board.ID, "Banned user topic", "Body"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("user-banned CreateTopic error = %v, want ErrForbidden", err)
		}

		bobEmail := bob.Email
		if _, err := fx.Store.CreateBan(ctx, store.Ban{Email: &bobEmail, CreatedBy: adminID}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateReply(ctx, bob.Viewer(), fx.Topics["recent"].ID, "Banned email reply", nil); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("email-banned CreateReply error = %v, want ErrForbidden", err)
		}

		bannedIP := "203.0.113.77"
		if _, err := fx.Store.CreateBan(ctx, store.Ban{IP: &bannedIP, CreatedBy: adminID}); err != nil {
			t.Fatal(err)
		}
		ipViewer := admin.Viewer()
		ipViewer.ClientIP = bannedIP
		if _, err := svc.CreateTopic(ctx, ipViewer, board.ID, "Banned IP topic", "Body"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("ip-banned CreateTopic error = %v, want ErrForbidden", err)
		}

		boardAfter, err := fx.Store.GetForumByID(ctx, board.ID)
		if err != nil {
			t.Fatal(err)
		}
		if boardAfter.TopicCount != 0 || boardAfter.PostCount != 0 {
			t.Fatalf("banned writes changed forum counters: %+v", boardAfter)
		}
	})
}

func TestWriteRevalidatesBanCommittedDuringTransactionPostgres(t *testing.T) {
	h := testdb.NewPostgres(t)
	fx := testboard.New(t, h)
	ctx := context.Background()
	board := addWriteForum(t, fx, "Ban Race", "ban-race", false)
	adminID := fx.Users["admin"].ID
	alice := fx.Users["alice"].Viewer()
	bannedIP := "203.0.113.88"
	alice.ClientIP = bannedIP

	banStore := &forumLockHookStore{Store: fx.Store, hook: func() error {
		return fx.Store.WithTx(ctx, func(tx store.Store) error {
			ip := bannedIP
			_, err := tx.CreateBan(ctx, store.Ban{IP: &ip, CreatedBy: adminID})
			return err
		})
	}}
	if _, err := forum.NewService(banStore).CreateTopic(ctx, alice, board.ID, "Late topic", "Body"); !errors.Is(err, forum.ErrForbidden) {
		t.Fatalf("concurrent IP ban CreateTopic error = %v, want ErrForbidden", err)
	}
	if _, err := fx.Store.GetTopicBySlug(ctx, board.ID, "late-topic"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("banned topic lookup error = %v, want ErrNotFound", err)
	}
	active, err := fx.Store.HasActiveBan(ctx, store.BanCheck{IP: bannedIP}, time.Now().UTC())
	if err != nil || !active {
		t.Fatalf("concurrently committed IP ban active = %t, %v", active, err)
	}
}
