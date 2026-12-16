package web

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sadrishehu/hive/internal/store"
)

func testHub(t *testing.T, backend *fakeBackend) *hub {
	t.Helper()
	now := time.UnixMilli(2_000)
	h := newHub(backend, func() time.Time { return now }, nil, func(string, ...any) {})
	t.Cleanup(h.close)
	return h
}

func nextFrame(t *testing.T, l *listener) (event string, data string) {
	t.Helper()
	select {
	case frame, open := <-l.frames:
		if !open {
			t.Fatal("the stream closed")
		}
		head, body, _ := strings.Cut(strings.TrimSuffix(string(frame), "\n\n"), "\ndata: ")
		return strings.TrimPrefix(head, "event: "), body
	case <-time.After(2 * time.Second):
		t.Fatal("no event arrived")
	}
	return "", ""
}

func noFrame(t *testing.T, l *listener) {
	t.Helper()
	select {
	case frame := <-l.frames:
		t.Fatalf("an event arrived with no change: %s", frame)
	default:
	}
}

func TestANewConnectionGetsTheFullSnapshotFirst(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = []store.Session{liveSession("aaaaaaaa1", "%1", store.StatusAttention), endedSession("bbbbbbbb2")}
	backend.usages["claude:aaaaaaaa1"] = store.Usage{Model: "claude-opus-5-5"}
	h := testHub(t, backend)
	l, err := h.subscribe()
	if err != nil {
		t.Fatal(err)
	}
	event, data := nextFrame(t, l)
	var got Snapshot
	if err := json.Unmarshal([]byte(data), &got); err != nil || event != "state" {
		t.Fatalf("%s %s: %v", event, data, err)
	}
	if len(got.Sessions) != 2 || got.Counts != (Counts{Attention: 1}) || got.Teams == nil {
		t.Fatalf("snapshot = %+v", got)
	}
	live := got.Sessions[0]
	if live.ID != "claude:aaaaaaaa1" || live.ShortID != "claude:aaaaaaaa" || live.Model != "claude-opus-5-5" || !live.Live ||
		!live.HasPane || live.Folder != "aaaaaaaa1" || !live.Actions.Send.OK || live.Actions.Send.Reopens ||
		!live.Actions.Keys.OK || !live.Actions.Stop.OK || live.Actions.Reopen.OK || live.Actions.Reopen.Reason == "" {
		t.Errorf("live session = %+v", live)
	}
	ended := got.Sessions[1]
	if ended.Live || ended.HasPane || !ended.Actions.Send.OK || !ended.Actions.Send.Reopens || ended.Actions.Keys.OK ||
		ended.Actions.Stop.OK || !ended.Actions.Reopen.OK {
		t.Errorf("ended session = %+v", ended)
	}
	noFrame(t, l)

	second, err := h.subscribe()
	if err != nil {
		t.Fatal(err)
	}
	if event, again := nextFrame(t, second); event != "state" || again != data {
		t.Errorf("the second connection got %s %s", event, again)
	}
}

func TestNoEventWhenNothingChangedAndOneAfterAChange(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = []store.Session{liveSession("aaaaaaaa1", "%1", store.StatusWorking)}
	h := testHub(t, backend)
	l, _ := h.subscribe()
	nextFrame(t, l)
	for range 3 {
		if err := h.refresh(); err != nil {
			t.Fatal(err)
		}
	}
	noFrame(t, l)

	backend.set(func() { backend.sessions[0].Title = "a new title" })
	h.refresh()
	event, data := nextFrame(t, l)
	if event != "change" || !strings.Contains(data, "a new title") {
		t.Fatalf("%s %s", event, data)
	}
	noFrame(t, l)
}

func TestAttentionIsAnnouncedOnceAndNotForWhatAlreadyWaited(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = []store.Session{liveSession("aaaaaaaa1", "%1", store.StatusAttention), liveSession("bbbbbbbb2", "%2", store.StatusWorking)}
	h := testHub(t, backend)
	l, _ := h.subscribe()
	nextFrame(t, l)
	h.refresh()
	noFrame(t, l)

	backend.set(func() { backend.sessions[1].Status = store.StatusAttention; backend.sessions[1].StatusAt = 1_500 })
	h.refresh()
	if event, _ := nextFrame(t, l); event != "change" {
		t.Fatalf("first event = %s", event)
	}
	event, data := nextFrame(t, l)
	if event != "attention" || data != `{"id":"claude:bbbbbbbb2","tool":"claude","title":"title of bbbbbbbb2","at":1500}` {
		t.Fatalf("%s %s", event, data)
	}
	h.refresh()
	noFrame(t, l)
}

func TestNewChannelMessagesArriveAsAFeedEvent(t *testing.T) {
	backend := newFakeBackend()
	backend.teams.Teams = []store.Team{{ID: "t1", Name: "api", Status: store.TeamActive, CreatedBy: "claude:aaaaaaaa1"}}
	backend.teams.Unread = map[string]int{"t1": 1}
	backend.feeds["t1"] = []store.Message{{ID: 7, TeamID: "t1", From: "lead", Body: "old", Kind: "post", At: 5}}
	h := testHub(t, backend)
	l, _ := h.subscribe()
	_, data := nextFrame(t, l)
	if !strings.Contains(data, `"last_message_id":7`) || !strings.Contains(data, `"parent_id":"claude:aaaaaaaa1"`) || !strings.Contains(data, `"unread":1`) {
		t.Fatalf("team in the snapshot: %s", data)
	}
	backend.set(func() {
		backend.feeds["t1"] = append(backend.feeds["t1"], store.Message{ID: 8, TeamID: "t1", From: "server", To: "all", Body: "new", Kind: "say", At: 6})
	})
	h.refresh()
	if event, _ := nextFrame(t, l); event != "change" {
		t.Fatalf("first event = %s", event)
	}
	event, data := nextFrame(t, l)
	if event != "feed" || data != `{"team":"t1","messages":[{"id":8,"from":"server","to":"all","body":"new","kind":"say","at":6}]}` {
		t.Fatalf("%s %s", event, data)
	}
}

func TestASlowListenerIsDropped(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = []store.Session{liveSession("aaaaaaaa1", "%1", store.StatusWorking)}
	h := testHub(t, backend)
	slow, _ := h.subscribe()
	quick, _ := h.subscribe()
	for i := range listenerBuffer + 2 {
		backend.set(func() { backend.sessions[0].StatusAt = int64(2_000 + i) })
		h.refresh()
		nextFrame(t, quick)
	}
	h.mu.Lock()
	_, slowListens := h.listeners[slow]
	_, quickListens := h.listeners[quick]
	h.mu.Unlock()
	if slowListens || !quickListens {
		t.Fatalf("slow listens=%v, quick listens=%v", slowListens, quickListens)
	}
	drained := 0
	for range slow.frames {
		drained++
	}
	if drained != listenerBuffer {
		t.Errorf("the slow listener held %d frames, want %d and then a closed stream", drained, listenerBuffer)
	}
}

func TestCloseEndsEachStream(t *testing.T) {
	backend := newFakeBackend()
	h := testHub(t, backend)
	l, _ := h.subscribe()
	nextFrame(t, l)
	h.close()
	if _, open := <-l.frames; open {
		t.Error("the stream stayed open")
	}
	if _, err := h.subscribe(); err == nil {
		t.Error("a closed hub took a listener")
	}
}

func TestTheVersionWatchSeesWritesOfOthersOnAReadOnlyHandle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hive.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	watch, err := openVersionWatch(path)
	if err != nil {
		t.Fatal(err)
	}
	defer watch.close()
	if watch.changed() {
		t.Fatal("changed with no write")
	}
	if err := st.Upsert(liveSession("aaaaaaaa1", "%1", store.StatusWorking)); err != nil {
		t.Fatal(err)
	}
	if !watch.changed() {
		t.Fatal("a write of another connection went unseen")
	}
	if watch.changed() {
		t.Fatal("changed two times for one write")
	}
	if err := st.SetStatus("claude:aaaaaaaa1", store.StatusIdle, 2_000); err != nil {
		t.Fatal(err)
	}
	watch.rebase()
	if watch.changed() {
		t.Fatal("changed after rebase")
	}
}

func TestTheStreamOverARealConnectionEndsFastOnShutdown(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = []store.Session{liveSession("aaaaaaaa1", "%1", store.StatusWorking)}
	s := testServer(t, Config{Addr: "127.0.0.1:0", Backend: backend})
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan State, 1)
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx, func(st State) { ready <- st }) }()
	state := <-ready

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	pair, _ := http.NewRequest("POST", state.URL()+"/api/pair", strings.NewReader(`{"code":"`+newCode(t, s)+`","device":"test"}`))
	pair.Header.Set("Content-Type", "application/json")
	pair.Header.Set("Origin", state.URL())
	paired, err := client.Do(pair)
	if err != nil || paired.StatusCode != http.StatusOK {
		t.Fatalf("pair: %v %v", paired, err)
	}
	var issued pairReply
	json.NewDecoder(paired.Body).Decode(&issued)
	paired.Body.Close()

	events, _ := http.NewRequest("GET", state.URL()+"/api/events", nil)
	events.Header.Set(secretHeader, issued.Secret)
	resp, err := client.Do(events)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	reader := bufio.NewReader(resp.Body)
	first, _ := reader.ReadString('\n')
	second, _ := reader.ReadString('\n')
	if first != "event: state\n" || !strings.HasPrefix(second, `data: {"at":`) || !strings.Contains(second, "claude:aaaaaaaa1") {
		t.Fatalf("first event: %q %q", first, second)
	}

	stopped := time.Now()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown waited for the open stream")
	}
	if took := time.Since(stopped); took > 2*time.Second {
		t.Errorf("shutdown took %s with an open stream", took)
	}
}

func TestAFailedRefreshWaitsForTheNextTick(t *testing.T) {
	backend := newFakeBackend()
	backend.fail = errors.New("tmux is gone")
	now := time.UnixMilli(50_000)
	h := newHub(backend, func() time.Time { return now }, nil, func(string, ...any) {})
	t.Cleanup(h.close)
	for range 5 {
		h.step(context.Background())
	}
	if backend.refreshes != 1 {
		t.Fatalf("%d refreshes within one interval after a failure, want 1", backend.refreshes)
	}
	now = now.Add(unwatchedEvery)
	h.step(context.Background())
	if backend.refreshes != 2 {
		t.Fatalf("%d refreshes after the interval, want 2", backend.refreshes)
	}
}
