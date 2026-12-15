// Package datastar is the HTTP adapter for the pinned Datastar core bundle.
// It negotiates full documents against enhanced requests and frames patches
// with the official Go SDK.
package datastar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"

	sdk "github.com/starfederation/datastar-go/datastar"
)

const (
	// RequestHeader is the documented marker for an enhanced request.
	RequestHeader = "Datastar-Request"

	// MaxSignalBytes is the cap for one untrusted signal payload.
	MaxSignalBytes = 16 << 10

	formMediaType = "application/x-www-form-urlencoded"
)

var (
	// ErrSignalsTooLarge means the datastar query parameter exceeded MaxSignalBytes.
	ErrSignalsTooLarge = errors.New("datastar signals exceed 16KiB")
	// ErrSignalsInvalid means the payload was not a JSON object.
	ErrSignalsInvalid = errors.New("datastar signals are not a JSON object")

	idPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*$`)
)

// Component is a templ (or other) fragment. The adapter does not import templ.
type Component interface {
	Render(ctx context.Context, w io.Writer) error
}

// Element is one stable-ID fragment. The ID is a server constant, never user input.
type Element struct {
	ID        string
	Component Component
}

// IsRequest reports whether the client asked for an enhanced response.
// It recognizes "true" case-insensitively and ignores surrounding whitespace.
func IsRequest(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(r.Header.Get(RequestHeader)), "true")
}

// FormContentType reports whether a request body is URL-encoded form data.
func FormContentType(r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mediaType == formMediaType
}

// ParseSignals reads an untrusted GET or DELETE signal object into dst.
// The values are data. This function does not evaluate them, and it does not
// read a request body: a mutation uses the form parser instead.
// An absent datastar query parameter is not an error.
func ParseSignals(r *http.Request, dst any) error {
	if r.Method != http.MethodGet && r.Method != http.MethodDelete {
		return ErrSignalsInvalid
	}
	raw := strings.TrimSpace(r.URL.Query().Get(sdk.DatastarKey))
	if raw == "" {
		return nil
	}
	if len(raw) > MaxSignalBytes {
		return ErrSignalsTooLarge
	}
	if !strings.HasPrefix(raw, "{") {
		return ErrSignalsInvalid
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &object); err != nil {
		return ErrSignalsInvalid
	}
	if dst == nil {
		return nil
	}
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		return ErrSignalsInvalid
	}
	return nil
}

// WritePatch sends a text/html fragment for one target with Cache-Control: no-store.
// The pinned Datastar client applies patches from HTTP 200 responses.
func WritePatch(w http.ResponseWriter, r *http.Request, status int, id string, component Component) error {
	if err := checkID(id); err != nil {
		return err
	}
	if component == nil {
		return errors.New("missing patch component")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Vary", "Datastar-Request")
	w.Header().Set("Datastar-Selector", "#"+id)
	w.Header().Set("Datastar-Mode", "outer")
	w.WriteHeader(status)
	return component.Render(r.Context(), w)
}

// WriteSSE frames element patches and one signal object with the official SDK.
// It does not call ExecuteScript, Redirect, or any text/javascript response.
// The SDK flushes Cache-Control: no-cache itself; that header is not overridden.
func WriteSSE(w http.ResponseWriter, r *http.Request, elements []Element, signals any) error {
	if len(elements) == 0 {
		return errors.New("sse response needs an element patch")
	}
	if signals == nil {
		return errors.New("sse response needs a signal patch")
	}
	for _, el := range elements {
		if err := checkID(el.ID); err != nil {
			return err
		}
		if el.Component == nil {
			return errors.New("missing patch component")
		}
	}
	w.Header().Set("Vary", "Datastar-Request")
	sse := sdk.NewSSE(w, r)
	for _, el := range elements {
		if err := sse.PatchElementTempl(el.Component, sdk.WithSelectorID(el.ID), sdk.WithModeOuter()); err != nil {
			return err
		}
	}
	if err := sse.MarshalAndPatchSignals(signals); err != nil {
		return fmt.Errorf("patch signals: %w", err)
	}
	return nil
}

func checkID(id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("invalid patch id %q", id)
	}
	return nil
}
