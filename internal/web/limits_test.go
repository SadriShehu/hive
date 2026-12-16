package web

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	shortLimit = 150 * time.Millisecond
	longWait   = 5 * time.Second
)

func shortLimits() serveLimits {
	limits := defaultLimits
	limits.header, limits.request, limits.answer, limits.idle, limits.event = shortLimit, 2*shortLimit, 3*shortLimit, shortLimit, shortLimit
	return limits
}

func listenWith(t *testing.T, s *Server) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := s.limits.server(s.Handler())
	go srv.Serve(listener)
	t.Cleanup(func() { srv.Close() })
	return listener.Addr().String()
}

func dial(t *testing.T, addr string) net.Conn {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(longWait))
	t.Cleanup(func() { conn.Close() })
	return conn
}

func requestHead(b *browser, method, path string, more ...string) string {
	head := []string{method + " " + path + " HTTP/1.1", "Host: " + localHost, "Cookie: " + deviceCookie + "=" + b.cookie, secretHeader + ": " + b.secret}
	return strings.Join(append(head, more...), "\r\n") + "\r\n\r\n"
}

func TestTheServerHasALimitForEachPartOfARequest(t *testing.T) {
	srv := defaultLimits.server(nil)
	if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= srv.ReadHeaderTimeout || srv.WriteTimeout <= srv.ReadTimeout || srv.IdleTimeout <= 0 || srv.MaxHeaderBytes <= 0 {
		t.Errorf("limits of the server = %+v", srv)
	}
	if s := testServer(t, Config{}); s.limits != defaultLimits || s.limits.event <= 0 || s.limits.event >= pingEvery || s.limits.streams < 2 {
		t.Errorf("limits of a new server = %+v", s.limits)
	}
}

func TestABodyThatComesTooSlowlyEndsTheRequest(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	s.limits = shortLimits()
	addr := listenWith(t, s)
	for what, path := range map[string]string{"an open route that reads the body": "/api/pair", "a refused route that never reads it": "/api/send"} {
		conn := dial(t, addr)
		began := time.Now()
		fmt.Fprint(conn, requestHead(newBrowser(t, s), "POST", path, "Origin: http://"+localHost, "Content-Type: application/json", "Content-Length: 100"))
		fmt.Fprint(conn, `{"code":`)
		answer, err := io.ReadAll(conn)
		if err != nil {
			t.Errorf("%s: the connection stayed open: %v", what, err)
		}
		if took := time.Since(began); took > longWait/2 {
			t.Errorf("%s: the connection lived %s", what, took)
		}
		if path == "/api/pair" && (!strings.HasPrefix(string(answer), "HTTP/1.1 408") || !strings.Contains(string(answer), "too long to arrive")) {
			t.Errorf("%s: %s", what, answer)
		}
	}
}

func TestSlowHeadersAndAnIdleConnectionEnd(t *testing.T) {
	s := testServer(t, Config{Addr: localHost})
	s.limits = shortLimits()
	addr := listenWith(t, s)

	slow := dial(t, addr)
	fmt.Fprint(slow, "GET /pair HTTP/1.1\r\nHost: ")
	if _, err := io.ReadAll(slow); err != nil {
		t.Errorf("headers that never end: %v", err)
	}

	idle := dial(t, addr)
	fmt.Fprint(idle, "GET /favicon.ico HTTP/1.1\r\nHost: "+localHost+"\r\n\r\n")
	if answer, err := io.ReadAll(idle); err != nil {
		t.Errorf("an idle connection: %v %s", err, answer)
	}
}

func TestEachRouteRefusesABodyThatIsTooLarge(t *testing.T) {
	s := testServer(t, Config{Addr: localHost, Backend: newFakeBackend()})
	b := pairedBrowser(t, s)
	large := `{"id":"` + strings.Repeat("x", int(defaultLimits.bodyBytes)) + `"}`
	for _, path := range []string{"/api/pair", "/api/send", "/api/keys", "/api/stop", "/api/reopen", "/api/team/say", "/api/team/read"} {
		rec := b.post(path, large)
		wantError(t, path, rec, http.StatusBadRequest, codeBadRequest)
		if !strings.Contains(rec.Body.String(), "larger than 256 KiB") {
			t.Errorf("%s: %s", path, rec.Body)
		}
	}
}

type pipeListener struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func (p *pipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-p.conns:
		return conn, nil
	case <-p.done:
		return nil, net.ErrClosed
	}
}

func (p *pipeListener) Close() error {
	p.once.Do(func() { close(p.done) })
	return nil
}

func (p *pipeListener) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 7878} }

func TestAReaderThatStopsEndsItsStream(t *testing.T) {
	for _, encoding := range []string{"identity", "gzip"} {
		t.Run(encoding, func(t *testing.T) {
			backend := newFakeBackend()
			backend.sessions = fiveSessions()
			s := testServer(t, Config{Addr: localHost, Backend: backend})
			s.limits = shortLimits()
			b := pairedBrowser(t, s)
			device := s.access.devices()[0].ID

			listener := &pipeListener{conns: make(chan net.Conn), done: make(chan struct{})}
			srv := s.limits.server(s.Handler())
			go srv.Serve(listener)
			defer srv.Close()
			browserEnd, serverEnd := net.Pipe()
			defer browserEnd.Close()
			browserEnd.SetDeadline(time.Now().Add(longWait))
			listener.conns <- serverEnd
			fmt.Fprint(browserEnd, requestHead(b, "GET", "/api/events", "Accept-Encoding: "+encoding))

			reader := bufio.NewReader(browserEnd)
			if line, err := reader.ReadString('\n'); err != nil || !strings.Contains(line, "200") {
				t.Fatalf("the stream starts with %q %v", line, err)
			}
			if s.streams.count(device) != 1 {
				t.Fatalf("open streams = %d, want 1", s.streams.count(device))
			}
			waitUntil(t, "the stream of a reader that stopped ends", func() bool { return s.streams.count(device) == 0 })
			s.hub.mu.Lock()
			left := len(s.hub.listeners)
			s.hub.mu.Unlock()
			if left != 0 {
				t.Errorf("%d listeners stay in the hub", left)
			}
		})
	}
}

func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	for began := time.Now(); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Since(began) > longWait {
			t.Fatalf("not in %s: %s", longWait, what)
		}
	}
}

func openStreamAt(t *testing.T, addr string, b *browser, path string) *http.Response {
	t.Helper()
	r, _ := http.NewRequest("GET", "http://"+addr+path, nil)
	r.Host = localHost
	r.AddCookie(&http.Cookie{Name: deviceCookie, Value: b.cookie})
	r.Header.Set(secretHeader, b.secret)
	r.Header.Set("Accept-Encoding", "gzip")
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	t.Cleanup(client.CloseIdleConnections)
	resp, err := client.Do(r)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %v %v", path, resp, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestAStreamOutlivesTheLimitsOfACall(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = fiveSessions()
	s := testServer(t, Config{Addr: localHost, Backend: backend})
	s.limits = shortLimits()
	b := pairedBrowser(t, s)
	resp := openStreamAt(t, listenWith(t, s), b, "/api/events")
	time.Sleep(s.limits.request + s.limits.answer + s.limits.idle + s.limits.event)

	backend.set(func() { backend.sessions[0].Title = "after all limits of a call" })
	s.hub.refresh()
	unpacked, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	found := make(chan bool, 1)
	go func() {
		lines := bufio.NewScanner(unpacked)
		lines.Buffer(nil, 1<<20)
		for lines.Scan() {
			if strings.Contains(lines.Text(), "after all limits of a call") {
				found <- true
				return
			}
		}
		found <- false
	}()
	select {
	case ok := <-found:
		if !ok {
			t.Error("the stream ended by a limit that is for calls")
		}
	case <-time.After(longWait):
		t.Error("the event after the limits never came")
	}
}

func TestTheOldestStreamEndsWhenADeviceOpensTooMany(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = fiveSessions()
	backend.screens["%1"] = "screen"
	s := testServer(t, Config{Addr: localHost, Backend: backend})
	s.limits.streams = 3
	b, other := pairedBrowser(t, s), pairedBrowser(t, s)
	device, otherDevice := s.access.devices()[0].ID, s.access.devices()[1].ID
	addr := listenWith(t, s)

	openStreamAt(t, addr, other, "/api/events")
	first := openStreamAt(t, addr, b, "/api/events")
	openStreamAt(t, addr, b, "/api/pane/events?id=claude:aaaaaaaa1")
	openStreamAt(t, addr, b, "/api/events")
	if got := s.streams.count(device); got != 3 {
		t.Fatalf("open streams = %d, want 3", got)
	}
	openStreamAt(t, addr, b, "/api/pane/events?id=claude:aaaaaaaa1")
	ended := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, first.Body)
		ended <- err
	}()
	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("the oldest stream broke off instead of ending: %v", err)
		}
	case <-time.After(longWait):
		t.Fatal("the oldest stream stayed open")
	}
	if got, others := s.streams.count(device), s.streams.count(otherDevice); got != 3 || others != 1 {
		t.Errorf("open streams = %d and %d, want 3 and 1", got, others)
	}
	waitUntil(t, "the hub drops the oldest stream", func() bool {
		s.hub.mu.Lock()
		defer s.hub.mu.Unlock()
		return len(s.hub.listeners) == 2
	})
}

func TestACompressedStreamThatEndsIsComplete(t *testing.T) {
	for what, end := range map[string]func(s *Server, device string){
		"the device is revoked":        func(s *Server, device string) { s.dropStreams(device) },
		"the device opens too many":    func(s *Server, device string) { s.streams.enter(device, 1, func() {}) },
		"the server stops its streams": func(s *Server, device string) { s.closeStreams() },
	} {
		backend := newFakeBackend()
		backend.sessions = fiveSessions()
		s := testServer(t, Config{Addr: localHost, Backend: backend})
		b := pairedBrowser(t, s)
		resp := openStreamAt(t, listenWith(t, s), b, "/api/events")
		unpacked, err := gzip.NewReader(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		end(s, s.access.devices()[0].ID)
		body, err := io.ReadAll(unpacked)
		if err != nil || !strings.HasPrefix(string(body), "event: state\n") {
			t.Errorf("%s: the body ends with %v after %d bytes", what, err, len(body))
		}
	}
}

func TestAnOpenStreamEndsWithItsDevice(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = fiveSessions()
	began := time.Now()
	s := testServer(t, Config{Addr: localHost, Backend: backend, Now: func() time.Time {
		return time.UnixMilli(1_797_430_000_000).Add(time.Since(began))
	}})
	b := pairedBrowser(t, s)
	s.access.mu.Lock()
	s.access.file.Devices[0].PairedAt = s.access.now().Add(shortLimit - deviceLife).UnixMilli()
	s.access.mu.Unlock()
	resp := openStreamAt(t, listenWith(t, s), b, "/api/events")
	ended := make(chan struct{})
	go func() {
		io.Copy(io.Discard, resp.Body)
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(longWait):
		t.Fatal("the stream outlived its device")
	}
	wantError(t, "the next call", b.get("/api/version"), http.StatusUnauthorized, codeUnpaired)
}

func TestAnAnswerWithASecretIsNeverCompressed(t *testing.T) {
	s := testServer(t, Config{Addr: localHost, Host: strings.Repeat("a", 60) + ".example"})
	b := newBrowser(t, s)
	b.headers["Accept-Encoding"] = "gzip"
	b.headers["Authorization"] = "Bearer " + s.adminKey
	offer := b.post("/admin/pair", `{}`)
	delete(b.headers, "Authorization")
	paired := b.post("/api/pair", `{"code":"`+decode[PairOffer](t, offer).Code+`","device":"`+strings.Repeat("a", 5_000)+`"}`)
	for what, rec := range map[string]*httptest.ResponseRecorder{"/admin/pair": offer, "/api/pair": paired} {
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "" || !json.Valid(rec.Body.Bytes()) {
			t.Errorf("%s: %d %q %s", what, rec.Code, rec.Header().Get("Content-Encoding"), rec.Body)
		}
	}
}

func TestAnEventWriterGivesUpWhenTheDeadlineFails(t *testing.T) {
	wire := httptest.NewRecorder()
	if err := newEventWriter(wire, time.Second).send(pingFrame); !errors.Is(err, http.ErrNotSupported) || wire.Body.Len() != 0 {
		t.Errorf("an event went out with no deadline: %v %q", err, wire.Body)
	}
}

func TestAStreamLeavesItsDeviceOnce(t *testing.T) {
	var streams deviceStreams
	_, end := context.WithCancel(context.Background())
	leave := streams.enter("a", 2, end)
	leave()
	leave()
	if streams.count("a") != 0 || len(streams.open) != 0 {
		t.Errorf("streams after leaving twice: %+v", streams.open)
	}
}
