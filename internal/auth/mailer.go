package auth

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"

	"github.com/a-h/templ"
	"github.com/deicod/auth/core"
	"github.com/deicod/auth/email"
	"github.com/dlukt/gobb/internal/config"
	"github.com/dlukt/gobb/internal/views/emails"
	mail "github.com/wneessen/go-mail"
)

const defaultSiteName = "gobb"

type outboundMessage struct {
	To      string
	Subject string
	HTML    string
	Text    string
	// Link is populated for development logging. Production transports never
	// log the message body or links.
	Link string
}

type delivery interface {
	Deliver(ctx context.Context, msg outboundMessage) error
}

// Sender implements email.Sender with gobb's templ templates. When SMTP is not
// configured it uses a development delivery that logs links instead of sending
// mail; when SMTP is configured tokens are never logged.
type Sender struct {
	base     *url.URL
	siteName string
	delivery delivery
}

var _ email.Sender = (*Sender)(nil)

// NewSender builds the transactional email sender for cfg. An empty SMTP host
// selects the development logger; production SMTP delivery never logs tokens.
func NewSender(cfg config.Config, logger *slog.Logger) (*Sender, error) {
	base, err := config.ParseBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	var d delivery
	if strings.TrimSpace(cfg.SMTP.Host) == "" {
		d = &devDelivery{logger: logger}
	} else {
		d = &smtpDelivery{cfg: cfg.SMTP}
	}
	return &Sender{base: base, siteName: defaultSiteName, delivery: d}, nil
}

func newSenderWithDelivery(cfg config.Config, d delivery) (*Sender, error) {
	base, err := config.ParseBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	return &Sender{base: base, siteName: defaultSiteName, delivery: d}, nil
}

func (s *Sender) SendVerification(ctx context.Context, user core.User, token string) error {
	link := s.link("/verify-email", token)
	html, err := renderTemplate(ctx, emails.Verification(emails.VerificationData{
		SiteName: s.siteName,
		Username: user.Username,
		Link:     link,
	}))
	if err != nil {
		return fmt.Errorf("render verification email: %w", err)
	}
	text := fmt.Sprintf("Hello %s,\n\nVerify your email address for %s:\n%s\n", user.Username, s.siteName, link)
	if err := s.delivery.Deliver(ctx, outboundMessage{
		To:      user.Email,
		Subject: "Verify your email",
		HTML:    html,
		Text:    text,
		Link:    link,
	}); err != nil {
		return fmt.Errorf("send verification email: %w", err)
	}
	return nil
}

func (s *Sender) SendPasswordReset(ctx context.Context, user core.User, token string) error {
	link := s.link("/reset-password", token)
	html, err := renderTemplate(ctx, emails.PasswordReset(emails.PasswordResetData{
		SiteName: s.siteName,
		Username: user.Username,
		Link:     link,
	}))
	if err != nil {
		return fmt.Errorf("render password reset email: %w", err)
	}
	text := fmt.Sprintf("Hello %s,\n\nReset your %s password:\n%s\n", user.Username, s.siteName, link)
	if err := s.delivery.Deliver(ctx, outboundMessage{
		To:      user.Email,
		Subject: "Reset your password",
		HTML:    html,
		Text:    text,
		Link:    link,
	}); err != nil {
		return fmt.Errorf("send password reset email: %w", err)
	}
	return nil
}

func (s *Sender) SendEmailChange(ctx context.Context, user core.User, newEmail, token string) error {
	link := s.link("/settings/account", token)
	html, err := renderTemplate(ctx, emails.EmailChange(emails.EmailChangeData{
		SiteName: s.siteName,
		Username: user.Username,
		NewEmail: newEmail,
		Link:     link,
	}))
	if err != nil {
		return fmt.Errorf("render email change email: %w", err)
	}
	text := fmt.Sprintf("Hello %s,\n\nConfirm the email change for %s to %s:\n%s\n", user.Username, s.siteName, newEmail, link)
	if err := s.delivery.Deliver(ctx, outboundMessage{
		To:      newEmail,
		Subject: "Confirm your new email",
		HTML:    html,
		Text:    text,
		Link:    link,
	}); err != nil {
		return fmt.Errorf("send email change email: %w", err)
	}
	return nil
}

func (s *Sender) SendEmailChangeAlert(ctx context.Context, user core.User, newEmail string) error {
	html, err := renderTemplate(ctx, emails.EmailChangeAlert(emails.EmailChangeAlertData{
		SiteName: s.siteName,
		Username: user.Username,
		NewEmail: newEmail,
	}))
	if err != nil {
		return fmt.Errorf("render email change alert: %w", err)
	}
	text := fmt.Sprintf("Hello %s,\n\nWe received a request to change your %s account email to %s.\nIf this was not you, reset your password immediately.\n", user.Username, s.siteName, newEmail)
	if err := s.delivery.Deliver(ctx, outboundMessage{
		To:      user.Email,
		Subject: "Email change requested",
		HTML:    html,
		Text:    text,
	}); err != nil {
		return fmt.Errorf("send email change alert: %w", err)
	}
	return nil
}

func (s *Sender) link(path, token string) string {
	u := *s.base
	u.Path = path
	q := u.Query()
	q.Set("token", token)
	u.RawQuery = q.Encode()
	return u.String()
}

func renderTemplate(ctx context.Context, component templ.Component) (string, error) {
	var buf bytes.Buffer
	if err := component.Render(ctx, &buf); err != nil {
		return "", err
	}
	return buf.String(), nil
}

type devDelivery struct {
	logger *slog.Logger
}

func (d *devDelivery) Deliver(_ context.Context, msg outboundMessage) error {
	if d.logger == nil {
		d.logger = slog.Default()
	}
	attrs := []any{"to", msg.To, "subject", msg.Subject}
	if msg.Link != "" {
		attrs = append(attrs, "link", msg.Link)
	}
	d.logger.Info("development email delivery", attrs...)
	return nil
}

type smtpDelivery struct {
	cfg config.SMTP
}

func (d *smtpDelivery) Deliver(ctx context.Context, msg outboundMessage) error {
	from := d.cfg.From
	if from == "" {
		from = d.cfg.User
	}
	if from == "" {
		return errors.New("SMTP_FROM is not configured")
	}
	m := mail.NewMsg()
	if err := m.From(from); err != nil {
		return err
	}
	if err := m.AddTo(msg.To); err != nil {
		return err
	}
	m.Subject(msg.Subject)
	m.SetBodyString(mail.TypeTextPlain, msg.Text)
	m.AddAlternativeString(mail.TypeTextHTML, msg.HTML)

	client, err := d.newClient()
	if err != nil {
		return err
	}
	return client.DialAndSendWithContext(ctx, m)
}

func (d *smtpDelivery) newClient() (*mail.Client, error) {
	opts := []mail.Option{
		mail.WithPort(d.cfg.Port),
		mail.WithUsername(d.cfg.User),
		mail.WithPassword(d.cfg.Pass),
		mail.WithTLSPolicy(d.tlsPolicy()),
	}
	if d.cfg.User != "" && d.cfg.Pass != "" {
		opts = append(opts, mail.WithSMTPAuth(mail.SMTPAuthAutoDiscover))
	}
	if d.cfg.TLS {
		opts = append(opts, mail.WithSSL())
	}
	return mail.NewClient(d.cfg.Host, opts...)
}

func (d *smtpDelivery) tlsPolicy() mail.TLSPolicy {
	if d.cfg.TLS {
		return mail.TLSMandatory
	}
	return mail.TLSOpportunistic
}
