package shortener

import "testing"

func TestNormalizeURLSchemes(t *testing.T) {
	ok := map[string]string{
		"https://Example.com/a/":  "https://example.com/a",
		"http://example.com":      "http://example.com",
		"HTTPS://example.com/x":   "https://example.com/x",
		"example.com/path":        "https://example.com/path",
		"  https://example.com  ": "https://example.com",
	}
	for in, want := range ok {
		got, err := NormalizeURL(in)
		if err != nil || got != want {
			t.Errorf("NormalizeURL(%q) = (%q, %v), want %q", in, got, err, want)
		}
	}

	bad := []string{
		"",
		"javascript://%0aalert(document.cookie)",
		"JavaScript://example.com/%0aalert(1)",
		"javascript:alert(1)",
		"data://text/html;base64,PHNjcmlwdD4=",
		"file:///etc/passwd",
		"ftp://example.com/file",
		"vbscript://example.com",
		"https://",
	}
	for _, in := range bad {
		if got, err := NormalizeURL(in); err == nil {
			t.Errorf("NormalizeURL(%q) = %q, want error", in, got)
		}
	}
}
