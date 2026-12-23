package web_test

import (
	"io/fs"
	"path"
	"regexp"
	"strings"
	"testing"

	"adsb-explorer/web"
)

func content(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(web.FS, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The CSP forbids inline code, and the UI must work under any path prefix.
func TestPagesAreCSPCleanAndRelative(t *testing.T) {
	inline := regexp.MustCompile(`(?i)<style|\sstyle=|\son[a-z]+=|<script(?:\s[^>]*)?>\s*[^<\s]`)
	refs := regexp.MustCompile(`(?:src|href)="([^"]*)"`)
	for _, page := range []string{"static/index.html", "static/login.html"} {
		html := content(t, page)
		if m := inline.FindString(html); m != "" {
			t.Errorf("%s: inline code %q", page, m)
		}
		for _, m := range refs.FindAllStringSubmatch(html, -1) {
			ref := m[1]
			if strings.HasPrefix(ref, "data:") {
				continue
			}
			if strings.HasPrefix(ref, "/") || strings.Contains(ref, "//") {
				t.Errorf("%s: %q is not relative", page, ref)
				continue
			}
			if _, err := fs.Stat(web.FS, path.Clean(ref)); err != nil {
				t.Errorf("%s: %q: %v", page, ref, err)
			}
		}
	}
}

func TestScripts(t *testing.T) {
	unsafe := regexp.MustCompile(`innerHTML|outerHTML|insertAdjacentHTML|document\.write|\beval\(`)
	absolute := regexp.MustCompile("(?:fetch|replace|URL)\\(\\s*['\"`]/")
	for _, name := range []string{"static/app.js", "static/lib.js", "static/login.js"} {
		js := content(t, name)
		for _, re := range []*regexp.Regexp{unsafe, absolute} {
			if m := re.FindString(js); m != "" {
				t.Errorf("%s contains %q", name, m)
			}
		}
	}
}

func TestLeafletIsVendored(t *testing.T) {
	if !strings.Contains(content(t, "static/vendor/leaflet/leaflet.js"), "1.9.4") {
		t.Error("expected Leaflet 1.9.4")
	}
	css := content(t, "static/vendor/leaflet/leaflet.css")
	for _, m := range regexp.MustCompile(`url\((images/[^)]+)\)`).FindAllStringSubmatch(css, -1) {
		if _, err := fs.Stat(web.FS, "static/vendor/leaflet/"+m[1]); err != nil {
			t.Error(err)
		}
	}
}
