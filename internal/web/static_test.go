package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func get(t *testing.T, handler http.Handler, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, target, nil)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestIndexAndPairPageAreEmbedded(t *testing.T) {
	if !strings.Contains(string(Index()), `src="/static/app.js"`) {
		t.Fatal("index.html does not load /static/app.js")
	}
	if !strings.Contains(string(PairPage()), `src="/static/pair.js"`) {
		t.Fatal("pair.html does not load /static/pair.js")
	}
}

func TestPagesObeyTheContentSecurityPolicy(t *testing.T) {
	inlineScript := regexp.MustCompile(`(?i)<script(\s[^>]*)?>\s*[^<\s]`)
	inlineHandlerOrStyle := regexp.MustCompile(`(?i)\s(style|on[a-z]+)\s*=`)
	otherOrigin := regexp.MustCompile(`(?i)(src|href)\s*=\s*["']?(https?:)?//`)
	files, _ := fs.Sub(embedded, "static")
	pages, err := fs.Glob(files, "*.html")
	if err != nil || len(pages) < 3 {
		t.Fatalf("html pages: %v %v", pages, err)
	}
	for _, page := range pages {
		content, _ := fs.ReadFile(files, page)
		if inlineScript.Match(content) {
			t.Errorf("%s has an inline script", page)
		}
		if inlineHandlerOrStyle.Match(content) {
			t.Errorf("%s has a style or event attribute", page)
		}
		if otherOrigin.Match(content) {
			t.Errorf("%s loads a file from another origin", page)
		}
	}
}

func TestOwnScriptsNeverWriteMarkupFromText(t *testing.T) {
	forbidden := []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "dangerouslySetInnerHTML", "document.write", "eval(", "new Function", "indexedDB", "caches."}
	mayKeepTheDeviceSecret := map[string]bool{"secret.js": true, "pair.js": true}
	files, _ := fs.Sub(embedded, "static")
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || strings.HasPrefix(name, "vendor/") || !strings.HasSuffix(name, ".js") {
			return err
		}
		content, _ := fs.ReadFile(files, name)
		for _, word := range forbidden {
			if strings.Contains(string(content), word) {
				t.Errorf("%s uses %s", name, word)
			}
		}
		if strings.Contains(string(content), "localStorage") && !mayKeepTheDeviceSecret[name] {
			t.Errorf("%s uses localStorage; only the device secret is kept there", name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPairPageNeedsOnlyTheFilesServedWithNoCookie(t *testing.T) {
	allowed := map[string]bool{"/static/pair.js": true, "/static/pair.css": true, "/manifest.webmanifest": true,
		"/icons/icon.svg": true, "/icons/apple-touch-icon.png": true}
	reference := regexp.MustCompile(`(?:src|href)="([^"]+)"`)
	for _, match := range reference.FindAllStringSubmatch(string(PairPage()), -1) {
		if !allowed[match[1]] {
			t.Errorf("pair.html loads %s, which needs the cookie", match[1])
		}
	}
	files, _ := fs.Sub(embedded, "static")
	for _, name := range []string{"pair.js", "pair.css"} {
		content, _ := fs.ReadFile(files, name)
		if strings.Contains(string(content), "import") {
			t.Errorf("%s imports another file, which needs the cookie", name)
		}
	}
}

func TestStaticServesAFileWithItsTypeAndETag(t *testing.T) {
	handler := Static("")
	first := get(t, handler, "/static/app.js", nil)
	if first.Code != http.StatusOK {
		t.Fatalf("status %d", first.Code)
	}
	if got := first.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("content type %q", got)
	}
	if got := first.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("cache control %q", got)
	}
	tag := first.Header().Get("ETag")
	if tag == "" {
		t.Fatal("no ETag")
	}
	second := get(t, handler, "/static/app.js", map[string]string{"If-None-Match": tag})
	if second.Code != http.StatusNotModified || second.Body.Len() != 0 {
		t.Errorf("with the same ETag: status %d, %d bytes", second.Code, second.Body.Len())
	}
	module := get(t, handler, "/static/vendor/preact-11.3.0.mjs", nil)
	if got := module.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("content type of a module %q", got)
	}
}

func TestStaticRefusesWhatItDoesNotOwn(t *testing.T) {
	handler := Static("")
	for _, target := range []string{
		"/", "/static/", "/static/../static.go", "/static/%2e%2e/static.go", "/static//app.js",
		"/static/absent.js", "/static/vendor/VERSIONS", "/api/state", "/icons/absent.png", "/icons/../app.js",
		"/icons/", "/manifest.json",
	} {
		if code := get(t, handler, target, nil).Code; code != http.StatusNotFound {
			t.Errorf("%s: status %d, want 404", target, code)
		}
	}
	request := httptest.NewRequest(http.MethodPost, "/static/app.js", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: status %d", recorder.Code)
	}
}

func TestHomeScreenAppHasItsManifestAndIcons(t *testing.T) {
	server := testServer(t, Config{Addr: localHost})
	stranger := newBrowser(t, server)
	answer := stranger.get("/manifest.webmanifest")
	if answer.Code != http.StatusOK || answer.Header().Get("Content-Type") != "application/manifest+json" {
		t.Fatalf("manifest: status %d, type %q", answer.Code, answer.Header().Get("Content-Type"))
	}
	var manifest struct {
		StartURL string `json:"start_url"`
		Display  string `json:"display"`
		Icons    []struct{ Src, Sizes, Type string }
	}
	if err := json.Unmarshal(answer.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.StartURL != "/" || manifest.Display != "standalone" || len(manifest.Icons) != 3 {
		t.Errorf("manifest %+v", manifest)
	}
	sizes := map[string]string{"/icons/apple-touch-icon.png": "180x180"}
	for _, icon := range manifest.Icons {
		sizes[icon.Src] = icon.Sizes
	}
	for src, want := range sizes {
		icon := stranger.get(src)
		if icon.Code != http.StatusOK {
			t.Errorf("%s: status %d", src, icon.Code)
			continue
		}
		picture, err := png.DecodeConfig(icon.Body)
		if err != nil {
			t.Errorf("%s: %v", src, err)
		} else if got := fmt.Sprintf("%dx%d", picture.Width, picture.Height); got != want {
			t.Errorf("%s is %s, the manifest says %s", src, got, want)
		}
	}
	for _, page := range [][]byte{Index(), PairPage()} {
		for _, link := range []string{`rel="manifest" href="/manifest.webmanifest"`, `rel="apple-touch-icon" href="/icons/apple-touch-icon.png"`} {
			if !strings.Contains(string(page), link) {
				t.Errorf("a page does not have %s", link)
			}
		}
	}
}

func TestDevelopmentFolderIsReadFromDisk(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<p>first</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("let first"), 0o600); err != nil {
		t.Fatal(err)
	}
	assets := NewAssets(dir)
	if got := string(assets.Index()); got != "<p>first</p>" {
		t.Fatalf("index %q", got)
	}
	before := get(t, assets.Handler(), "/static/app.js", nil)
	if err := os.WriteFile(filepath.Join(dir, "app.js"), []byte("let second"), 0o600); err != nil {
		t.Fatal(err)
	}
	after := get(t, assets.Handler(), "/static/app.js", nil)
	if after.Body.String() != "let second" || after.Header().Get("ETag") == before.Header().Get("ETag") {
		t.Errorf("a changed file: body %q, ETag %s then %s", after.Body.String(), before.Header().Get("ETag"), after.Header().Get("ETag"))
	}
}

func TestVendoredFilesMatchTheirRecordedHash(t *testing.T) {
	files, _ := fs.Sub(embedded, "static")
	versions, err := fs.ReadFile(files, "vendor/VERSIONS")
	if err != nil {
		t.Fatal(err)
	}
	record := regexp.MustCompile(`file here: (\S+)\n\s+file sha256: ([0-9a-f]{64})`)
	matches := record.FindAllStringSubmatch(string(versions), -1)
	if len(matches) != 2 {
		t.Fatalf("VERSIONS records %d files, want 2", len(matches))
	}
	for _, match := range matches {
		content, err := fs.ReadFile(files, "vendor/"+match[1])
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(content)
		if hex.EncodeToString(sum[:]) != match[2] {
			t.Errorf("%s does not match the hash in VERSIONS", match[1])
		}
	}
}

func TestEmbeddedIndexIsServedWithTheContentSecurityPolicy(t *testing.T) {
	response := get(t, securityHeaders(Static("")), "/static/index.html", nil)
	if response.Code != http.StatusOK || response.Body.String() != string(Index()) {
		t.Fatalf("status %d, %d bytes", response.Code, response.Body.Len())
	}
	policy := response.Header().Get("Content-Security-Policy")
	if !strings.Contains(policy, "default-src 'self'") {
		t.Errorf("policy %q", policy)
	}
	for _, loose := range []string{"unsafe-inline", "unsafe-eval", "*"} {
		if strings.Contains(policy, loose) {
			t.Errorf("policy %q permits %s", policy, loose)
		}
	}
}

func TestIndexNeedsThePairedCookieAndCarriesThePolicy(t *testing.T) {
	server := testServer(t, Config{Addr: localHost})
	stranger := newBrowser(t, server).get("/")
	if stranger.Code != http.StatusUnauthorized || stranger.Body.String() != string(PairPage()) {
		t.Errorf("no cookie: status %d, %d bytes, want the pair page with 401", stranger.Code, stranger.Body.Len())
	}
	paired := pairedBrowser(t, server).get("/")
	if paired.Code != http.StatusOK || paired.Body.String() != string(Index()) {
		t.Fatalf("paired: status %d, %d bytes, want index.html", paired.Code, paired.Body.Len())
	}
	for _, response := range []*httptest.ResponseRecorder{stranger, paired} {
		if policy := response.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "default-src 'self'") {
			t.Errorf("policy %q", policy)
		}
	}
}

func TestOnlyTheDeviceSecretIsKeptOnTheDevice(t *testing.T) {
	files, _ := fs.Sub(embedded, "static")
	write := regexp.MustCompile(`localStorage\.setItem\(([^,]+),`)
	for _, name := range []string{"secret.js", "pair.js"} {
		content, err := fs.ReadFile(files, name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), "'hive_device_secret'") {
			t.Errorf("%s does not name the key hive_device_secret", name)
		}
		for _, match := range write.FindAllStringSubmatch(string(content), -1) {
			if match[1] != "secretKey" {
				t.Errorf("%s writes %s to localStorage", name, match[1])
			}
		}
	}
	for _, name := range []string{"api.js", "stream.js", "app.js", "pair.js"} {
		content, _ := fs.ReadFile(files, name)
		if regexp.MustCompile(`[?&](secret|device)=`).Match(content) {
			t.Errorf("%s puts a secret into a URL", name)
		}
	}
}
