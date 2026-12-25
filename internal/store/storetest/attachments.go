package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/store"
)

func runAttachments(t *testing.T, factory Factory) {
	t.Helper()
	t.Run("attachments_and_avatar", func(t *testing.T) {
		ctx := context.Background()
		s, uploaderID := factory(t)
		category, err := s.CreateCategory(ctx, store.Category{Title: "Attach", Slug: "attach", IsVisible: true})
		if err != nil {
			t.Fatal(err)
		}
		forum, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Attach forum", Slug: "attach-forum"})
		if err != nil {
			t.Fatal(err)
		}
		topic, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forum.ID, AuthorUserID: uploaderID, Title: "Attachment topic", Slug: "attachment-topic", NextPostNumber: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		post, err := s.CreatePost(ctx, store.Post{
			TopicID: topic.ID, ForumID: forum.ID, AuthorUserID: uploaderID, PostNumber: 1,
			BodyMD: "body", BodyHTML: "<p>body</p>",
		})
		if err != nil {
			t.Fatal(err)
		}

		createdAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		width, height := int64(10), int64(20)
		att, err := s.CreateAttachment(ctx, store.Attachment{
			UploaderUserID: uploaderID,
			OriginalName:   "photo.png",
			StorageKey:     "0123456789abcdef0123456789abcdef",
			MIMEType:       "image/png",
			SizeBytes:      123,
			Width:          &width,
			Height:         &height,
			ChecksumSHA256: "abc123",
			CreatedAt:      createdAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		if att.ID == 0 || att.PostID != nil || att.UploaderUserID != uploaderID ||
			att.OriginalName != "photo.png" || att.MIMEType != "image/png" ||
			att.SizeBytes != 123 || att.Width == nil || *att.Width != 10 ||
			att.Height == nil || *att.Height != 20 || !att.CreatedAt.Equal(createdAt) ||
			att.DeletedAt != nil {
			t.Fatalf("CreateAttachment = %+v", att)
		}
		got, err := s.GetAttachmentByID(ctx, att.ID)
		if err != nil || got.ID != att.ID || got.StorageKey != att.StorageKey {
			t.Fatalf("GetAttachmentByID = %+v, %v", got, err)
		}
		if _, err := s.GetAttachmentByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetAttachmentByID missing error = %v", err)
		}
		if list, err := s.ListAttachmentsByPost(ctx, post.ID); err != nil || len(list) != 0 {
			t.Fatalf("ListAttachmentsByPost before bind = %+v, %v", list, err)
		}
		if _, err := s.BindAttachmentToPost(ctx, att.ID, "00000000-0000-0000-0000-000000000000", post.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("BindAttachmentToPost wrong owner error = %v, want ErrNotFound", err)
		}
		bound, err := s.BindAttachmentToPost(ctx, att.ID, uploaderID, post.ID)
		if err != nil {
			t.Fatal(err)
		}
		if bound.PostID == nil || *bound.PostID != post.ID {
			t.Fatalf("BindAttachmentToPost = %+v", bound)
		}
		if _, err := s.BindAttachmentToPost(ctx, att.ID, uploaderID, post.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second BindAttachmentToPost error = %v, want ErrNotFound", err)
		}
		list, err := s.ListAttachmentsByPost(ctx, post.ID)
		if err != nil || len(list) != 1 || list[0].ID != att.ID {
			t.Fatalf("ListAttachmentsByPost = %+v, %v", list, err)
		}
		if count, err := s.CountAttachmentsByPost(ctx, post.ID); err != nil || count != 1 {
			t.Fatalf("CountAttachmentsByPost = %d, %v", count, err)
		}

		// Pending upload cleanup methods.
		pending, err := s.CreateAttachment(ctx, store.Attachment{
			UploaderUserID: uploaderID,
			OriginalName:   "old.txt",
			StorageKey:     "fedcba9876543210fedcba9876543210",
			MIMEType:       "text/plain",
			SizeBytes:      5,
			ChecksumSHA256: "def456",
			CreatedAt:      createdAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		before := createdAt.Add(time.Hour)
		pendingRows, err := s.ListPendingAttachmentsBefore(ctx, before, 10)
		if err != nil || len(pendingRows) != 1 || pendingRows[0].ID != pending.ID {
			t.Fatalf("ListPendingAttachmentsBefore = %+v, %v", pendingRows, err)
		}
		if rows, err := s.ListPendingAttachmentsBefore(ctx, createdAt.Add(-time.Hour), 10); err != nil || len(rows) != 0 {
			t.Fatalf("ListPendingAttachmentsBefore earlier = %+v, %v", rows, err)
		}
		removed, err := s.MarkPendingAttachmentRemoved(ctx, pending.ID, uploaderID, before)
		if err != nil || removed.StorageKey != pending.StorageKey || removed.DeletedAt == nil {
			t.Fatalf("MarkPendingAttachmentRemoved = %+v, %v", removed, err)
		}
		if _, err := s.MarkPendingAttachmentRemoved(ctx, pending.ID, uploaderID, before); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second MarkPendingAttachmentRemoved error = %v, want ErrNotFound", err)
		}
		if _, err := s.MarkPendingAttachmentRemoved(ctx, att.ID, uploaderID, before); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("MarkPendingAttachmentRemoved bound error = %v, want ErrNotFound", err)
		}
		if found, err := s.AttachmentStorageKeyExists(ctx, pending.StorageKey); err != nil || !found {
			t.Fatalf("removed attachment storage key exists = %v, %v", found, err)
		}
		if purged, err := s.PurgeRemovedAttachment(ctx, pending.ID); err != nil || !purged {
			t.Fatalf("purge removed pending attachment = %v, %v", purged, err)
		}

		// Avatar key update preserves other profile fields.
		if _, err := s.EnsureUserProfile(ctx, uploaderID); err != nil {
			t.Fatal(err)
		}
		profile, err := s.GetUserProfile(ctx, uploaderID)
		if err != nil {
			t.Fatal(err)
		}
		profile.Bio = "keep bio"
		if _, err := s.UpdateUserProfile(ctx, profile); err != nil {
			t.Fatal(err)
		}
		updatedAt := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
		updated, err := s.UpdateUserAvatar(ctx, uploaderID, "abcdef0123456789abcdef0123456789", updatedAt)
		if err != nil {
			t.Fatal(err)
		}
		if updated.AvatarKey == nil || *updated.AvatarKey != "abcdef0123456789abcdef0123456789" ||
			updated.AvatarUpdatedAt == nil || !updated.AvatarUpdatedAt.Equal(updatedAt) ||
			updated.Bio != "keep bio" {
			t.Fatalf("UpdateUserAvatar = %+v", updated)
		}
		if _, err := s.UpdateUserAvatar(ctx, "00000000-0000-0000-0000-000000000000", "abcdef0123456789abcdef0123456789", updatedAt); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("UpdateUserAvatar missing error = %v, want ErrNotFound", err)
		}
	})
}
