package webapp

import "testing"

func TestSafeRedirectTarget(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"https://example.com/a", "https://example.com/a", true},
		{"HTTP://example.com", "http://example.com", true},
		{"example.com/path", "http://example.com/path", true},
		{"javascript://%0aalert(1)", "", false},
		{"JavaScript://example.com/%0aalert(1)", "", false},
		{"data://text/html,hi", "", false},
		{"ftp://example.com/file", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := safeRedirectTarget(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("safeRedirectTarget(%q) = (%q, %v), want (%q, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
}
