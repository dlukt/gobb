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

// SQLiteMatchQuery converts user search syntax to an FTS5 MATCH expression.
// An empty result means the query contains no positive terms.
func SQLiteMatchQuery(raw string) string {
	quote := func(text string) string {
		return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`
	}
	return parseQuery(raw).format(quote, " AND ", " OR ", " NOT ")
}

// PostgresMatchQuery converts user search syntax to a to_tsquery expression.
// Quoting each operand makes PostgreSQL tokenize it as one phrase, with its own
// dictionary, and leaves Boolean operators under the shared parser's control.
func PostgresMatchQuery(raw string) string {
	quote := func(text string) string {
		text = strings.ReplaceAll(text, `\`, `\\`)
		return "'" + strings.ReplaceAll(text, "'", "''") + "'"
	}
	return parseQuery(raw).format(quote, " & ", " | ", " & !")
}

func (q parsedQuery) format(quote func(string) string, and, or, exclude string) string {
	if len(q.groups) == 0 {
		return ""
	}
	joinTokens := func(tokens []searchToken, operator string) string {
		operands := make([]string, 0, len(tokens))
		for _, token := range tokens {
			operands = append(operands, quote(token.text))
		}
		return joinOperands(operands, operator)
	}
	groups := make([]string, 0, len(q.groups))
	for _, group := range q.groups {
		groups = append(groups, joinTokens(group, and))
	}
	expression := joinOperands(groups, or)
	if len(q.negatives) > 0 {
		expression += exclude + joinTokens(q.negatives, or)
	}
	return expression
}

func joinOperands(operands []string, operator string) string {
	if len(operands) == 1 {
		return operands[0]
	}
	return "(" + strings.Join(operands, operator) + ")"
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
