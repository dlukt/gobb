package pages

import "testing"

func TestAuthorInitials(t *testing.T) {
	cases := map[string]string{
		"alice":         "A",
		"alice_smith":   "AS",
		"alice-bob":     "AB",
		"  alice  ":     "A",
		"alice.bob.car": "AB",
		"":              "?",
		"___":           "?",
	}
	for name, want := range cases {
		if got := authorInitials(name); got != want {
			t.Errorf("authorInitials(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestRankPlaceholderUsesDocumentedDefaults(t *testing.T) {
	cases := []struct {
		posts int64
		want  string
	}{
		{0, "New Member"},
		{24, "New Member"},
		{25, "Junior Member"},
		{100, "Member"},
		{250, "Senior Member"},
		{500, "Veteran"},
		{1000, "Legend"},
		{5000, "Legend"},
	}
	for _, tc := range cases {
		if got := rankPlaceholder(tc.posts); got != tc.want {
			t.Errorf("rankPlaceholder(%d) = %q, want %q", tc.posts, got, tc.want)
		}
	}
}
