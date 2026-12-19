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
