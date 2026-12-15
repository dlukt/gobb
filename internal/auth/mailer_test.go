package auth

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/config"
)

type captureDelivery struct {
	messages []outboundMessage
	err      error
}

func (d *captureDelivery) Deliver(_ context.Context, msg outboundMessage) error {
	if d.err != nil {
		return d.err
	}
	d.messages = append(d.messages, msg)
	return nil
}

func TestSenderRendersTemplatesAndLinks(t *testing.T) {
	cfg := config.Config{BaseURL: "https://forum.example.com"}
	delivery := &captureDelivery{}
	sender, err := newSenderWithDelivery(cfg, delivery)
	if err != nil {
		t.Fatal(err)
	}
	user := core.User{Username: "alice", Email: "alice@example.com"}
	ctx := context.Background()
	if err := sender.SendVerification(ctx, user, "verify-token"); err != nil {
		t.Fatal(err)
	}
	if err := sender.SendPasswordReset(ctx, user, "reset-token"); err != nil {
		t.Fatal(err)
	}
	if err := sender.SendEmailChange(ctx, user, "new@example.com", "change-token"); err != nil {
		t.Fatal(err)
	}
	if err := sender.SendEmailChangeAlert(ctx, user, "new@example.com"); err != nil {
		t.Fatal(err)
	}
	if len(delivery.messages) != 4 {
		t.Fatalf("message count = %d, want 4", len(delivery.messages))
	}

	want := []struct {
		to      string
		subject string
		link    string
	}{
		{"alice@example.com", "Verify your email", "https://forum.example.com/verify-email?token=verify-token"},
		{"alice@example.com", "Reset your password", "https://forum.example.com/reset-password?token=reset-token"},
		{"new@example.com", "Confirm your new email", "https://forum.example.com/settings/account?token=change-token"},
		{"alice@example.com", "Email change requested", ""},
	}
	for i, w := range want {
		msg := delivery.messages[i]
		if msg.To != w.to || msg.Subject != w.subject || msg.Link != w.link {
			t.Errorf("message[%d] = to %q subject %q link %q, want %+v", i, msg.To, msg.Subject, msg.Link, w)
		}
		lowerHTML := strings.ToLower(msg.HTML)
		if !strings.Contains(lowerHTML, "<!doctype html>") || !strings.Contains(msg.HTML, "alice") {
			t.Errorf("message[%d] HTML missing template content: %s", i, msg.HTML)
		}
		if w.link != "" && (!strings.Contains(msg.HTML, w.link) || !strings.Contains(msg.Text, w.link)) {
			t.Errorf("message[%d] template/text missing link %q", i, w.link)
		}
		if i == 2 && (!strings.Contains(msg.HTML, "new@example.com") || !strings.Contains(msg.Text, "new@example.com")) {
			t.Errorf("email change message missing new address")
		}
		if i == 3 && (!strings.Contains(msg.HTML, "new@example.com") || !strings.Contains(msg.Text, "new@example.com")) {
			t.Errorf("email change alert missing new address")
		}
	}
}

func TestDevelopmentMailerLogsLinksWhenSMTPUnset(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cfg := config.Config{BaseURL: "http://127.0.0.1:8080"}
	sender, err := NewSender(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sender.delivery.(*devDelivery); !ok {
		t.Fatalf("delivery = %T, want *devDelivery", sender.delivery)
	}
	user := core.User{Username: "alice", Email: "alice@example.com"}
	if err := sender.SendVerification(context.Background(), user, "verify-token"); err != nil {
		t.Fatal(err)
	}
	if err := sender.SendPasswordReset(context.Background(), user, "reset-token"); err != nil {
		t.Fatal(err)
	}
	output := logs.String()
	for _, want := range []string{
		"development email delivery",
		"http://127.0.0.1:8080/verify-email?token=verify-token",
		"http://127.0.0.1:8080/reset-password?token=reset-token",
		"alice@example.com",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("development log missing %q:\n%s", want, output)
		}
	}
}

func TestSMTPConfigUsesSMTPDelivery(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	cfg := config.Config{
		BaseURL: "https://forum.example.com",
		SMTP:    config.SMTP{Host: "smtp.example.com", Port: 587, User: "user", Pass: "pass", From: "forum@example.com"},
	}
	sender, err := NewSender(cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sender.delivery.(*smtpDelivery); !ok {
		t.Fatalf("delivery = %T, want *smtpDelivery", sender.delivery)
	}
	if logs.Len() != 0 {
		t.Fatalf("constructing SMTP sender logged: %s", logs.String())
	}

	// Errors returned through the sender must not leak token material.
	failing, err := newSenderWithDelivery(cfg, &captureDelivery{err: errors.New("delivery failed")})
	if err != nil {
		t.Fatal(err)
	}
	err = failing.SendVerification(context.Background(), core.User{Username: "a", Email: "a@example.com"}, "super-secret-token")
	if err == nil {
		t.Fatal("SendVerification succeeded with failing delivery")
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Fatalf("error leaked token: %v", err)
	}
}
