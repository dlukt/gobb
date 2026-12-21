// Package search contains full-text query normalization, excerpt rendering, and
// search-index maintenance shared by the forum and admin services.
package search

import (
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Search sort modes.
const (
	SortRelevance = "relevance"
	SortRecent    = "recent"
)

// QueryError describes a user-facing search query validation failure.
type QueryError struct {
	Message string
}

func (e *QueryError) Error() string { return e.Message }

// NormalizeQuery validates and normalizes a user search query against the
// configured length bounds. Whitespace is collapsed to single spaces.
func NormalizeQuery(raw string, minLen, maxLen int) (string, error) {
	if minLen < 1 {
		minLen = 1
	}
	if maxLen < minLen {
		maxLen = minLen
	}
	if !utf8.ValidString(raw) {
		return "", &QueryError{Message: "Search query contains characters that are not allowed."}
	}
	for _, r := range raw {
		if r == 0 || r == 0x7f || (r < 0x20 && r != '\t' && r != '\n' && r != '\r') {
			return "", &QueryError{Message: "Search query contains characters that are not allowed."}
		}
	}
	query := strings.Join(strings.Fields(raw), " ")
	if query == "" {
		return "", &QueryError{Message: "Enter a search query."}
	}
	length := utf8.RuneCountInString(query)
	if length < minLen {
		return "", &QueryError{Message: fmt.Sprintf("Search query must be at least %d characters.", minLen)}
	}
	if length > maxLen {
		return "", &QueryError{Message: fmt.Sprintf("Search query must be at most %d characters.", maxLen)}
	}
	return query, nil
}

type searchToken struct {
	text    string
	phrase  bool
	exclude bool
}

type parsedQuery struct {
	groups    [][]searchToken
	negatives []searchToken
}

func hasSearchableRune(value string) bool {
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func tokenizeQuery(raw string) []searchToken {
	var tokens []searchToken
	for i := 0; i < len(raw); {
		r, size := utf8.DecodeRuneInString(raw[i:])
		if unicode.IsSpace(r) {
			i += size
			continue
		}
		exclude := false
		if raw[i] == '-' && i+1 < len(raw) {
			next, _ := utf8.DecodeRuneInString(raw[i+1:])
			if !unicode.IsSpace(next) {
				exclude = true
				i++
			}
		}
		if i < len(raw) && raw[i] == '"' {
			i++
			var b strings.Builder
			for i < len(raw) {
				if raw[i] == '"' {
					if i+1 < len(raw) && raw[i+1] == '"' {
						b.WriteByte('"')
						i += 2
						continue
					}
					break
				}
				next, nextSize := utf8.DecodeRuneInString(raw[i:])
				b.WriteRune(next)
				i += nextSize
			}
			if i < len(raw) && raw[i] == '"' {
				i++
			}
			text := strings.Join(strings.Fields(b.String()), " ")
			if hasSearchableRune(text) {
				tokens = append(tokens, searchToken{text: text, phrase: true, exclude: exclude})
			}
			continue
		}
		start := i
		for i < len(raw) {
			next, nextSize := utf8.DecodeRuneInString(raw[i:])
			if unicode.IsSpace(next) || next == '"' {
				break
			}
			i += nextSize
		}
		text := raw[start:i]
		if hasSearchableRune(text) {
			tokens = append(tokens, searchToken{text: text, exclude: exclude})
		}
	}
	return tokens
}

func parseQuery(raw string) parsedQuery {
	tokens := tokenizeQuery(raw)
	var parsed parsedQuery
	var current []searchToken
	flush := func() {
		if len(current) > 0 {
			parsed.groups = append(parsed.groups, current)
			current = nil
		}
	}
	for _, token := range tokens {
		if !token.phrase {
			switch strings.ToLower(token.text) {
			case "or":
				if !token.exclude {
					flush()
					continue
				}
			case "and", "not":
				if !token.exclude {
					continue
				}
			}
		}
		if token.exclude {
			parsed.negatives = append(parsed.negatives, token)
			continue
		}
		current = append(current, token)
	}
	flush()
	return parsed
}

func quoteFTS5(token searchToken) string {
	return `"` + strings.ReplaceAll(token.text, `"`, `""`) + `"`
}

// SQLiteMatchQuery converts user search syntax into a bounded FTS5 MATCH
// expression. Quoted phrases, AND/OR groups, and -exclusions are supported
// without ever exposing raw FTS5 syntax errors. An empty result means the
// query contains no positive terms and should produce no matches.
func SQLiteMatchQuery(raw string) string {
	parsed := parseQuery(raw)
	if len(parsed.groups) == 0 {
		return ""
	}
	groupExprs := make([]string, 0, len(parsed.groups))
	for _, group := range parsed.groups {
		parts := make([]string, 0, len(group))
		for _, token := range group {
			parts = append(parts, quoteFTS5(token))
		}
		if len(parts) == 1 {
			groupExprs = append(groupExprs, parts[0])
		} else {
			groupExprs = append(groupExprs, "("+strings.Join(parts, " AND ")+")")
		}
	}
	expression := groupExprs[0]
	if len(groupExprs) > 1 {
		expression = "(" + strings.Join(groupExprs, " OR ") + ")"
	}
	if len(parsed.negatives) > 0 {
		negativeParts := make([]string, 0, len(parsed.negatives))
		for _, token := range parsed.negatives {
			negativeParts = append(negativeParts, quoteFTS5(token))
		}
		negative := negativeParts[0]
		if len(negativeParts) > 1 {
			negative = "(" + strings.Join(negativeParts, " OR ") + ")"
		}
		expression = expression + " NOT " + negative
	}
	return expression
}

const maxHighlightTerms = 32

// Terms extracts positive search words for excerpt highlighting, ordered
// longest first so overlapping terms prefer the longest match.
func Terms(raw string) []string {
	parsed := parseQuery(raw)
	seen := make(map[string]struct{})
	var terms []string
	addText := func(value string) {
		for _, word := range strings.FieldsFunc(value, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}) {
			key := strings.ToLower(word)
			if key == "" {
				continue
			}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			terms = append(terms, word)
		}
	}
	for _, group := range parsed.groups {
		for _, token := range group {
			addText(token.text)
		}
	}
	sort.Slice(terms, func(i, j int) bool {
		li, lj := utf8.RuneCountInString(terms[i]), utf8.RuneCountInString(terms[j])
		if li != lj {
			return li > lj
		}
		return strings.ToLower(terms[i]) < strings.ToLower(terms[j])
	})
	if len(terms) > maxHighlightTerms {
		terms = terms[:maxHighlightTerms]
	}
	return terms
}

func highlightRegexp(terms []string) *regexp.Regexp {
	if len(terms) == 0 {
		return nil
	}
	escaped := make([]string, 0, len(terms))
	for _, term := range terms {
		if term == "" {
			continue
		}
		escaped = append(escaped, regexp.QuoteMeta(term))
	}
	if len(escaped) == 0 {
		return nil
	}
	compiled, err := regexp.Compile("(?i)(?:" + strings.Join(escaped, "|") + ")")
	if err != nil {
		return nil
	}
	return compiled
}

// HighlightExcerpt returns a safe HTML plain-text excerpt around the first
// match, with matched terms wrapped in escaped <mark> elements.
func HighlightExcerpt(text, rawQuery string, maxRunes int) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if maxRunes <= 0 {
		maxRunes = 200
	}
	terms := Terms(rawQuery)
	matcher := highlightRegexp(terms)
	runes := []rune(text)
	if len(runes) > maxRunes {
		matchRune := 0
		if matcher != nil {
			if loc := matcher.FindStringIndex(text); loc != nil {
				matchRune = utf8.RuneCountInString(text[:loc[0]])
			}
		}
		start := matchRune - maxRunes/3
		if start < 0 {
			start = 0
		}
		if start > len(runes)-maxRunes {
			start = len(runes) - maxRunes
		}
		end := start + maxRunes
		excerpt := string(runes[start:end])
		if start > 0 {
			excerpt = "…" + excerpt
		}
		if end < len(runes) {
			excerpt += "…"
		}
		text = excerpt
	}
	if matcher == nil {
		return html.EscapeString(text)
	}
	locations := matcher.FindAllStringIndex(text, -1)
	if len(locations) == 0 {
		return html.EscapeString(text)
	}
	var out strings.Builder
	last := 0
	for _, loc := range locations {
		if loc[0] < last || loc[1] <= loc[0] {
			continue
		}
		out.WriteString(html.EscapeString(text[last:loc[0]]))
		out.WriteString("<mark>")
		out.WriteString(html.EscapeString(text[loc[0]:loc[1]]))
		out.WriteString("</mark>")
		last = loc[1]
	}
	out.WriteString(html.EscapeString(text[last:]))
	return out.String()
}
