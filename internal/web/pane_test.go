package web

import (
	"encoding/json"
	"testing"
	"time"
)

func testPanes(t *testing.T, backend *fakeBackend) *paneHub {
	t.Helper()
	p := newPaneHub(backend.Capture, func() time.Time { return time.UnixMilli(3_000) })
	p.every = 5 * time.Millisecond
	t.Cleanup(p.close)
	return p
}

func capturesOf(backend *fakeBackend) int {
	backend.mu.Lock()
	defer backend.mu.Unlock()
	return backend.captures
}

func TestThePaneStreamSendsTheScreenFirstThenOnlyChanges(t *testing.T) {
	backend := newFakeBackend()
	backend.screens["%1"] = "\x1b[1mAllow?\x1b[0m\n1. Yes\n2. No"
	p := testPanes(t, backend)
	l, err := p.subscribe("claude:a", "%1")
	if err != nil {
		t.Fatal(err)
	}
	event, data := nextFrame(t, l)
	var first Pane
	if err := json.Unmarshal([]byte(data), &first); err != nil || event != "pane" {
		t.Fatalf("%s %s", event, data)
	}
	want := Pane{ID: "claude:a", Text: backend.screens["%1"], Hash: paneHash(backend.screens["%1"]), Cols: 6, Rows: 3, At: 3_000}
	if first != want {
		t.Fatalf("got %+v, want %+v", first, want)
	}
	time.Sleep(40 * time.Millisecond)
	noFrame(t, l)

	backend.set(func() { backend.screens["%1"] = "done" })
	if event, data := nextFrame(t, l); event != "pane" || !json.Valid([]byte(data)) {
		t.Fatalf("%s %s", event, data)
	}
}

func TestThePaneLoopStopsWithNoWatcher(t *testing.T) {
	backend := newFakeBackend()
	backend.screens["%1"] = "screen"
	p := testPanes(t, backend)
	first, _ := p.subscribe("claude:a", "%1")
	second, _ := p.subscribe("claude:a", "%1")
	if p.watching() != 1 {
		t.Fatalf("watchers = %d, want 1 for 2 listeners of one pane", p.watching())
	}
	p.unsubscribe("claude:a", "%1", first)
	if p.watching() != 1 {
		t.Fatal("the loop stopped while a listener was left")
	}
	p.unsubscribe("claude:a", "%1", second)
	if p.watching() != 0 {
		t.Fatal("the loop runs with no listener")
	}
	time.Sleep(20 * time.Millisecond)
	before := capturesOf(backend)
	time.Sleep(40 * time.Millisecond)
	if after := capturesOf(backend); after != before {
		t.Errorf("%d captures with no watcher", after-before)
	}
}

func TestAClosedPaneSaysGoneAndEndsTheStream(t *testing.T) {
	backend := newFakeBackend()
	backend.screens["%1"] = "screen"
	p := testPanes(t, backend)
	l, _ := p.subscribe("claude:a", "%1")
	nextFrame(t, l)
	backend.set(func() { delete(backend.screens, "%1") })
	event, data := nextFrame(t, l)
	if event != "gone" || data != `{"id":"claude:a","reason":"the pane closed"}` {
		t.Fatalf("%s %s", event, data)
	}
	if _, open := <-l.frames; open {
		t.Error("the stream stayed open")
	}
	if p.watching() != 0 {
		t.Error("the watcher stayed")
	}
	if _, err := p.subscribe("claude:a", "%1"); err == nil {
		t.Error("a pane that is gone took a listener")
	}
}
