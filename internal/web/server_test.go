package web

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	IsServeProcess = func(pid int) bool { return pid == os.Getpid() }
	os.Exit(m.Run())
}

func testServer(t *testing.T, cfg Config) *Server {
	t.Helper()
	if cfg.DataDir == "" {
		cfg.DataDir = t.TempDir()
	}
	if cfg.Version == "" {
		cfg.Version = "1.2.3"
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestVersionSaysWhatRuns(t *testing.T) {
	started := time.UnixMilli(1_797_430_000_000)
	s := testServer(t, Config{Now: func() time.Time { return started }})
	rec := pairedBrowser(t, s).get("/api/version")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var got versionReply
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got != (versionReply{Version: "1.2.3", StartedAt: started.UnixMilli(), API: APIVersion}) {
		t.Fatalf("got %+v", got)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.HasPrefix(csp, "default-src 'self'") {
		t.Errorf("Content-Security-Policy = %q", csp)
	}
}

func TestOnlyLoopbackAddressesAreAcceptedWithoutTheLongFlag(t *testing.T) {
	for _, c := range []struct {
		addr        string
		allowRemote bool
		refused     string
	}{
		{"127.0.0.1:7878", false, ""},
		{"localhost:7878", false, ""},
		{"[::1]:7878", false, ""},
		{"127.0.0.1:0", false, ""},
		{"0.0.0.0:7878", false, "--" + RemoteFlag},
		{":7878", false, "--" + RemoteFlag},
		{"192.168.1.20:7878", false, "--" + RemoteFlag},
		{"100.64.0.1:7878", false, "--" + RemoteFlag},
		{"example.com:7878", false, "--" + RemoteFlag},
		{"0.0.0.0:7878", true, ""},
		{"127.0.0.1", false, "isn't an address"},
		{"127.0.0.1:http", false, "isn't a port"},
	} {
		err := ValidateAddr(c.addr, c.allowRemote)
		switch {
		case c.refused == "" && err != nil:
			t.Errorf("%s: refused: %v", c.addr, err)
		case c.refused != "" && (err == nil || !strings.Contains(err.Error(), c.refused)):
			t.Errorf("%s: got %v, want a refusal with %q", c.addr, err, c.refused)
		}
	}
	if _, err := New(Config{Addr: "0.0.0.0:7878", DataDir: t.TempDir()}); err == nil {
		t.Error("New accepted 0.0.0.0")
	}
}

func TestStateFileIsPrivateAndRoundTrips(t *testing.T) {
	path := StatePath(t.TempDir())
	want := State{PID: os.Getpid(), Addr: "127.0.0.1:7878", Version: "1.2.3", StartedAt: 42, AdminKey: "k"}
	if err := WriteState(path, want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %o, want 600", info.Mode().Perm())
	}
	got, found, err := RunningState(path)
	if err != nil || !found || got != want {
		t.Fatalf("got %+v, %v, %v", got, found, err)
	}
	if got.URL() != "http://127.0.0.1:7878" {
		t.Errorf("URL = %q", got.URL())
	}
}

func TestStateOfADeadServerIsRemoved(t *testing.T) {
	path := StatePath(t.TempDir())
	if _, found, err := RunningState(path); found || err != nil {
		t.Fatalf("no file: %v, %v", found, err)
	}
	if err := WriteState(path, State{PID: deadPID(t), Addr: "127.0.0.1:7878"}); err != nil {
		t.Fatal(err)
	}
	if _, found, err := RunningState(path); found || err != nil {
		t.Fatalf("dead pid: %v, %v", found, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the stale file stayed: %v", err)
	}
}

func deadPID(t *testing.T) int {
	t.Helper()
	for pid := 4_000_000; pid < 4_000_100; pid++ {
		if !processAlive(pid) {
			return pid
		}
	}
	t.Skip("no free pid found")
	return 0
}

func TestRunWritesItsStateServesAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	s := testServer(t, Config{Addr: "127.0.0.1:0", DataDir: dir})
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan State, 1)
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx, func(st State) { ready <- st }) }()
	state := <-ready
	if state.PID != os.Getpid() || len(state.AdminKey) != 64 {
		t.Fatalf("state = %+v", state)
	}
	onDisk, found, err := RunningState(StatePath(dir))
	if err != nil || !found || onDisk != state {
		t.Fatalf("on disk %+v, %v, %v", onDisk, found, err)
	}
	resp, err := http.Get(state.URL() + "/api/version")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d with no cookie, want 401", resp.StatusCode)
	}
	if devices, err := NewAdmin(state).Devices(); err != nil || len(devices) != 0 {
		t.Fatalf("admin devices over the real listener: %v, %v", devices, err)
	}

	second := testServer(t, Config{Addr: state.Addr, DataDir: dir})
	err = second.Run(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "already runs at "+state.URL()) || !strings.Contains(err.Error(), "hive serve stop") {
		t.Fatalf("second instance: %v", err)
	}
	if _, found, _ := RunningState(StatePath(dir)); !found {
		t.Fatal("the second instance removed the state of the first")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run: %v", err)
	}
	if _, err := os.Stat(StatePath(dir)); !os.IsNotExist(err) {
		t.Errorf("the state file stayed after shutdown: %v", err)
	}
}

func TestAPortHeldByAnotherProgramIsNamed(t *testing.T) {
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	s := testServer(t, Config{Addr: other.Addr().String()})
	err = s.Run(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "in use by another program") {
		t.Fatalf("got %v", err)
	}
}
