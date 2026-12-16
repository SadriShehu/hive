package web

import (
	"context"
	"errors"
	"sync"

	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/ops"
	"github.com/sadrishehu/hive/internal/store"
	"github.com/sadrishehu/hive/internal/tracker"
)

type sentText struct {
	id, text string
}

type pressedKeys struct {
	id   string
	keys []string
}

type fakeBackend struct {
	mu        sync.Mutex
	sessions  []store.Session
	teams     ops.TeamSnapshot
	usages    map[string]store.Usage
	feeds     map[string][]store.Message
	waiting   map[int64][]string
	screens   map[string]string
	tails     map[string][]agent.Line
	noResume  map[string]string
	refreshes int
	captures  int
	sent      []sentText
	pressed   []pressedKeys
	stopped   []string
	resumed   []sentText
	said      []sentText
	read      map[string]int64
	fail      error
	noUsages  error
	afterKeys func()
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{feeds: map[string][]store.Message{}, screens: map[string]string{}, tails: map[string][]agent.Line{},
		noResume: map[string]string{}, read: map[string]int64{}, usages: map[string]store.Usage{}}
}

func (f *fakeBackend) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func (f *fakeBackend) Refresh() ([]store.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refreshes++
	return append([]store.Session(nil), f.sessions...), f.fail
}

func (f *fakeBackend) Sync(ctx context.Context) error { return nil }

func (f *fakeBackend) Tail(s store.Session, n int) ([]agent.Line, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	lines := f.tails[s.ID]
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}

func (f *fakeBackend) Capture(pane string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.captures++
	screen, ok := f.screens[pane]
	if !ok {
		return "", errors.New("can't find pane " + pane)
	}
	return screen, nil
}

func (f *fakeBackend) CanResume(s store.Session) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if why := f.noResume[s.ID]; why != "" {
		return errors.New(why)
	}
	return nil
}

func (f *fakeBackend) Resume(s store.Session, prompt string) (tracker.Launched, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if why := f.noResume[s.ID]; why != "" {
		return tracker.Launched{}, errors.New(why)
	}
	f.resumed = append(f.resumed, sentText{s.ID, prompt})
	return tracker.Launched{Pane: "%9", SessionID: s.ID}, nil
}

func (f *fakeBackend) Send(s store.Session, text string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, sentText{s.ID, text})
	return "sent", nil
}

func (f *fakeBackend) Keys(s store.Session, keys []string) error {
	f.mu.Lock()
	f.pressed = append(f.pressed, pressedKeys{s.ID, append([]string(nil), keys...)})
	after := f.afterKeys
	f.mu.Unlock()
	if after != nil {
		after()
	}
	return nil
}

func (f *fakeBackend) Stop(s store.Session) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = append(f.stopped, s.ID)
	return nil
}

func (f *fakeBackend) Usages() (map[string]store.Usage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.noUsages != nil {
		return nil, f.noUsages
	}
	return f.usages, nil
}

func (f *fakeBackend) Teams() (ops.TeamSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.teams, nil
}

func (f *fakeBackend) TeamFeed(teamID string, n int) ([]store.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	feed := f.feeds[teamID]
	if len(feed) > n {
		feed = feed[len(feed)-n:]
	}
	return append([]store.Message(nil), feed...), nil
}

func (f *fakeBackend) TeamWaiting(teamID string) (map[int64][]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.waiting, nil
}

func (f *fakeBackend) TeamSay(teamID, to, text string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, known := f.feeds[teamID]; !known {
		return "", errors.New("no team " + teamID)
	}
	f.said = append(f.said, sentText{teamID + ">" + to, text})
	return to + ": sent", nil
}

func (f *fakeBackend) TeamRead(teamID string, upTo int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.read[teamID] = upTo
	return nil
}

func liveSession(id, pane, status string) store.Session {
	return store.Session{ID: "claude:" + id, Tool: "claude", NativeID: id, Kind: store.KindInteractive, Status: status,
		StatusAt: 1_000, PID: 100, Pane: pane, Title: "title of " + id, Cwd: "/work/" + id, CreatedAt: 1, UpdatedAt: 1_000}
}

func endedSession(id string) store.Session {
	return store.Session{ID: "claude:" + id, Tool: "claude", NativeID: id, Kind: store.KindInteractive,
		Status: store.StatusExited, StatusAt: 900, Title: "title of " + id, Cwd: "/work/" + id, CreatedAt: 1, UpdatedAt: 900}
}
