package http

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/dlukt/gobb/internal/views/layouts"
)

const (
	flashCookieBaseName = "gobb_flash"
	flashCookieMaxAge   = 120
	flashMaxValueBytes  = 4096
	flashMessageLimit   = 1000
)

type flashMessage struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

type flashCodec struct {
	key    []byte
	secure bool
}

func newFlashCodec(secret []byte, secure bool) (*flashCodec, error) {
	if len(secret) < 32 {
		return nil, errors.New("flash signing secret must be at least 32 bytes")
	}
	return &flashCodec{key: append([]byte(nil), secret...), secure: secure}, nil
}

func (f *flashCodec) cookieName() string {
	if f.secure {
		return "__Host-" + flashCookieBaseName
	}
	return flashCookieBaseName
}

func (f *flashCodec) encode(msg layouts.Flash) (string, error) {
	if msg.Message == "" {
		return "", errors.New("flash message is required")
	}
	if len(msg.Message) > flashMessageLimit {
		msg.Message = msg.Message[:flashMessageLimit]
	}
	kind := msg.Kind
	if kind == "" {
		kind = "info"
	}
	switch kind {
	case "info", "success", "warning", "error":
	default:
		kind = "info"
	}
	payload, err := json.Marshal(flashMessage{Kind: kind, Message: msg.Message})
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	sig := f.sign(encoded)
	return encoded + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (f *flashCodec) decode(value string) (layouts.Flash, bool) {
	if value == "" || len(value) > flashMaxValueBytes {
		return layouts.Flash{}, false
	}
	encoded, encodedSig, ok := strings.Cut(value, ".")
	if !ok || encoded == "" || encodedSig == "" || strings.Contains(encodedSig, ".") {
		return layouts.Flash{}, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(encodedSig)
	if err != nil || len(sig) != sha256.Size {
		return layouts.Flash{}, false
	}
	expected := f.sign(encoded)
	if subtle.ConstantTimeCompare(sig, expected) != 1 {
		return layouts.Flash{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return layouts.Flash{}, false
	}
	var msg flashMessage
	if err := json.Unmarshal(payload, &msg); err != nil || msg.Message == "" || len(msg.Message) > flashMessageLimit {
		return layouts.Flash{}, false
	}
	return layouts.Flash{Kind: msg.Kind, Message: msg.Message}, true
}

func (f *flashCodec) sign(payload string) []byte {
	mac := hmac.New(sha256.New, f.key)
	_, _ = mac.Write([]byte("flash:"))
	_, _ = mac.Write([]byte(payload))
	return mac.Sum(nil)
}

func (h *handler) setFlash(w http.ResponseWriter, msg layouts.Flash) error {
	if msg.Message == "" {
		return nil
	}
	value, err := h.flash.encode(msg)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     h.flash.cookieName(),
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.flash.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   flashCookieMaxAge,
		Expires:  time.Now().Add(flashCookieMaxAge * time.Second).UTC(),
	})
	return nil
}

// takeFlash reads and clears the signed flash cookie for the current request.
func (h *handler) takeFlash(w http.ResponseWriter, r *http.Request) *layouts.Flash {
	cookie, err := r.Cookie(h.flash.cookieName())
	if err != nil {
		return nil
	}
	msg, ok := h.flash.decode(cookie.Value)
	http.SetCookie(w, &http.Cookie{
		Name:     h.flash.cookieName(),
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   h.flash.secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
	})
	if !ok {
		return nil
	}
	return &msg
}
