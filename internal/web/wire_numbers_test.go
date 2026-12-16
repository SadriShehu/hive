package web

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sadrishehu/hive/internal/ops"
	"github.com/sadrishehu/hive/internal/store"
)

const (
	realSessions        = 48
	realPromptBytes     = 172_000
	realTeams           = 8
	realTaskBodyBytes   = 404_000
	realTasksOfATeam    = 20
	realMembersOfATeam  = 3
	realSessionsAtWork  = 3
	firstMemberSession  = 10
	memberPromptBytes   = 400
	taskNoteBytes       = 60
	measuredTicks       = 20
	secondsBetweenTicks = 1.5
)

type prose struct {
	text []byte
	at   int
}

func readProse(t *testing.T) *prose {
	t.Helper()
	var text []byte
	for _, name := range []string{"../../DESIGN.md", "../../README.md"} {
		part, err := os.ReadFile(name)
		if err != nil {
			t.Skipf("the numbers need real prose: %v", err)
		}
		text = append(text, part...)
	}
	return &prose{text: text}
}

func (p *prose) take(size int) string {
	out := make([]byte, 0, size)
	for len(out) < size {
		end := min(len(p.text), p.at+size-len(out))
		out = append(out, p.text[p.at:end]...)
		p.at = end % len(p.text)
	}
	return string(bytes.ToValidUTF8(out, nil))
}

func backendOfRealSize(t *testing.T, now int64) *fakeBackend {
	t.Helper()
	words := readProse(t)
	backend := newFakeBackend()
	for i := range realSessions {
		id := fmt.Sprintf("%08x-5a1c-4e0b-9d2f-%012x", i*2654435761, i*40503)
		session := endedSession(id)
		if i < 6 {
			session = liveSession(id, fmt.Sprintf("%%%d", i+1), store.StatusIdle)
		}
		if i < realSessionsAtWork {
			session.Status = store.StatusWorking
		}
		session.Title = words.take(60)
		session.Cwd = "/Users/someone/go/src/github.com/someone/project-" + id[:6]
		session.LastPrompt = words.take(realPromptBytes / realSessions)
		session.CreatedAt, session.StatusAt, session.UpdatedAt = now-3_600_000, now-int64(i)*60_000, now-int64(i)*60_000
		backend.sessions = append(backend.sessions, session)
	}
	bodySize := realTaskBodyBytes / (realTeams * realTasksOfATeam)
	for team := range realTeams {
		id := fmt.Sprintf("t_%04x", team*7919)
		backend.teams.Teams = append(backend.teams.Teams, store.Team{ID: id, Name: "team-" + id, Goal: words.take(500),
			Cwd: "/Users/someone/go/src/github.com/someone/project", Workspace: "shared", Status: store.TeamActive, LeadRole: "lead"})
		for member, role := range []string{"lead", "server", "frontend"}[:realMembersOfATeam] {
			backend.teams.Members = append(backend.teams.Members, store.Member{TeamID: id, Role: role, Tool: "claude",
				SessionID: backend.sessions[firstMemberSession+team*realMembersOfATeam+member].ID, Prompt: words.take(memberPromptBytes), JoinedAt: now})
		}
		for n := 1; n <= realTasksOfATeam; n++ {
			backend.teams.Tasks = append(backend.teams.Tasks, store.Task{TeamID: id, N: n, Title: words.take(70), Body: words.take(bodySize),
				Status: "done", Owner: "server", After: []int{max(1, n-1)}, Note: words.take(taskNoteBytes), UpdatedAt: now})
		}
	}
	backend.teams.Unread = map[string]int{}
	return backend
}

func (f *fakeBackend) workATick(now int64, tick int, orderMoves bool) {
	f.set(func() {
		for i := range realSessionsAtWork {
			lead := int64(i)
			if orderMoves {
				lead = int64((i + tick) % realSessionsAtWork)
			}
			f.sessions[i].UpdatedAt = now + int64(tick)*1_500 + lead
		}
	})
}

type countedBody struct {
	bytes atomic.Int64
}

func (c *countedBody) drain(body io.Reader) {
	buffer := make([]byte, 64<<10)
	for {
		n, err := body.Read(buffer)
		c.bytes.Add(int64(n))
		if err != nil {
			return
		}
	}
}

func (c *countedBody) settled() int64 {
	last, same := int64(-1), 0
	for same < 4 {
		time.Sleep(15 * time.Millisecond)
		if now := c.bytes.Load(); now == last {
			same++
		} else {
			last, same = now, 0
		}
	}
	return last
}

type wireCost struct {
	connect int64
	perTick int64
}

func (c wireCost) eachSecond() float64 { return float64(c.perTick) / secondsBetweenTicks }

func (f *fakeBackend) postATick(tick int) {
	f.set(func() {
		team := f.teams.Teams[0].ID
		f.feeds[team] = append(f.feeds[team], store.Message{ID: int64(tick), TeamID: team, From: "server", To: "all",
			Body: fmt.Sprintf("task %d is done; the tests pass and the note has the numbers", tick), Kind: "post", At: int64(tick)})
	})
}

func measureNewStream(t *testing.T, withGzip, orderMoves bool) wireCost {
	t.Helper()
	return measureStream(t, withGzip, func(backend *fakeBackend, now int64, tick int) { backend.workATick(now, tick, orderMoves) })
}

func measureTeamTalk(t *testing.T, withGzip bool) wireCost {
	t.Helper()
	return measureStream(t, withGzip, func(backend *fakeBackend, now int64, tick int) { backend.postATick(tick) })
}

func measureStream(t *testing.T, withGzip bool, work func(backend *fakeBackend, now int64, tick int)) wireCost {
	t.Helper()
	now := time.Now().UnixMilli()
	backend := backendOfRealSize(t, now)
	s := testServer(t, Config{Addr: localHost, Backend: backend})
	var count countedBody
	go count.drain(newWire(t, s).open("/api/events", withGzip).Body)
	connect := count.settled()
	for tick := 1; tick <= measuredTicks; tick++ {
		work(backend, now, tick)
		if err := s.hub.refresh(); err != nil {
			t.Fatal(err)
		}
	}
	return wireCost{connect: connect, perTick: (count.settled() - connect) / measuredTicks}
}

func measureOldStream(t *testing.T, withGzip bool) wireCost {
	t.Helper()
	now := time.Now().UnixMilli()
	backend := backendOfRealSize(t, now)
	var onTheWire bytes.Buffer
	out, flush := io.Writer(&onTheWire), func() {}
	if withGzip {
		packed := gzip.NewWriter(&onTheWire)
		out, flush = packed, func() { packed.Flush() }
	}
	fullStateFrame := func() {
		sessions, _ := backend.Refresh()
		teams, _ := backend.Teams()
		state := buildState(stateInput{now: now, sessions: sessions, teams: teams, lastMessage: map[string]int64{},
			canResume: backend.CanResume, fullText: true})
		out.Write(eventFrame("state", state))
		flush()
	}
	fullStateFrame()
	connect := int64(onTheWire.Len())
	for tick := 1; tick <= measuredTicks; tick++ {
		backend.workATick(now, tick, true)
		fullStateFrame()
	}
	return wireCost{connect: connect, perTick: (int64(onTheWire.Len()) - connect) / measuredTicks}
}

func textBytesOf(teams ops.TeamSnapshot, sessions []store.Session) (prompts, bodies, goals, memberPrompts, notes int) {
	for _, s := range sessions {
		prompts += len(s.LastPrompt)
	}
	for _, task := range teams.Tasks {
		bodies += len(task.Body)
		notes += len(task.Note)
	}
	for _, team := range teams.Teams {
		goals += len(team.Goal)
	}
	for _, member := range teams.Members {
		memberPrompts += len(member.Prompt)
	}
	return
}

func TestTheBytesOnTheWireWithDataOfTheRealSize(t *testing.T) {
	fixture := backendOfRealSize(t, time.Now().UnixMilli())
	prompts, bodies, goals, memberPrompts, notes := textBytesOf(fixture.teams, fixture.sessions)
	t.Logf("fixture: %d sessions with %d bytes of last_prompt, %d teams with %d bytes of task bodies; not cut: %d bytes of goals, %d of member prompts, %d of task notes; %d sessions change at each tick of %.1f s",
		len(fixture.sessions), prompts, len(fixture.teams.Teams), bodies, goals, memberPrompts, notes, realSessionsAtWork, secondsBetweenTicks)

	oldPlain, oldPacked := measureOldStream(t, false), measureOldStream(t, true)
	newPlain, newPacked := measureNewStream(t, false, true), measureNewStream(t, true, true)
	calmPlain, calmPacked := measureNewStream(t, false, false), measureNewStream(t, true, false)

	row := func(name string, cost wireCost) {
		t.Logf("%-46s connect %8d B   each tick %8d B   each second %9.0f B", name, cost.connect, cost.perTick, cost.eachSecond())
	}
	row("BEFORE full state at each tick, plain", oldPlain)
	row("BEFORE full state at each tick, gzip", oldPacked)
	row("AFTER  change events, order moves, plain", newPlain)
	row("AFTER  change events, order moves, gzip", newPacked)
	row("AFTER  change events, order stays, plain", calmPlain)
	row("AFTER  change events, order stays, gzip", calmPacked)
	row("AFTER  1 channel message each tick, plain", measureTeamTalk(t, false))
	row("AFTER  1 channel message each tick, gzip", measureTeamTalk(t, true))
	var all countedBody
	for _, withGzip := range []bool{false, true} {
		now := time.Now().UnixMilli()
		s := testServer(t, Config{Addr: localHost, Backend: backendOfRealSize(t, now)})
		all.drain(newWire(t, s).open("/api/state?all=1", withGzip).Body)
		t.Logf("GET /api/state?all=1, gzip %-5v                 %8d B   (the page asks each 60 s while it shows all history)", withGzip, all.bytes.Swap(0))
	}

	if oldPlain.connect < 600_000 || oldPlain.connect > 700_000 {
		t.Errorf("the old full state has %d bytes; the real one had 649 KB, so the fixture is not of the real size", oldPlain.connect)
	}
	if newPlain.perTick*50 > oldPlain.perTick {
		t.Errorf("a tick costs %d bytes now and cost %d before: less than 50 times smaller", newPlain.perTick, oldPlain.perTick)
	}
	if newPacked.perTick >= newPlain.perTick || newPacked.connect*2 > newPlain.connect {
		t.Errorf("gzip gives %d bytes each tick (plain %d) and %d on connect (plain %d)", newPacked.perTick, newPlain.perTick, newPacked.connect, newPlain.connect)
	}
	if calmPlain.perTick >= newPlain.perTick {
		t.Errorf("a tick with the order kept costs %d bytes, with the order moved %d", calmPlain.perTick, newPlain.perTick)
	}
}
