package web

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sadrishehu/hive/internal/store"
)

func nextChange(t *testing.T, l *listener) Change {
	t.Helper()
	event, data := nextFrame(t, l)
	var change Change
	if err := json.Unmarshal([]byte(data), &change); err != nil || event != "change" {
		t.Fatalf("%s %s: %v", event, data, err)
	}
	return change
}

func fiveSessions() []store.Session {
	return []store.Session{
		liveSession("aaaaaaaa1", "%1", store.StatusWorking), liveSession("bbbbbbbb2", "%2", store.StatusIdle),
		liveSession("cccccccc3", "%3", store.StatusIdle), endedSession("dddddddd4"), endedSession("eeeeeeee5"),
	}
}

func TestAChangeOfOneSessionSendsOneSession(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = fiveSessions()
	backend.teams.Teams = []store.Team{{ID: "t1", Name: "api", Status: store.TeamActive}}
	h := testHub(t, backend)
	l, _ := h.subscribe()
	nextFrame(t, l)

	backend.set(func() { backend.sessions[2].Title = "a new title" })
	h.refresh()
	change := nextChange(t, l)
	if len(change.Sessions) != 1 || change.Sessions[0].ID != "claude:cccccccc3" || change.Sessions[0].Title != "a new title" {
		t.Fatalf("sessions of the change = %+v", change.Sessions)
	}
	if change.SessionIDs != nil || change.RemovedSessions != nil || change.Teams != nil || change.TeamIDs != nil || change.RemovedTeams != nil {
		t.Errorf("the change says more than 1 session: %+v", change)
	}
	if change.Counts != (Counts{Working: 1, Idle: 2}) || change.At == 0 {
		t.Errorf("counts %+v, at %d", change.Counts, change.At)
	}
	noFrame(t, l)
}

func TestASessionThatMovesComesWithTheNewOrder(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = fiveSessions()
	h := testHub(t, backend)
	l, _ := h.subscribe()
	_, data := nextFrame(t, l)
	var state Snapshot
	json.Unmarshal([]byte(data), &state)
	last := state.Sessions[len(state.Sessions)-1].ID

	backend.set(func() {
		for i := range backend.sessions {
			if backend.sessions[i].ID == last {
				backend.sessions[i].UpdatedAt = 1_900
			}
		}
	})
	h.refresh()
	change := nextChange(t, l)
	if len(change.Sessions) != 1 || change.Sessions[0].ID != last || change.RemovedSessions != nil {
		t.Fatalf("after newer work in the last session: %+v", change)
	}
	before := idsIn(state.Sessions, sessionID)
	if len(change.SessionIDs) != 5 || slices.Equal(change.SessionIDs, before) || slices.Index(change.SessionIDs, last) >= 4 {
		t.Errorf("the order = %v, before %v: want %s moved up", change.SessionIDs, before, last)
	}
}

func TestARemovedSessionIsNamedAndANewOneComesWithTheOrder(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = fiveSessions()
	h := testHub(t, backend)
	l, _ := h.subscribe()
	nextFrame(t, l)

	backend.set(func() { backend.sessions = append(backend.sessions[:3], backend.sessions[4]) })
	h.refresh()
	change := nextChange(t, l)
	if len(change.RemovedSessions) != 1 || change.RemovedSessions[0] != "claude:dddddddd4" || len(change.Sessions) != 0 {
		t.Fatalf("after a session left: %+v", change)
	}
	if len(change.SessionIDs) != 4 || slices.Contains(change.SessionIDs, "claude:dddddddd4") {
		t.Errorf("order after a session left = %v", change.SessionIDs)
	}

	backend.set(func() {
		backend.sessions = append(backend.sessions, liveSession("ffffffff6", "%6", store.StatusWorking))
	})
	h.refresh()
	change = nextChange(t, l)
	if len(change.Sessions) != 1 || change.Sessions[0].ID != "claude:ffffffff6" || len(change.RemovedSessions) != 0 || len(change.SessionIDs) != 5 {
		t.Fatalf("after a session came: %+v", change)
	}
}

func TestAFailedReadOfTheUsagesChangesNothing(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = fiveSessions()
	backend.usages["claude:aaaaaaaa1"] = store.Usage{Model: "claude-opus-5-5"}
	h := testHub(t, backend)
	l, _ := h.subscribe()
	nextFrame(t, l)

	backend.set(func() { backend.noUsages = errors.New("database is locked") })
	h.refresh()
	noFrame(t, l)
	if model := h.current().Sessions[0].Model; model != "claude-opus-5-5" {
		t.Errorf("the model after a failed read = %q", model)
	}
	backend.set(func() {
		backend.noUsages = nil
		backend.usages = map[string]store.Usage{"claude:aaaaaaaa1": {Model: "claude-fable-5-2"}}
	})
	h.refresh()
	if change := nextChange(t, l); len(change.Sessions) != 1 || change.Sessions[0].Model != "claude-fable-5-2" {
		t.Errorf("after a good read: %+v", change)
	}
}

func TestAChangedTaskSendsOneTeamAndARemovedTeamIsNamed(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = fiveSessions()
	backend.teams.Teams = []store.Team{{ID: "t1", Name: "api", Status: store.TeamActive}, {ID: "t2", Name: "web", Status: store.TeamActive}}
	backend.teams.Tasks = []store.Task{{TeamID: "t1", N: 1, Title: "one", Status: "open"}, {TeamID: "t2", N: 1, Title: "two", Status: "open"}}
	h := testHub(t, backend)
	l, _ := h.subscribe()
	nextFrame(t, l)

	backend.set(func() { backend.teams.Tasks[1].Status = "done" })
	h.refresh()
	change := nextChange(t, l)
	if len(change.Teams) != 1 || change.Teams[0].ID != "t2" || change.Teams[0].Tasks[0].Status != "done" || change.Sessions != nil || change.TeamIDs != nil {
		t.Fatalf("after a task changed: %+v", change)
	}

	backend.set(func() { backend.teams.Teams = backend.teams.Teams[:1] })
	h.refresh()
	change = nextChange(t, l)
	if len(change.RemovedTeams) != 1 || change.RemovedTeams[0] != "t2" || len(change.TeamIDs) != 1 || change.Teams != nil {
		t.Fatalf("after a team left: %+v", change)
	}
}

func TestAConnectionAfterChangesGetsTheFullStateOfNow(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = fiveSessions()
	h := testHub(t, backend)
	first, _ := h.subscribe()
	nextFrame(t, first)
	backend.set(func() { backend.sessions[0].Title = "the title of now" })
	h.refresh()
	nextChange(t, first)

	second, _ := h.subscribe()
	event, data := nextFrame(t, second)
	var state Snapshot
	if err := json.Unmarshal([]byte(data), &state); err != nil || event != "state" {
		t.Fatalf("%s %s: %v", event, data, err)
	}
	if len(state.Sessions) != 5 || state.Sessions[0].Title != "the title of now" {
		t.Fatalf("the state of the new connection = %+v", state.Sessions)
	}
	noFrame(t, second)
}

func TestLongTextsAreCutInTheStateAndFullInTheReadCalls(t *testing.T) {
	longLine := strings.Repeat("å", 300)
	prompt := "first line of the prompt\nsecond line\nthird line"
	backend := newFakeBackend()
	backend.sessions = []store.Session{liveSession("aaaaaaaa1", "%1", store.StatusIdle), liveSession("bbbbbbbb2", "%2", store.StatusIdle),
		liveSession("cccccccc3", "%3", store.StatusIdle)}
	backend.sessions[0].LastPrompt = prompt
	backend.sessions[1].LastPrompt = longLine
	backend.sessions[2].LastPrompt = "short"
	if line, more := firstLine("\n\n  pasted after 2 empty lines\nand more"); line != "pasted after 2 empty lines" || !more {
		t.Errorf("a text that starts with line breaks: %q more=%v", line, more)
	}
	if line, more := firstLine(" \n "); line != "" || !more {
		t.Errorf("a text of white space only: %q more=%v", line, more)
	}
	backend.teams.Teams = []store.Team{{ID: "t1", Name: "api", Status: store.TeamActive, Goal: "goal line 1\ngoal line 2"}}
	backend.teams.Tasks = []store.Task{{TeamID: "t1", N: 4, Title: "four", Body: "body line 1\r\nbody line 2", Status: "open"}}
	s := testServer(t, Config{Addr: localHost, Backend: backend})
	b := pairedBrowser(t, s)

	var state Snapshot
	json.Unmarshal(b.get("/api/state").Body.Bytes(), &state)
	first, second, third := state.Sessions[0], state.Sessions[1], state.Sessions[2]
	if first.LastPrompt != "first line of the prompt" || !first.LastPromptMore {
		t.Errorf("a prompt of 3 lines: %q more=%v", first.LastPrompt, first.LastPromptMore)
	}
	if second.LastPrompt != strings.Repeat("å", 200) || !second.LastPromptMore {
		t.Errorf("a long line: %d characters, more=%v", len([]rune(second.LastPrompt)), second.LastPromptMore)
	}
	if third.LastPrompt != "short" || third.LastPromptMore {
		t.Errorf("a short prompt: %q more=%v", third.LastPrompt, third.LastPromptMore)
	}
	task := state.Teams[0].Tasks[0]
	if task.Body != "body line 1" || !task.BodyMore || state.Teams[0].Goal != "goal line 1\ngoal line 2" {
		t.Errorf("task body %q more=%v, goal %q", task.Body, task.BodyMore, state.Teams[0].Goal)
	}

	var full Session
	rec := b.get("/api/session?id=claude:aaaaaaaa1")
	json.Unmarshal(rec.Body.Bytes(), &full)
	if rec.Code != http.StatusOK || full.LastPrompt != prompt || full.LastPromptMore || full.ID != "claude:aaaaaaaa1" {
		t.Errorf("GET /api/session: %d %+v", rec.Code, full)
	}
	var fullTask Task
	rec = b.get("/api/team/task?team=t1&n=4")
	json.Unmarshal(rec.Body.Bytes(), &fullTask)
	if rec.Code != http.StatusOK || fullTask.Body != "body line 1\r\nbody line 2" || fullTask.BodyMore || fullTask.N != 4 {
		t.Errorf("GET /api/team/task: %d %+v", rec.Code, fullTask)
	}
	backend.set(func() {
		backend.sessions[0].UpdatedAt, backend.sessions[0].StatusAt, backend.sessions[0].PID, backend.sessions[0].Pane = 1, 1, 0, ""
	})
	s.hub.refresh()
	json.Unmarshal(b.get("/api/state").Body.Bytes(), &state)
	rec = b.get("/api/session?id=claude:aaaaaaaa1")
	json.Unmarshal(rec.Body.Bytes(), &full)
	if len(state.Sessions) != 2 || rec.Code != http.StatusOK || full.LastPrompt != prompt {
		t.Errorf("a session older than 24 hours: %d in the recent view, GET /api/session: %d %+v", len(state.Sessions), rec.Code, full)
	}
	wantError(t, "an unknown session", b.get("/api/session?id=claude:nobody"), http.StatusNotFound, codeNotFound)
	wantError(t, "an unknown task", b.get("/api/team/task?team=t1&n=5"), http.StatusNotFound, codeNotFound)
	wantError(t, "an unknown team", b.get("/api/team/task?team=t9&n=4"), http.StatusNotFound, codeNotFound)
}

func TestALargeJSONAnswerIsCompressedOnlyWhenTheBrowserAsks(t *testing.T) {
	backend := newFakeBackend()
	for _, id := range []string{"aaaaaaaa1", "bbbbbbbb2", "cccccccc3", "dddddddd4"} {
		ended := endedSession(id)
		ended.UpdatedAt = time.Now().UnixMilli()
		backend.sessions = append(backend.sessions, ended)
	}
	s := testServer(t, Config{Addr: localHost, Backend: backend})
	b := pairedBrowser(t, s)

	plain := b.get("/api/state")
	if plain.Header().Get("Content-Encoding") != "" || !json.Valid(plain.Body.Bytes()) || plain.Body.Len() <= compressAbove {
		t.Fatalf("with no Accept-Encoding: %q, %d bytes", plain.Header().Get("Content-Encoding"), plain.Body.Len())
	}
	plainBody := plain.Body.String()

	b.headers["Accept-Encoding"] = "gzip, deflate, br"
	packed := b.get("/api/state")
	if packed.Header().Get("Content-Encoding") != "gzip" || !strings.Contains(packed.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatalf("with gzip asked: headers %v", packed.Header())
	}
	if packed.Body.Len() >= len(plainBody) {
		t.Errorf("the compressed answer has %d bytes, the plain one %d", packed.Body.Len(), len(plainBody))
	}
	reader, err := gzip.NewReader(packed.Body)
	if err != nil {
		t.Fatal(err)
	}
	unpacked, _ := io.ReadAll(reader)
	var first, second Snapshot
	json.Unmarshal([]byte(plainBody), &first)
	json.Unmarshal(unpacked, &second)
	first.At, second.At = 0, 0
	if hashOfPart(first) != hashOfPart(second) || len(second.Sessions) != 4 {
		t.Errorf("the compressed answer holds other data: %s", unpacked)
	}

	small := b.get("/api/version")
	if small.Header().Get("Content-Encoding") != "" || !json.Valid(small.Body.Bytes()) {
		t.Errorf("a small answer: %q %s", small.Header().Get("Content-Encoding"), small.Body)
	}
	b.headers["Accept-Encoding"] = "gzip;q=0, identity"
	if refused := b.get("/api/state"); refused.Header().Get("Content-Encoding") != "" {
		t.Errorf("gzip with q=0 was compressed")
	}
}

type wire struct {
	t      *testing.T
	server *httptest.Server
	client *http.Client
	cookie *http.Cookie
	secret string
}

func newWire(t *testing.T, s *Server) *wire {
	t.Helper()
	server := httptest.NewServer(s.Handler())
	t.Cleanup(server.Close)
	w := &wire{t: t, server: server, client: &http.Client{Transport: &http.Transport{DisableCompression: true}}}
	t.Cleanup(w.client.CloseIdleConnections)
	pair, _ := http.NewRequest("POST", server.URL+"/api/pair", strings.NewReader(`{"code":"`+newCode(t, s)+`","device":"wire"}`))
	pair.Host = localHost
	pair.Header.Set("Content-Type", "application/json")
	pair.Header.Set("Origin", "http://"+localHost)
	resp, err := w.client.Do(pair)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("pair: %v %v", resp, err)
	}
	defer resp.Body.Close()
	var issued pairReply
	json.NewDecoder(resp.Body).Decode(&issued)
	w.secret = issued.Secret
	for _, c := range resp.Cookies() {
		if c.Name == deviceCookie {
			w.cookie = c
		}
	}
	return w
}

func (w *wire) open(path string, withGzip bool) *http.Response {
	w.t.Helper()
	r, _ := http.NewRequest("GET", w.server.URL+path, nil)
	r.Host = localHost
	r.AddCookie(w.cookie)
	r.Header.Set(secretHeader, w.secret)
	if withGzip {
		r.Header.Set("Accept-Encoding", "gzip")
	}
	resp, err := w.client.Do(r)
	if err != nil || resp.StatusCode != http.StatusOK {
		w.t.Fatalf("GET %s: %v %v", path, resp, err)
	}
	w.t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestACompressedStreamGivesEachEventAtOnce(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = fiveSessions()
	now := time.Now().UnixMilli()
	for i := range backend.sessions {
		backend.sessions[i].UpdatedAt, backend.sessions[i].StatusAt = now, now
	}
	s := testServer(t, Config{Addr: localHost, Backend: backend})
	resp := newWire(t, s).open("/api/events", true)
	if resp.Header.Get("Content-Encoding") != "gzip" || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream headers: %v", resp.Header)
	}
	unpacked, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	lines := make(chan string, 16)
	go func() {
		scanner := bufio.NewScanner(unpacked)
		scanner.Buffer(make([]byte, 1<<20), 1<<20)
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		close(lines)
	}()
	wantLine := func(what, prefix string) {
		t.Helper()
		for {
			select {
			case line, open := <-lines:
				if !open {
					t.Fatalf("%s: the stream ended", what)
				}
				if strings.HasPrefix(line, prefix) {
					return
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("%s: no line %q in 2 s, so the server held the event back", what, prefix)
			}
		}
	}
	wantLine("on connect", "event: state")
	backend.set(func() { backend.sessions[0].Title = "changed on the wire" })
	s.hub.refresh()
	wantLine("after a change", "event: change")
	wantLine("after a change", `data: {"at":`)
}
