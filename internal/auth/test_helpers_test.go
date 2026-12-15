package auth

import (
	"context"
	"sync"

	"github.com/deicod/auth/core"
)

type captureMailer struct {
	mu           sync.Mutex
	verification map[string][]string
	resets       map[string][]string
	changes      map[string][]string
	alerts       map[string][]string
}

func (m *captureMailer) SendVerification(_ context.Context, user core.User, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.verification == nil {
		m.verification = make(map[string][]string)
	}
	m.verification[user.Email] = append(m.verification[user.Email], token)
	return nil
}

func (m *captureMailer) SendPasswordReset(_ context.Context, user core.User, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.resets == nil {
		m.resets = make(map[string][]string)
	}
	m.resets[user.Email] = append(m.resets[user.Email], token)
	return nil
}

func (m *captureMailer) SendEmailChange(_ context.Context, user core.User, newEmail, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.changes == nil {
		m.changes = make(map[string][]string)
	}
	m.changes[newEmail] = append(m.changes[newEmail], token)
	return nil
}

func (m *captureMailer) SendEmailChangeAlert(_ context.Context, user core.User, newEmail string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.alerts == nil {
		m.alerts = make(map[string][]string)
	}
	m.alerts[user.Email] = append(m.alerts[user.Email], newEmail)
	return nil
}

func (m *captureMailer) verificationToken(email string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	tokens := m.verification[email]
	if len(tokens) == 0 {
		return ""
	}
	return tokens[len(tokens)-1]
}
