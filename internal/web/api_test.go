package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/store"
)

const (
	liveID   = "claude:aaaaaaaa1"
	endedID  = "claude:bbbbbbbb2"
	subID    = "claude:aaaaaaaa1/sub"
	headless = "claude:cccccccc3"
)

func apiServer(t *testing.T) (*fakeBackend, *Server, *browser) {
	t.Helper()
	backend := newFakeBackend()
	old := endedSession("dddddddd4")
	old.StatusAt, old.UpdatedAt, old.CreatedAt = 1, 1, 1
	run := liveSession("cccccccc3", "", store.StatusWorking)
	run.Kind = store.KindHeadless
	backend.sessions = []store.Session{
		liveSession("aaaaaaaa1", "%1", store.StatusAttention),
		endedSession("bbbbbbbb2"),
		{ID: subID, Tool: "claude", NativeID: "aaaaaaaa1/sub", ParentID: liveID, Kind: store.KindInternal,
			Status: store.StatusWorking, StatusAt: 1_000, Title: "a subagent", CreatedAt: 1, UpdatedAt: 1_000},
		run,
		old,
	}
	backend.screens["%1"] = "Allow?\n1. Yes\n2. No"
	backend.tails[liveID] = []agent.Line{{Role: "user", Text: "hi"}, {Role: "assistant", Text: "<b>hello</b>"}, {Role: "tool", Text: "ls"}}
	backend.teams.Teams = []store.Team{{ID: "t1", Name: "api", Status: store.TeamActive}}
	backend.feeds["t1"] = []store.Message{
		{ID: 7, TeamID: "t1", From: "lead", Body: "one", Kind: "post", At: 5},
		{ID: 8, TeamID: "t1", From: store.FromYou, To: "all", Body: "two", Kind: "say", At: 6},
	}
	backend.waiting = map[int64][]string{8: {"frontend"}}
	now := time.UnixMilli(recentWindow.Milliseconds() + 500)
	s := testServer(t, Config{Addr: localHost, Backend: backend, Now: func() time.Time { return now }})
	s.keySettle = 0
	t.Cleanup(s.Close)
	return backend, s, pairedBrowser(t, s)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return out
}

func idsOf(sessions []Session) []string {
	var ids []string
	for _, s := range sessions {
		ids = append(ids, s.ID)
	}
	return ids
}

func TestStateGivesTheRecentTreeAndAllHistoryOnRequest(t *testing.T) {
	_, _, b := apiServer(t)
	recent := decode[Snapshot](t, b.get("/api/state"))
	got := idsOf(recent.Sessions)
	slices.Sort(got)
	if !slices.Equal(got, []string{liveID, subID, endedID, headless}) {
		t.Fatalf("recent sessions = %v", got)
	}
	if at := slices.Index(idsOf(recent.Sessions), liveID); idsOf(recent.Sessions)[at+1] != subID {
		t.Errorf("the subagent doesn't follow its parent: %v", idsOf(recent.Sessions))
	}
	if slices.Contains(idsOf(recent.Sessions), "claude:dddddddd4") {
		t.Error("a session older than 24 hours is in the recent view")
	}
	if recent.Counts != (Counts{Attention: 1, Working: 1}) || len(recent.Teams) != 1 || recent.Teams[0].LastMessageID != 8 {
		t.Errorf("counts %+v, teams %+v", recent.Counts, recent.Teams)
	}
	all := decode[Snapshot](t, b.get("/api/state?all=1"))
	if !slices.Contains(idsOf(all.Sessions), "claude:dddddddd4") {
		t.Errorf("all history = %v", idsOf(all.Sessions))
	}
	for _, s := range recent.Sessions {
		switch s.ID {
		case subID:
			if s.HasPane || s.Actions.Keys.OK || s.Actions.Send.OK || !strings.Contains(s.Actions.Send.Reason, "through its parent") {
				t.Errorf("subagent = %+v", s)
			}
		case headless:
			if s.HasPane || s.Actions.Send.OK || !strings.Contains(s.Actions.Send.Reason, "headless") || !s.Actions.Stop.OK {
				t.Errorf("headless = %+v", s)
			}
		}
	}
}

func TestARefusedReopenShowsItsReasonInTheActions(t *testing.T) {
	backend, _, b := apiServer(t)
	backend.set(func() { backend.noResume[endedID] = "it ended before its first message was saved" })
	backend.set(func() { backend.sessions[1].UpdatedAt = 950 })
	state := decode[Snapshot](t, b.get("/api/state?all=1"))
	for _, s := range state.Sessions {
		if s.ID != endedID {
			continue
		}
		if s.Actions.Reopen.OK || s.Actions.Send.OK || s.Actions.Reopen.Reason != "it ended before its first message was saved" {
			t.Errorf("actions = %+v", s.Actions)
		}
	}
	wantError(t, "reopen", b.post("/api/reopen", `{"id":"`+endedID+`"}`), http.StatusConflict, codeRefused)
	wantError(t, "send", b.post("/api/send", `{"id":"`+endedID+`","text":"go on"}`), http.StatusConflict, codeRefused)
}

func TestPaneAndTail(t *testing.T) {
	_, _, b := apiServer(t)
	pane := decode[Pane](t, b.get("/api/pane?id="+liveID))
	if pane.ID != liveID || pane.Text != "Allow?\n1. Yes\n2. No" || pane.Hash != paneHash(pane.Text) || pane.Rows != 3 {
		t.Errorf("pane = %+v", pane)
	}
	for _, path := range []string{"/api/pane", "/api/pane/events"} {
		rec := b.get(path + "?id=claude:aaaaaaaa1%2Fsub")
		wantError(t, path+" of a subagent", rec, http.StatusConflict, codeRefused)
		if strings.Contains(rec.Body.String(), "Allow?") || !strings.Contains(rec.Body.String(), "open its parent") {
			t.Errorf("%s of a subagent: %s", path, rec.Body)
		}
	}
	if pane := ownPane(store.Session{Kind: store.KindInternal, Pane: "%1"}); pane != "" {
		t.Errorf("a subagent with a recorded pane has the pane %q of its own", pane)
	}
	wantError(t, "pane of an ended session", b.get("/api/pane?id="+endedID), http.StatusConflict, codeRefused)
	wantError(t, "pane of no session", b.get("/api/pane?id=claude:nope"), http.StatusNotFound, codeNotFound)
	wantError(t, "pane with no id", b.get("/api/pane"), http.StatusBadRequest, codeBadRequest)

	tail := decode[tailReply](t, b.get("/api/tail?id="+liveID+"&n=2"))
	if len(tail.Lines) != 2 || tail.Lines[1] != (tailLine{Role: "tool", Text: "ls"}) || tail.Lines[0].Text != "<b>hello</b>" {
		t.Errorf("tail = %+v", tail)
	}
	if empty := decode[tailReply](t, b.get("/api/tail?id="+endedID)); empty.Lines == nil || len(empty.Lines) != 0 {
		t.Errorf("empty tail = %+v", empty)
	}
}

func TestSendTypesIntoAPaneOrReopens(t *testing.T) {
	backend, _, b := apiServer(t)
	sent := decode[sendReply](t, b.post("/api/send", `{"id":"`+liveID+`","text":"line one\nline two"}`))
	if sent != (sendReply{Result: "sent", ID: liveID}) || len(backend.sent) != 1 || backend.sent[0] != (sentText{liveID, "line one\nline two"}) {
		t.Fatalf("reply %+v, sent %+v", sent, backend.sent)
	}
	reopened := decode[sendReply](t, b.post("/api/send", `{"id":"`+endedID+`","text":"go on"}`))
	if reopened != (sendReply{Result: "reopened with your message", ID: endedID}) || len(backend.resumed) != 1 || backend.resumed[0].text != "go on" {
		t.Fatalf("reply %+v, resumed %+v", reopened, backend.resumed)
	}
	wantError(t, "empty text", b.post("/api/send", `{"id":"`+liveID+`","text":"  \n"}`), http.StatusBadRequest, codeBadRequest)
	wantError(t, "too long", b.post("/api/send", `{"id":"`+liveID+`","text":"`+strings.Repeat("a", textLimit+1)+`"}`), http.StatusBadRequest, codeBadRequest)
	wantError(t, "no session", b.post("/api/send", `{"id":"claude:nope","text":"x"}`), http.StatusNotFound, codeNotFound)
	wantError(t, "headless", b.post("/api/send", `{"id":"`+headless+`","text":"x"}`), http.StatusConflict, codeRefused)
	wantError(t, "subagent", b.post("/api/send", `{"id":"`+subID+`","text":"x"}`), http.StatusConflict, codeRefused)
	wantError(t, "not JSON", b.post("/api/send", `id=1`), http.StatusBadRequest, codeBadRequest)
	if len(backend.sent) != 1 || len(backend.resumed) != 1 {
		t.Errorf("a refused send reached the agent: %+v %+v", backend.sent, backend.resumed)
	}
}

func TestKeysWithTheHashGuard(t *testing.T) {
	backend, _, b := apiServer(t)
	shown := paneHash(backend.screens["%1"])
	backend.afterKeys = func() { backend.set(func() { backend.screens["%1"] = "Thanks." }) }

	pressed := decode[keysReply](t, b.post("/api/keys", `{"id":"`+liveID+`","keys":["Down","Enter"],"hash":"`+shown+`"}`))
	if pressed.Pane.Text != "Thanks." || len(backend.pressed) != 1 || !slices.Equal(backend.pressed[0].keys, []string{"Down", "Enter"}) {
		t.Fatalf("reply %+v, pressed %+v", pressed, backend.pressed)
	}

	rec := b.post("/api/keys", `{"id":"`+liveID+`","keys":["1"],"hash":"`+shown+`"}`)
	var moved screenChanged
	json.Unmarshal(rec.Body.Bytes(), &moved)
	if rec.Code != http.StatusConflict || moved.Code != codeScreenMove || moved.Pane.Text != "Thanks." || moved.Pane.Hash != paneHash("Thanks.") || moved.Error == "" {
		t.Fatalf("a key for an old screen: %d %s", rec.Code, rec.Body)
	}
	if len(backend.pressed) != 1 {
		t.Fatalf("a key for an old screen was pressed: %+v", backend.pressed)
	}

	decode[keysReply](t, b.post("/api/keys", `{"id":"`+liveID+`","keys":["1"],"hash":"`+shown+`","force":true}`))
	decode[keysReply](t, b.post("/api/keys", `{"id":"`+liveID+`","keys":["Escape"],"hash":"old"}`))
	decode[keysReply](t, b.post("/api/keys", `{"id":"`+liveID+`","keys":["C-c","Escape"]}`))
	if len(backend.pressed) != 4 {
		t.Fatalf("force, Escape and C-c must pass with no guard: %+v", backend.pressed)
	}
	rec = b.post("/api/keys", `{"id":"`+liveID+`","keys":["Escape","Enter"],"hash":"old"}`)
	if rec.Code != http.StatusConflict {
		t.Errorf("Escape with a guarded key passed the guard: %d", rec.Code)
	}

	for name, body := range map[string]string{
		"a key outside the list": `{"id":"` + liveID + `","keys":["C-d"],"force":true}`,
		"text as a key":          `{"id":"` + liveID + `","keys":["rm -rf /"],"force":true}`,
		"no key":                 `{"id":"` + liveID + `","keys":[],"force":true}`,
		"too many keys":          `{"id":"` + liveID + `","keys":["1","1","1","1","1","1","1","1","1"],"force":true}`,
	} {
		wantError(t, name, b.post("/api/keys", body), http.StatusBadRequest, codeBadRequest)
	}
	wantError(t, "keys to an ended session", b.post("/api/keys", `{"id":"`+endedID+`","keys":["Enter"],"force":true}`), http.StatusConflict, codeRefused)
	wantError(t, "keys to a subagent", b.post("/api/keys", `{"id":"`+subID+`","keys":["Enter"],"force":true}`), http.StatusConflict, codeRefused)
	if len(backend.pressed) != 4 {
		t.Errorf("a refused key was pressed: %+v", backend.pressed)
	}
}

func TestStopAndReopen(t *testing.T) {
	backend, _, b := apiServer(t)
	if rec := b.post("/api/stop", `{"id":"`+liveID+`"}`); rec.Code != http.StatusOK || !slices.Equal(backend.stopped, []string{liveID}) {
		t.Fatalf("stop: %d %s %v", rec.Code, rec.Body, backend.stopped)
	}
	wantError(t, "stop an ended session", b.post("/api/stop", `{"id":"`+endedID+`"}`), http.StatusConflict, codeRefused)
	wantError(t, "stop a subagent", b.post("/api/stop", `{"id":"`+subID+`"}`), http.StatusConflict, codeRefused)

	reopened := decode[idReply](t, b.post("/api/reopen", `{"id":"`+endedID+`"}`))
	if reopened.ID != endedID || len(backend.resumed) != 1 || backend.resumed[0] != (sentText{endedID, ""}) {
		t.Fatalf("reopen: %+v %+v", reopened, backend.resumed)
	}
	wantError(t, "reopen a running session", b.post("/api/reopen", `{"id":"`+liveID+`"}`), http.StatusConflict, codeRefused)
	if len(backend.stopped) != 1 || len(backend.resumed) != 1 {
		t.Errorf("a refused call acted: %v %v", backend.stopped, backend.resumed)
	}
}

func TestTeamFeedSayAndRead(t *testing.T) {
	backend, _, b := apiServer(t)
	feed := decode[feedReply](t, b.get("/api/team/feed?team=t1"))
	if len(feed.Messages) != 2 || feed.Messages[1].From != store.FromYou || !slices.Equal(feed.Waiting["8"], []string{"frontend"}) {
		t.Fatalf("feed = %+v", feed)
	}
	if after := decode[feedReply](t, b.get("/api/team/feed?team=t1&after=7")); len(after.Messages) != 1 || after.Messages[0].ID != 8 {
		t.Errorf("after 7 = %+v", after.Messages)
	}
	wantError(t, "feed of no team", b.get("/api/team/feed?team=nope"), http.StatusNotFound, codeNotFound)

	said := decode[resultReply](t, b.post("/api/team/say", `{"team":"t1","to":"server","text":"status?"}`))
	if said.Result != "server: sent" || backend.said[0] != (sentText{"t1>server", "status?"}) {
		t.Fatalf("say: %+v %+v", said, backend.said)
	}
	decode[resultReply](t, b.post("/api/team/say", `{"team":"t1","text":"to everyone"}`))
	if backend.said[1].id != "t1>all" {
		t.Errorf("say with no 'to' went to %q", backend.said[1].id)
	}
	wantError(t, "say nothing", b.post("/api/team/say", `{"team":"t1","text":" "}`), http.StatusBadRequest, codeBadRequest)
	wantError(t, "say to no team", b.post("/api/team/say", `{"team":"nope","text":"x"}`), http.StatusNotFound, codeNotFound)

	if rec := b.post("/api/team/read", `{"team":"t1","up_to":8}`); rec.Code != http.StatusOK || backend.read["t1"] != 8 {
		t.Fatalf("read: %d %v", rec.Code, backend.read)
	}
}

func TestEachCallNeedsTheCookieAndEachChangeIsLogged(t *testing.T) {
	backend := newFakeBackend()
	backend.sessions = []store.Session{liveSession("aaaaaaaa1", "%1", store.StatusIdle)}
	backend.screens["%1"] = "screen"
	backend.feeds["t1"] = nil
	backend.teams.Teams = []store.Team{{ID: "t1", Name: "api", Status: store.TeamActive}}
	var lines []string
	s := testServer(t, Config{Addr: localHost, Backend: backend, Logf: func(format string, args ...any) {
		lines = append(lines, format)
	}})
	s.keySettle = 0
	t.Cleanup(s.Close)
	stranger := newBrowser(t, s)
	gets := []string{"/api/state", "/api/events", "/api/pane?id=" + liveID, "/api/pane/events?id=" + liveID, "/api/tail?id=" + liveID, "/api/team/feed?team=t1"}
	posts := []string{"/api/send", "/api/keys", "/api/stop", "/api/reopen", "/api/team/say", "/api/team/read"}
	for _, path := range gets {
		wantError(t, "GET "+path, stranger.get(path), http.StatusUnauthorized, codeUnpaired)
	}
	for _, path := range posts {
		wantError(t, "POST "+path, stranger.post(path, `{"id":"`+liveID+`","team":"t1","text":"x","keys":["Enter"],"force":true}`), http.StatusUnauthorized, codeUnpaired)
	}
	if len(backend.sent)+len(backend.pressed)+len(backend.stopped)+len(backend.said) != 0 {
		t.Fatal("a call with no cookie acted")
	}

	b := pairedBrowser(t, s)
	lines = nil
	b.post("/api/send", `{"id":"`+liveID+`","text":"x"}`)
	b.post("/api/keys", `{"id":"`+liveID+`","keys":["Enter"],"force":true}`)
	b.post("/api/stop", `{"id":"`+liveID+`"}`)
	b.post("/api/team/say", `{"team":"t1","text":"x"}`)
	if len(lines) != 4 {
		t.Errorf("log lines for 4 changes = %d", len(lines))
	}
}
