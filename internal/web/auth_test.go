package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	localHost  = "127.0.0.1:7878"
	publicHost = "mac.tail1234.ts.net"
)

type browser struct {
	t       *testing.T
	handler http.Handler
	host    string
	peer    string
	cookie  string
	secret  string
	headers map[string]string
}

func newBrowser(t *testing.T, s *Server) *browser {
	return &browser{t: t, handler: s.Handler(), host: localHost, peer: "127.0.0.1:50000", headers: map[string]string{}}
}

func (b *browser) origin() string {
	if b.host == publicHost {
		return "https://" + b.host
	}
	return "http://" + b.host
}

func (b *browser) do(r *http.Request) *httptest.ResponseRecorder {
	b.t.Helper()
	r.Host, r.RemoteAddr = b.host, b.peer
	if b.cookie != "" {
		r.AddCookie(&http.Cookie{Name: deviceCookie, Value: b.cookie})
	}
	if b.secret != "" {
		r.Header.Set(secretHeader, b.secret)
	}
	for k, v := range b.headers {
		if v == "" {
			r.Header.Del(k)
		} else {
			r.Header.Set(k, v)
		}
	}
	rec := httptest.NewRecorder()
	b.handler.ServeHTTP(rec, r)
	return rec
}

func (b *browser) get(path string) *httptest.ResponseRecorder {
	b.t.Helper()
	return b.do(httptest.NewRequest("GET", path, nil))
}

func (b *browser) post(path, body string) *httptest.ResponseRecorder {
	b.t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", b.origin())
	return b.do(r)
}

func (b *browser) pair(code string) *httptest.ResponseRecorder {
	b.t.Helper()
	rec := b.post("/api/pair", `{"code":"`+code+`","device":"test phone"}`)
	for _, c := range rec.Result().Cookies() {
		if c.Name == deviceCookie {
			b.cookie = c.Value
		}
	}
	var reply pairReply
	json.Unmarshal(rec.Body.Bytes(), &reply)
	b.secret = reply.Secret
	return rec
}

func newCode(t *testing.T, s *Server) string {
	t.Helper()
	code, _, err := s.access.newCode()
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func pairedBrowser(t *testing.T, s *Server) *browser {
	t.Helper()
	b := newBrowser(t, s)
	if rec := b.pair(newCode(t, s)); rec.Code != http.StatusOK || b.cookie == "" || b.secret == "" {
		t.Fatalf("pair: %d %s", rec.Code, rec.Body)
	}
	return b
}

func wantError(t *testing.T, what string, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var reply errorReply
	json.Unmarshal(rec.Body.Bytes(), &reply)
	if rec.Code != status || reply.Code != code || reply.Error == "" {
		t.Errorf("%s: got %d %s, want %d with code %q", what, rec.Code, strings.TrimSpace(rec.Body.String()), status, code)
	}
}

func publicServer(t *testing.T, login string) *Server {
	t.Helper()
	return testServer(t, Config{Addr: localHost, Host: "https://" + strings.ToUpper(publicHost) + "/", Login: login})
}

func TestNoCookieMeansNoData(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	b := newBrowser(t, s)
	wantError(t, "GET /api/version", b.get("/api/version"), http.StatusUnauthorized, codeUnpaired)
	wantError(t, "POST /api/unpair", b.post("/api/unpair", `{}`), http.StatusUnauthorized, codeUnpaired)
	wantError(t, "GET /static/app.js", b.get("/static/app.js"), http.StatusUnauthorized, codeUnpaired)
	b.cookie = "not-a-device"
	wantError(t, "a made-up cookie", b.get("/api/version"), http.StatusUnauthorized, codeUnpaired)

	page := newBrowser(t, s).get("/")
	if page.Code != http.StatusUnauthorized || !strings.Contains(page.Body.String(), "pair") ||
		!strings.HasPrefix(page.Header().Get("Content-Type"), "text/html") {
		t.Errorf("GET / with no cookie: %d %q %s", page.Code, page.Header().Get("Content-Type"), page.Body)
	}
}

func TestOpenRoutesNeedNoCookie(t *testing.T) {
	served := map[string]bool{}
	static := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { served[r.URL.Path] = true })
	text := func() []byte { return []byte("pair page") }
	s := testServer(t, Config{Addr: localHost, Pages: Pages{Static: static, Index: text, Pair: text}})
	b := newBrowser(t, s)
	for _, path := range []string{"/static/pair.js", "/static/pair.css", "/manifest.webmanifest", "/icons/icon-192.png"} {
		if rec := b.get(path); rec.Code != http.StatusOK || !served[path] {
			t.Errorf("%s: %d, served=%v", path, rec.Code, served[path])
		}
	}
	if rec := b.get("/pair?code=ABCD-EFGH"); rec.Code != http.StatusOK || rec.Body.String() != "pair page" {
		t.Errorf("/pair: %d %s", rec.Code, rec.Body)
	}
	icon := b.get("/favicon.ico")
	if icon.Code != http.StatusNoContent || icon.Body.Len() != 0 || served["/favicon.ico"] {
		t.Errorf("/favicon.ico: %d %q", icon.Code, icon.Body)
	}
	if b.get("/static/app.js"); served["/static/app.js"] {
		t.Error("a file of the app was served with no cookie")
	}
}

func TestAPairCodeWorksOneTime(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	code := newCode(t, s)
	first := newBrowser(t, s)
	rec := first.pair(strings.ToLower(strings.ReplaceAll(code, "-", " ")))
	if rec.Code != http.StatusOK {
		t.Fatalf("pair: %d %s", rec.Code, rec.Body)
	}
	cookie := rec.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Secure || cookie.MaxAge != cookieMaxAge || cookie.Path != "/" {
		t.Errorf("cookie on localhost = %+v", cookie)
	}
	if rec := first.get("/api/version"); rec.Code != http.StatusOK {
		t.Fatalf("the paired device: %d %s", rec.Code, rec.Body)
	}
	second := newBrowser(t, s)
	wantError(t, "the same code again", second.pair(code), http.StatusUnauthorized, codeUnpaired)
	if second.cookie != "" {
		t.Error("a used code gave a cookie")
	}

	data, err := os.ReadFile(AccessPath(s.cfg.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), first.cookie) || !strings.Contains(string(data), hashOf(first.cookie)) {
		t.Errorf("web.json must hold the hash and never the cookie: %s", data)
	}
	if info, _ := os.Stat(AccessPath(s.cfg.DataDir)); info.Mode().Perm() != 0o600 {
		t.Errorf("web.json mode %o", info.Mode().Perm())
	}
}

func TestAPairCodeEndsAfterFiveMinutes(t *testing.T) {
	now := time.UnixMilli(1_000_000)
	s := testServer(t, Config{Addr: localHost, Now: func() time.Time { return now }})
	code := newCode(t, s)
	now = now.Add(pairCodeLife + time.Second)
	wantError(t, "an old code", newBrowser(t, s).pair(code), http.StatusUnauthorized, codeUnpaired)
}

func TestWrongCodesAreLimited(t *testing.T) {
	now := time.UnixMilli(1_000_000)
	s := testServer(t, Config{Addr: localHost, Now: func() time.Time { return now }})
	code := newCode(t, s)
	b := newBrowser(t, s)
	for range failedPairsMax {
		wantError(t, "a wrong code", b.pair("AAAA-AAAA"), http.StatusUnauthorized, codeUnpaired)
	}
	wantError(t, "the sixth try, with the right code", b.pair(code), http.StatusTooManyRequests, codeSlowDown)
	now = now.Add(failedPairsFor + time.Second)
	if rec := b.pair(code); rec.Code != http.StatusOK {
		t.Fatalf("after the wait: %d %s", rec.Code, rec.Body)
	}
}

func TestARevokedDeviceGets401(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	b := pairedBrowser(t, s)
	other := pairedBrowser(t, s)
	devices := s.access.devices()
	if len(devices) != 2 {
		t.Fatalf("devices = %+v", devices)
	}
	if _, err := s.access.revoke(devices[0].ID); err != nil {
		t.Fatal(err)
	}
	wantError(t, "the revoked device", b.get("/api/version"), http.StatusUnauthorized, codeUnpaired)
	if rec := other.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("the other device: %d", rec.Code)
	}

	reopened := testServer(t, Config{Addr: localHost, DataDir: s.cfg.DataDir})
	other.handler = reopened.Handler()
	if rec := other.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("after a restart the paired device got %d", rec.Code)
	}
	if rec := other.post("/api/unpair", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("unpair: %d %s", rec.Code, rec.Body)
	}
	wantError(t, "after unpair", other.get("/api/version"), http.StatusUnauthorized, codeUnpaired)
}

func TestAWrongHostIsRefused(t *testing.T) {
	s := publicServer(t, "")
	b := pairedBrowser(t, s)
	for host, ok := range map[string]bool{
		localHost:            true,
		"localhost:7878":     true,
		"[::1]:7878":         true,
		publicHost:           true,
		publicHost + ":443":  true,
		"127.0.0.1:9999":     false,
		"127.0.0.1":          false,
		"evil.example":       false,
		"evil.example:7878":  false,
		"x." + publicHost:    false,
		publicHost + ":8443": false,
		"192.168.1.20:7878":  false,
	} {
		b.host = host
		rec := b.get("/api/version")
		if ok && rec.Code != http.StatusOK {
			t.Errorf("Host %s: refused with %d %s", host, rec.Code, rec.Body)
		}
		if !ok {
			wantError(t, "Host "+host, rec, http.StatusForbidden, codeForbidden)
		}
	}
	noPublic := testServer(t, Config{Addr: localHost})
	nb := pairedBrowser(t, noPublic)
	nb.host = publicHost
	wantError(t, "a public name that was never set", nb.get("/api/version"), http.StatusForbidden, codeForbidden)
}

func TestAWrongOriginIsRefused(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	b := pairedBrowser(t, s)

	b.headers["Origin"] = "https://evil.example"
	wantError(t, "POST from another site", b.post("/api/unpair", `{}`), http.StatusForbidden, codeForbidden)
	wantError(t, "GET with a foreign Origin", b.get("/api/version"), http.StatusForbidden, codeForbidden)

	b.headers["Origin"] = ""
	wantError(t, "POST with no Origin", b.post("/api/unpair", `{}`), http.StatusForbidden, codeForbidden)
	if rec := b.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("GET with no Origin: %d", rec.Code)
	}

	delete(b.headers, "Origin")
	b.headers["Content-Type"] = "text/plain"
	wantError(t, "POST as text/plain", b.post("/api/unpair", `{}`), http.StatusBadRequest, codeBadRequest)
	delete(b.headers, "Content-Type")

	b.headers["Sec-Fetch-Site"] = "cross-site"
	wantError(t, "a cross-site read", b.get("/api/version"), http.StatusForbidden, codeForbidden)
	if rec := b.get("/"); rec.Code != http.StatusOK {
		t.Errorf("a link from another site to the page: %d", rec.Code)
	}
	b.headers["Sec-Fetch-Site"] = "same-origin"
	if rec := b.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("a same-origin read: %d", rec.Code)
	}
	if s.access.devices()[0].ID == "" || len(s.access.devices()) != 1 {
		t.Errorf("a refused unpair removed the device: %+v", s.access.devices())
	}
}

func TestThePublicNameNeedsTheAllowedLoginAndASecureCookie(t *testing.T) {
	s := publicServer(t, "owner@example.com")
	b := newBrowser(t, s)
	b.host = publicHost
	code := newCode(t, s)
	wantError(t, "pair with no login header", b.pair(code), http.StatusForbidden, codeForbidden)
	b.headers[loginHeader] = "other@example.com"
	wantError(t, "pair as another login", b.pair(code), http.StatusForbidden, codeForbidden)
	b.headers[loginHeader] = "owner@example.com"
	rec := b.pair(code)
	if rec.Code != http.StatusOK {
		t.Fatalf("pair as the allowed login: %d %s", rec.Code, rec.Body)
	}
	if cookie := rec.Result().Cookies()[0]; !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie on the public name = %+v", cookie)
	}
	if rec := b.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("the allowed login: %d", rec.Code)
	}
	delete(b.headers, loginHeader)
	wantError(t, "a paired device with no login header", b.get("/api/version"), http.StatusForbidden, codeForbidden)
	b.host = localHost
	if rec := b.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("on the machine itself: %d", rec.Code)
	}
}

func TestARequestThroughAProxyIsNeverLocal(t *testing.T) {
	s := publicServer(t, "owner@example.com")
	b := newBrowser(t, s)
	b.headers[forwardedFor] = "100.64.0.7"
	code := newCode(t, s)
	wantError(t, "a proxied pair with a local Host and no login", b.pair(code), http.StatusForbidden, codeForbidden)
	b.headers[loginHeader] = "owner@example.com"
	rec := b.pair(code)
	if rec.Code != http.StatusOK {
		t.Fatalf("pair: %d %s", rec.Code, rec.Body)
	}
	if cookie := rec.Result().Cookies()[0]; !cookie.Secure {
		t.Error("a proxied request with a local Host got a cookie with no Secure flag")
	}
	b.headers[loginHeader] = "other@example.com"
	wantError(t, "another login with a local Host", b.get("/api/version"), http.StatusForbidden, codeForbidden)
	delete(b.headers, forwardedFor)
	b.headers[loginHeader] = ""
	b.headers["Tailscale-User-Name"] = "Someone"
	wantError(t, "only a Tailscale name header", b.get("/api/version"), http.StatusForbidden, codeForbidden)
}

func TestRevokeAndUnpairCloseTheStreamsOfTheDevice(t *testing.T) {
	backend := newFakeBackend()
	backend.screens["%1"] = "screen"
	s := testServer(t, Config{Addr: localHost, Backend: backend})
	t.Cleanup(s.Close)
	mine, _ := s.hub.subscribeAs("dev1")
	pane, _ := s.panes.subscribeAs("dev1", "claude:a", "%1")
	other, _ := s.hub.subscribeAs("dev2")
	nextFrame(t, mine)
	nextFrame(t, pane)
	nextFrame(t, other)
	s.dropStreams("dev1")
	if _, open := <-mine.frames; open {
		t.Error("the state stream of the revoked device stayed open")
	}
	if _, open := <-pane.frames; open {
		t.Error("the pane stream of the revoked device stayed open")
	}
	if s.panes.watching() != 0 {
		t.Error("the pane loop runs for a revoked device")
	}
	noFrame(t, other)
	s.hub.mu.Lock()
	_, listens := s.hub.listeners[other]
	s.hub.mu.Unlock()
	if !listens {
		t.Error("the other device lost its stream")
	}
}

func TestAdminCallsTakeOnlyTheAdminKey(t *testing.T) {
	s := publicServer(t, "")
	b := pairedBrowser(t, s)
	wantError(t, "a device cookie", b.get("/admin/devices"), http.StatusForbidden, codeForbidden)
	wantError(t, "a device cookie on pair", b.post("/admin/pair", `{}`), http.StatusForbidden, codeForbidden)

	b.headers["Authorization"] = "Bearer wrong"
	wantError(t, "a wrong key", b.get("/admin/devices"), http.StatusForbidden, codeForbidden)

	b.headers["Authorization"] = "Bearer " + s.adminKey
	b.host = publicHost
	wantError(t, "the key through the public name", b.get("/admin/devices"), http.StatusForbidden, codeForbidden)
	b.host = localHost
	b.headers[forwardedFor] = "100.64.0.7"
	wantError(t, "the key through a proxy", b.get("/admin/devices"), http.StatusForbidden, codeForbidden)
	delete(b.headers, forwardedFor)

	b.cookie = ""
	rec := b.get("/admin/devices")
	var devices []DeviceInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &devices); err != nil || rec.Code != http.StatusOK || len(devices) != 1 || devices[0].Name != "test phone" {
		t.Fatalf("devices: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "hash") {
		t.Errorf("the device list shows hashes: %s", rec.Body)
	}

	rec = b.post("/admin/pair", `{}`)
	var offer PairOffer
	if err := json.Unmarshal(rec.Body.Bytes(), &offer); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("pair offer: %d %s", rec.Code, rec.Body)
	}
	if offer.Link != "https://"+publicHost+"/pair?code="+offer.Code || !offer.Public || len(offer.Code) != pairCodeLength+1 {
		t.Errorf("offer = %+v", offer)
	}
	phone := newBrowser(t, s)
	phone.host = publicHost
	if rec := phone.pair(offer.Code); rec.Code != http.StatusOK {
		t.Fatalf("pair with the offered code: %d %s", rec.Code, rec.Body)
	}

	rec = b.post("/admin/revoke", `{"id":"`+devices[0].ID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
	}
	wantError(t, "revoke again", b.post("/admin/revoke", `{"id":"`+devices[0].ID+`"}`), http.StatusNotFound, codeNotFound)
}

func TestChangesAreLogged(t *testing.T) {
	var lines []string
	s := testServer(t, Config{Addr: localHost, Logf: func(format string, args ...any) { lines = append(lines, format) }})
	b := pairedBrowser(t, s)
	b.post("/api/unpair", `{}`)
	newBrowser(t, s).pair("AAAA-AAAA")
	if len(lines) != 3 {
		t.Fatalf("log lines = %q", lines)
	}
}

const (
	tailnetLogin  = "owner@example.com"
	otherMachine  = "192.168.1.50:50000"
	tailnetDevice = "100.64.0.7:50000"
)

func TestOnlyALoopbackPeerIsLocal(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	for peer, want := range map[string]bool{
		"127.0.0.1:50000":          true,
		"127.8.8.8:50000":          true,
		"[::1]:50000":              true,
		"[::ffff:127.0.0.1]:50000": true,
		otherMachine:               false,
		tailnetDevice:              false,
		"[::ffff:10.0.0.4]:50000":  false,
		"[fe80::1%en0]:50000":      false,
		"0.0.0.0:50000":            false,
		"localhost:50000":          false,
		"127.0.0.1":                false,
		"@":                        false,
		"":                         false,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host, r.RemoteAddr = localHost, peer
		if local, allowed := s.origin(r); local != want || !allowed {
			t.Errorf("peer %q with a local Host: local=%v allowed=%v, want local=%v", peer, local, allowed, want)
		}
	}
}

func TestAnotherMachineCannotPassTheLoginCheckWithAHeader(t *testing.T) {
	s := testServer(t, Config{Addr: "0.0.0.0:7878", AllowRemote: true, Host: publicHost, Login: tailnetLogin})
	paired := pairedBrowser(t, s)
	forged := map[string]map[string]string{
		"no header":              {},
		"the allowed login":      {loginHeader: tailnetLogin},
		"a login and a proxy":    {loginHeader: tailnetLogin, forwardedFor: "127.0.0.1"},
		"a proxy for this host":  {forwardedFor: "127.0.0.1"},
		"a real address for IPs": {"X-Real-Ip": "127.0.0.1", "Forwarded": "for=127.0.0.1"},
	}
	for _, peer := range []string{otherMachine, tailnetDevice} {
		for _, host := range []string{localHost, publicHost} {
			for what, headers := range forged {
				b := newBrowser(t, s)
				b.peer, b.host, b.headers = peer, host, headers
				name := peer + " to " + host + " with " + what
				wantError(t, name+": pair with a good code", b.pair(newCode(t, s)), http.StatusForbidden, codeForbidden)
				b.cookie, b.secret = paired.cookie, paired.secret
				wantError(t, name+": a paired device", b.get("/api/version"), http.StatusForbidden, codeForbidden)
			}
		}
	}
	if devices := s.access.devices(); len(devices) != 1 {
		t.Errorf("devices after the refused pairs: %+v", devices)
	}
}

func TestALoopbackPeerIsCheckedByItsHeaders(t *testing.T) {
	s := publicServer(t, tailnetLogin)
	paired := pairedBrowser(t, s)
	for _, c := range []struct {
		what    string
		host    string
		headers map[string]string
		allowed bool
	}{
		{"on the machine itself", localHost, map[string]string{}, true},
		{"through Tailscale Serve with the allowed login", publicHost, map[string]string{loginHeader: tailnetLogin, forwardedFor: "100.64.0.7"}, true},
		{"through Tailscale Serve with another login", publicHost, map[string]string{loginHeader: "other@example.com", forwardedFor: "100.64.0.7"}, false},
		{"through Tailscale Serve with no login", publicHost, map[string]string{forwardedFor: "100.64.0.7"}, false},
		{"a local Host through a proxy with no login", localHost, map[string]string{forwardedFor: "100.64.0.7"}, false},
		{"a local Host with another login", localHost, map[string]string{loginHeader: "other@example.com"}, false},
	} {
		b := newBrowser(t, s)
		b.host, b.headers, b.cookie, b.secret = c.host, c.headers, paired.cookie, paired.secret
		rec := b.get("/api/version")
		if c.allowed && rec.Code != http.StatusOK {
			t.Errorf("%s: %d %s", c.what, rec.Code, rec.Body)
		}
		if !c.allowed {
			wantError(t, c.what, rec, http.StatusForbidden, codeForbidden)
		}
	}
}

func TestTheAdminKeyFromAnotherMachineIsRefused(t *testing.T) {
	s := testServer(t, Config{Addr: "0.0.0.0:7878", AllowRemote: true})
	b := newBrowser(t, s)
	b.headers["Authorization"] = "Bearer " + s.adminKey
	if rec := b.get("/admin/devices"); rec.Code != http.StatusOK {
		t.Fatalf("the key on the machine itself: %d %s", rec.Code, rec.Body)
	}
	b.peer = otherMachine
	wantError(t, "the key from another machine", b.get("/admin/devices"), http.StatusForbidden, codeForbidden)
	wantError(t, "a pair code for another machine", b.post("/admin/pair", `{}`), http.StatusForbidden, codeForbidden)
}

func TestACookieForAnotherMachineIsAlwaysSecure(t *testing.T) {
	s := testServer(t, Config{Addr: "0.0.0.0:7878", AllowRemote: true})
	b := newBrowser(t, s)
	b.peer = otherMachine
	rec := b.pair(newCode(t, s))
	if rec.Code != http.StatusOK || !rec.Result().Cookies()[0].Secure {
		t.Errorf("a pair from another machine with a local Host: %d, cookies %+v", rec.Code, rec.Result().Cookies())
	}
}

func TestADeviceEnds90DaysAfterThePairing(t *testing.T) {
	now := time.UnixMilli(1_797_430_000_000)
	dir := t.TempDir()
	s := testServer(t, Config{Addr: localHost, DataDir: dir, Now: func() time.Time { return now }})
	old := pairedBrowser(t, s)
	now = now.Add(24 * time.Hour)
	young := pairedBrowser(t, s)

	now = now.Add(89*24*time.Hour - time.Millisecond)
	if rec := old.get("/api/version"); rec.Code != http.StatusOK {
		t.Fatalf("1 ms before 90 days: %d %s", rec.Code, rec.Body)
	}
	now = now.Add(time.Millisecond)
	wantError(t, "at 90 days", old.get("/api/version"), http.StatusUnauthorized, codeUnpaired)
	if page := old.get("/"); page.Code != http.StatusUnauthorized {
		t.Errorf("the app shell at 90 days: %d", page.Code)
	}
	if rec := young.get("/api/version"); rec.Code != http.StatusOK {
		t.Errorf("a device of 89 days: %d %s", rec.Code, rec.Body)
	}
	stored, _ := os.ReadFile(AccessPath(dir))
	if strings.Contains(string(stored), hashOf(old.cookie)) || !strings.Contains(string(stored), hashOf(young.cookie)) {
		t.Errorf("web.json after the end of 1 of 2 devices: %s", stored)
	}

	now = now.Add(400 * 24 * time.Hour)
	if devices := s.access.devices(); len(devices) != 0 {
		t.Errorf("devices that ended are listed: %+v", devices)
	}
	restarted := testServer(t, Config{Addr: localHost, DataDir: dir, Now: func() time.Time { return now }})
	young.handler = restarted.Handler()
	wantError(t, "after a restart", young.get("/api/version"), http.StatusUnauthorized, codeUnpaired)
}
