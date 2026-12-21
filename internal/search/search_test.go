package search_test

import (
	"strings"
	"testing"

	"github.com/dlukt/gobb/internal/search"
)

func TestNormalizeQueryBoundsAndControlCharacters(t *testing.T) {
	got, err := search.NormalizeQuery("  hello \n\t world  ", 3, 200)
	if err != nil || got != "hello world" {
		t.Fatalf("NormalizeQuery = %q, %v", got, err)
	}
	for _, raw := range []string{"", "   ", "ab"} {
		if _, err := search.NormalizeQuery(raw, 3, 200); err == nil {
			t.Fatalf("NormalizeQuery(%q) succeeded, want error", raw)
		}
	}
	if _, err := search.NormalizeQuery(strings.Repeat("a", 201), 3, 200); err == nil {
		t.Fatalf("oversized query accepted")
	}
	if _, err := search.NormalizeQuery("abc\x00def", 3, 200); err == nil {
		t.Fatalf("query with NUL accepted")
	}
	if _, err := search.NormalizeQuery("abc\x7fdef", 3, 200); err == nil {
		t.Fatalf("query with DEL accepted")
	}
}

func TestSQLiteMatchQueryHandlesSpecialSyntax(t *testing.T) {
	for _, raw := range []string{
		`hello world`,
		`"quoted phrase" other`,
		`foo OR bar -baz`,
		`*** () : ^ -- "unterminated`,
		`-onlynegative`,
		`foo"bar`,
	} {
		match := search.SQLiteMatchQuery(raw)
		if strings.Contains(match, "ERROR") {
			t.Fatalf("unexpected error marker for %q: %q", raw, match)
		}
	}
	if got := search.SQLiteMatchQuery(`"quoted phrase" other`); got != `("quoted phrase" AND "other")` {
		t.Fatalf("phrase match = %q", got)
	}
	if got := search.SQLiteMatchQuery(`foo OR bar -baz`); got != `("foo" OR "bar") NOT "baz"` {
		t.Fatalf("OR/exclusion match = %q", got)
	}
	if got := search.SQLiteMatchQuery(`***`); got != "" {
		t.Fatalf("punctuation-only match = %q, want empty", got)
	}
	if got := search.SQLiteMatchQuery(`-onlynegative`); got != "" {
		t.Fatalf("negative-only match = %q, want empty", got)
	}
	if got := search.SQLiteMatchQuery(`"a""b"`); got != `"a""b"` {
		t.Fatalf("quote escaping = %q", got)
	}
}

func TestHighlightExcerptEscapesAndMarks(t *testing.T) {
	text := strings.Repeat("prefix ", 30) + "alpha <script>alert(1)</script> omega " + strings.Repeat("suffix ", 40)
	excerpt := search.HighlightExcerpt(text, "alpha omega", 80)
	if strings.Contains(excerpt, "<script>") {
		t.Fatalf("excerpt contains raw script: %q", excerpt)
	}
	if !strings.Contains(excerpt, "<mark>alpha</mark>") || !strings.Contains(excerpt, "<mark>omega</mark>") {
		t.Fatalf("excerpt missing marks: %q", excerpt)
	}
	if !strings.Contains(excerpt, "&lt;script&gt;") {
		t.Fatalf("excerpt did not escape markup: %q", excerpt)
	}
	if !strings.Contains(excerpt, "…") {
		t.Fatalf("truncated excerpt missing ellipsis: %q", excerpt)
	}
	if strings.Contains(search.HighlightExcerpt("safe <b>bold</b>", "zzz", 50), "<b>") {
		t.Fatal("excerpt did not escape HTML without matches")
	}
	if terms := search.Terms(`"Hello World" -bad OR good`); len(terms) < 3 {
		t.Fatalf("Terms = %v", terms)
	}
}
