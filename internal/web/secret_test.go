package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

type apiRoute struct {
	method string
	path   string
}

var apiRoutes = []apiRoute{
	{"GET", "/api/version"},
	{"GET", "/api/state"},
	{"GET", "/api/events"},
	{"GET", "/api/pane?id=claude:1"},
	{"GET", "/api/pane/events?id=claude:1"},
	{"GET", "/api/tail?id=claude:1"},
	{"GET", "/api/team/feed?team=t1"},
	{"GET", "/api/session?id=claude:1"},
	{"GET", "/api/team/task?team=t1&n=1"},
	{"POST", "/api/send"},
	{"POST", "/api/keys"},
	{"POST", "/api/stop"},
	{"POST", "/api/reopen"},
	{"POST", "/api/team/say"},
	{"POST", "/api/team/read"},
	{"POST", "/api/unpair"},
	{"GET", "/api/a-route-of-the-future"},
	{"POST", "/api/a-route-of-the-future"},
	{"GET", "/a-route-of-the-future-outside-api"},
	{"POST", "/static/app.js"},
}

func TestAnOddPathGivesNoDataForTheCookieAlone(t *testing.T) {
	s := testServer(t, Config{Addr: localHost, Backend: &fakeBackend{}})
	b := pairedBrowser(t, s)
	if rec := b.get("/api/state"); rec.Code != http.StatusOK {
		t.Fatalf("the cookie with its secret: %d %s", rec.Code, rec.Body)
	}
	b.secret = ""
	for _, path := range []string{"//api/state", "/static/../api/state", "/static/%2e%2e/api/state", "/./api/state", "/api//state"} {
		r := httptest.NewRequest("GET", "http://"+localHost+"/", nil)
		r.URL.Path, r.URL.RawPath, r.RequestURI = path, "", path
		if decoded, err := url.PathUnescape(path); err == nil && decoded != path {
			r.URL.Path, r.URL.RawPath = decoded, path
		}
		rec := b.do(r)
		if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), "sessions") {
			t.Errorf("GET %s with the cookie and no secret: %d %s", path, rec.Code, rec.Body)
		}
	}
}

func (b *browser) call(route apiRoute) *httptest.ResponseRecorder {
	b.t.Helper()
	if route.method == "POST" {
		return b.post(route.path, `{}`)
	}
	return b.get(route.path)
}

func wantUnpairedOnEachRoute(t *testing.T, what string, b *browser) {
	t.Helper()
	for _, route := range apiRoutes {
		rec := b.call(route)
		wantError(t, what+": "+route.method+" "+route.path, rec, http.StatusUnauthorized, codeUnpaired)
		if kind := rec.Header().Get("Content-Type"); strings.HasPrefix(kind, "text/event-stream") {
			t.Errorf("%s: %s %s started a stream", what, route.method, route.path)
		}
	}
}

func TestTheCookieAloneOpensNoAPIRoute(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	b := pairedBrowser(t, s)
	if rec := b.get("/api/version"); rec.Code != http.StatusOK {
		t.Fatalf("the cookie with its secret: %d %s", rec.Code, rec.Body)
	}
	b.secret = ""
	wantUnpairedOnEachRoute(t, "no secret", b)
}

func TestAWrongSecretOpensNoAPIRoute(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	b := pairedBrowser(t, s)
	b.secret = strings.Repeat("0", len(b.secret))
	wantUnpairedOnEachRoute(t, "a made-up secret", b)
	b.secret = b.cookie
	wantUnpairedOnEachRoute(t, "the cookie as the secret", b)
}

func TestTheSecretAloneOpensNoAPIRoute(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	b := pairedBrowser(t, s)
	b.cookie = ""
	wantUnpairedOnEachRoute(t, "no cookie", b)
}

func TestTheSecretOfAnotherDeviceIsRefused(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	first, second := pairedBrowser(t, s), pairedBrowser(t, s)
	first.secret = second.secret
	wantUnpairedOnEachRoute(t, "the cookie of one device with the secret of another", first)
	if rec := second.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("the other device with its own pair: %d %s", rec.Code, rec.Body)
	}
}

func TestADevicePairedBeforeTheSecretMustPairAgain(t *testing.T) {
	dir := t.TempDir()
	const cookie = "a-cookie-from-before-the-secret"
	old := `{"devices":[{"id":"abc123","name":"old phone","hash":"` + hashOf(cookie) + `","paired_at":` + strconv.FormatInt(time.Now().UnixMilli(), 10) + `}]}`
	if err := os.WriteFile(AccessPath(dir), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s := testServer(t, Config{Addr: localHost, DataDir: dir})
	b := newBrowser(t, s)
	b.cookie = cookie
	wantUnpairedOnEachRoute(t, "no secret on the server, none sent", b)
	b.secret = cookie
	wantUnpairedOnEachRoute(t, "no secret on the server, one sent", b)
	b.secret = hashOf("")
	wantUnpairedOnEachRoute(t, "no secret on the server, the hash of nothing sent", b)
	if rec := b.pair(newCode(t, s)); rec.Code != http.StatusOK {
		t.Fatalf("pair again: %d %s", rec.Code, rec.Body)
	}
	if rec := b.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("after the new pair: %d %s", rec.Code, rec.Body)
	}
}

func TestTheAppShellNeedsTheCookieOnly(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	b := pairedBrowser(t, s)
	b.secret = ""
	rec := b.get("/")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("GET / with the cookie and no secret: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestPairKeepsOnlyHashesAndRevokeRemovesBoth(t *testing.T) {
	dir := t.TempDir()
	var logged []string
	s := testServer(t, Config{Addr: localHost, DataDir: dir, Logf: func(format string, args ...any) {
		logged = append(logged, fmt.Sprintf(format, args...))
	}})
	b := pairedBrowser(t, s)
	if len(b.secret) != 64 || b.secret == b.cookie {
		t.Fatalf("secret %q, cookie %q: want 2 different values of 64 hex characters", b.secret, b.cookie)
	}
	stored, err := os.ReadFile(AccessPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"cookie": b.cookie, "secret": b.secret} {
		if strings.Contains(string(stored), value) {
			t.Errorf("web.json holds the %s itself", name)
		}
		if strings.Contains(strings.Join(logged, "\n"), value) {
			t.Errorf("the log holds the %s", name)
		}
	}
	if !strings.Contains(string(stored), hashOf(b.secret)) || !strings.Contains(string(stored), hashOf(b.cookie)) {
		t.Fatalf("web.json has no hash of the cookie or of the secret: %s", stored)
	}

	if len(logged) == 0 {
		t.Fatal("the pair wrote no log line, so the log check proves nothing")
	}
	devices := s.access.devices()
	if _, err := s.access.revoke(devices[0].ID); err != nil {
		t.Fatal(err)
	}
	wantUnpairedOnEachRoute(t, "after revoke", b)
	stored, _ = os.ReadFile(AccessPath(dir))
	if strings.Contains(string(stored), hashOf(b.secret)) || strings.Contains(string(stored), hashOf(b.cookie)) {
		t.Errorf("web.json keeps a hash of a revoked device: %s", stored)
	}
}

func deviceIDs(s *Server) []string {
	ids := []string{}
	for _, d := range s.access.devices() {
		ids = append(ids, d.ID)
	}
	return ids
}

func TestPairingAgainReplacesTheEntryOfTheSameBrowser(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	other := pairedBrowser(t, s)
	b := pairedBrowser(t, s)
	before := deviceIDs(s)
	oldCookie, oldSecret := b.cookie, b.secret

	b.secret = ""
	if rec := b.pair(newCode(t, s)); rec.Code != http.StatusOK {
		t.Fatalf("pair again: %d %s", rec.Code, rec.Body)
	}
	after := deviceIDs(s)
	if len(after) != 2 || after[0] != before[0] || after[1] == before[1] {
		t.Fatalf("devices before %v, after %v: want the other device kept and the entry of this browser replaced", before, after)
	}
	if rec := b.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("the new pair: %d %s", rec.Code, rec.Body)
	}
	if rec := other.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("the other device: %d %s", rec.Code, rec.Body)
	}
	old := newBrowser(t, s)
	old.cookie, old.secret = oldCookie, oldSecret
	wantUnpairedOnEachRoute(t, "the replaced pair", old)
}

func TestAWrongCodeRemovesNoEntry(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	b := pairedBrowser(t, s)
	before := deviceIDs(s)
	wantError(t, "a wrong code", b.post("/api/pair", `{"code":"AAAA-AAAA","device":"x"}`), http.StatusUnauthorized, codeUnpaired)
	if after := deviceIDs(s); len(after) != 1 || after[0] != before[0] {
		t.Errorf("devices before %v, after %v", before, after)
	}
	if rec := b.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("the device after a wrong code: %d %s", rec.Code, rec.Body)
	}
}

func TestAMadeUpCookieAtPairRemovesNoEntry(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	first := pairedBrowser(t, s)
	second := newBrowser(t, s)
	second.cookie = "not-a-device"
	if rec := second.pair(newCode(t, s)); rec.Code != http.StatusOK {
		t.Fatalf("pair: %d %s", rec.Code, rec.Body)
	}
	if ids := deviceIDs(s); len(ids) != 2 {
		t.Errorf("devices %v, want 2", ids)
	}
	if rec := first.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("the first device: %d %s", rec.Code, rec.Body)
	}
}

func TestThePairPageStaysOpenForACookieWithNoSecret(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	b := pairedBrowser(t, s)
	b.secret = ""
	rec := b.get("/pair")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("GET /pair with the cookie and no secret: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}
