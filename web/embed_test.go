package web_test

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"testing"

	"adsb-explorer/web"
)

var (
	scripts = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	srcAttr = regexp.MustCompile(`(?i)\ssrc\s*=`)
	inline  = regexp.MustCompile(`(?i)<style\b|<[a-z][^>]*\s(?:style|on[a-z]+)\s*=`)
	refs    = regexp.MustCompile(`(?i)\s(?:src|href)="([^"]*)"`)
)

// inlineCode returns the parts of a page that the CSP would refuse.
func inlineCode(html string) []string {
	found := inline.FindAllString(html, -1)
	for _, m := range scripts.FindAllStringSubmatch(html, -1) {
		if !srcAttr.MatchString(m[1]) || strings.TrimSpace(m[2]) != "" {
			found = append(found, m[0])
		}
	}
	return found
}

// Proves the checker works even when the UI is not built.
func TestInlineCodeDetection(t *testing.T) {
	for _, bad := range []string{
		`<script>a()</script>`, `<script type="module">a()</script>`, `<script src="a.js">a()</script>`,
		"<script>\n</script>", `<style>a{}</style>`, `<p style="x">`, `<body onload="a()">`,
	} {
		if len(inlineCode(bad)) == 0 {
			t.Errorf("not detected: %q", bad)
		}
	}
	good := `<meta content="on=1"><script type="module" crossorigin src="./a.js"></script><link href="./a.css">`
	if got := inlineCode(good); len(got) != 0 {
		t.Errorf("false positive: %q", got)
	}
}

func TestEmbedHasDist(t *testing.T) {
	if info, err := fs.Stat(web.FS, "dist"); err != nil || !info.IsDir() {
		t.Fatalf("dist: %v", err)
	}
}

func builtIndex(t *testing.T) string {
	t.Helper()
	b, err := fs.ReadFile(web.FS, "dist/index.html")
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("UI not built; run make web-build")
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The CSP forbids inline code, and the UI must work under any path prefix.
func TestBuiltIndex(t *testing.T) {
	html := builtIndex(t)
	if got := inlineCode(html); len(got) != 0 {
		t.Errorf("inline code: %q", got)
	}
	found := refs.FindAllStringSubmatch(html, -1)
	if len(found) == 0 {
		t.Fatal("no asset references")
	}
	for _, m := range found {
		ref := m[1]
		if strings.HasPrefix(ref, "/") || strings.Contains(ref, ":") {
			t.Errorf("%q is not relative", ref)
			continue
		}
		if _, err := fs.Stat(web.FS, path.Join("dist", ref)); err != nil {
			t.Errorf("%q: %v", ref, err)
		}
	}
}

func TestBuiltAssetsNeedNoRelaxedCSP(t *testing.T) {
	builtIndex(t)
	eval := regexp.MustCompile(`\beval\(|\bnew Function\(`)
	remote := regexp.MustCompile(`(?i)@import|url\(\s*['"]?(?:https?:)?//`)
	err := fs.WalkDir(web.FS, "dist/assets", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		var re *regexp.Regexp
		switch path.Ext(name) {
		case ".js":
			re = eval
		case ".css":
			re = remote
		default:
			return nil
		}
		b, err := fs.ReadFile(web.FS, name)
		if err != nil {
			return err
		}
		// MapLibre's worker evaluates plugin scripts this way. The app loads no
		// plugins (see TestSources) and the CSP would block it.
		if strings.HasPrefix(path.Base(name), "maplibre-gl-worker-") {
			b = []byte(strings.Replace(string(b), "globalThis.eval(", "blocked(", 1))
		}
		if m := re.Find(b); m != nil {
			t.Errorf("%s contains %q", name, m)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The 3D libraries load only when 3D is first opened.
func TestInitialBundleHasNo3DLibraries(t *testing.T) {
	html := builtIndex(t)
	static := regexp.MustCompile(`(?:\bfrom|\bimport)\s*["']\./([^"']+\.js)["']`)
	initial := map[string]string{}
	var add func(name string)
	add = func(name string) {
		if _, done := initial[name]; done {
			return
		}
		b, err := fs.ReadFile(web.FS, name)
		if err != nil {
			t.Fatal(err)
		}
		initial[name] = string(b)
		if path.Ext(name) == ".js" {
			for _, m := range static.FindAllStringSubmatch(string(b), -1) {
				add(path.Join(path.Dir(name), m[1]))
			}
		}
	}
	for _, m := range refs.FindAllStringSubmatch(html, -1) {
		if ext := path.Ext(m[1]); ext == ".js" || ext == ".css" {
			add(path.Join("dist", m[1]))
		}
	}

	markers := []string{"WebGLRenderer", "maplibregl"}
	total := 0
	for name, content := range initial {
		total += len(content)
		if path.Ext(name) != ".js" {
			continue
		}
		for _, marker := range markers {
			if strings.Contains(content, marker) {
				t.Errorf("%s contains %s", name, marker)
			}
		}
	}
	// Leaflet, Vue and the app; the 3D libraries are several times this.
	if total > 400<<10 {
		t.Errorf("initial bundle is %d bytes", total)
	}

	// The markers must still identify the libraries, or the check above proves nothing.
	lazy := ""
	if err := fs.WalkDir(web.FS, "dist/assets", func(name string, d fs.DirEntry, err error) error {
		if _, ok := initial[name]; ok || err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(web.FS, name)
		lazy += string(b)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, marker := range markers {
		if !strings.Contains(lazy, marker) {
			t.Errorf("no lazy chunk contains %s", marker)
		}
	}
}

// Holds without a build: only map3d may import the 3D libraries, and it is
// only ever imported dynamically.
func Test3DIsImportedLazily(t *testing.T) {
	libraries := regexp.MustCompile(`(?m)(?:from\s+|^import\s+|import\()['"](?:three|maplibre-gl)\b`)
	static := regexp.MustCompile(`(?m)^(?:import|export)\b[^;]*?['"][./]*map3d/(?:scene|layer|model)\.js['"]`)
	src := os.DirFS("src")
	if err := fs.WalkDir(src, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(src, name)
		if err != nil {
			return err
		}
		if !strings.HasPrefix(name, "map3d/") {
			for _, re := range []*regexp.Regexp{libraries, static} {
				if m := re.Find(b); m != nil {
					t.Errorf("src/%s: %s", name, m)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestSources(t *testing.T) {
	unsafe := regexp.MustCompile(`v-html|innerHTML|outerHTML|insertAdjacentHTML|document\.write|\beval\(|importScriptInWorkers|setRTLTextPlugin|addProtocol`)
	absolute := regexp.MustCompile("(?:fetch|URL|replaceState)\\([^)\\n]*['\"`]/")
	src := os.DirFS("src")
	components := 0
	err := fs.WalkDir(src, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if path.Ext(name) == ".vue" {
			components++
		}
		b, err := fs.ReadFile(src, name)
		if err != nil {
			return err
		}
		for _, re := range []*regexp.Regexp{unsafe, absolute} {
			if m := re.Find(b); m != nil {
				t.Errorf("src/%s contains %q", name, m)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if components == 0 {
		t.Error("no Vue components found")
	}
}
