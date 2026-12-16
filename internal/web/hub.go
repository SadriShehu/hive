package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sadrishehu/hive/internal/store"
)

const (
	watchedEvery   = 1500 * time.Millisecond
	unwatchedEvery = 10 * time.Second
	hubTick        = 500 * time.Millisecond
	syncEvery      = 60 * time.Second
	syncBudget     = 5 * time.Second
	pingEvery      = 20 * time.Second
	listenerBuffer = 32
	feedBatch      = 100
)

var pingFrame = []byte(": ping\n\n")

var errHubClosed = errors.New("hive serve is stopping")

type listener struct {
	device string
	frames chan []byte
}

type resumeVerdict struct {
	updatedAt int64
	status    string
	err       error
}

type hub struct {
	backend Backend
	now     func() time.Time
	watch   *versionWatch
	logf    func(format string, args ...any)

	refreshing sync.Mutex
	syncing    atomic.Bool

	mu          sync.Mutex
	listeners   map[*listener]struct{}
	closed      bool
	primed      bool
	sessions    map[string]store.Session
	snapshot    Snapshot
	hashes      partHashes
	inputs      stateInput
	attention   map[string]bool
	lastMessage map[string]int64
	resumable   map[string]resumeVerdict
	refreshedAt time.Time
	syncedAt    time.Time
}

func newHub(backend Backend, now func() time.Time, watch *versionWatch, logf func(string, ...any)) *hub {
	return &hub{backend: backend, now: now, watch: watch, logf: logf, listeners: map[*listener]struct{}{},
		sessions: map[string]store.Session{}, attention: map[string]bool{}, lastMessage: map[string]int64{},
		resumable: map[string]resumeVerdict{}}
}

func eventFrame(event string, data any) []byte {
	body, _ := json.Marshal(data)
	frame := make([]byte, 0, len(event)+len(body)+16)
	frame = append(frame, "event: "...)
	frame = append(frame, event...)
	frame = append(frame, "\ndata: "...)
	frame = append(frame, body...)
	return append(frame, "\n\n"...)
}

func (h *hub) run(ctx context.Context) {
	ticker := time.NewTicker(hubTick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			h.close()
			return
		case <-ticker.C:
			h.step(ctx)
		}
	}
}

func (h *hub) step(ctx context.Context) {
	h.mu.Lock()
	watched := len(h.listeners) > 0
	age := h.now().Sub(h.refreshedAt)
	syncDue := watched && h.now().Sub(h.syncedAt) >= syncEvery
	h.mu.Unlock()
	every := unwatchedEvery
	if watched {
		every = watchedEvery
	}
	wrote := h.watch != nil && h.watch.changed()
	if age >= every || wrote {
		if err := h.refresh(); err != nil {
			h.logf("web: refresh: %v", err)
		}
	}
	if syncDue && h.syncing.CompareAndSwap(false, true) {
		h.mu.Lock()
		h.syncedAt = h.now()
		h.mu.Unlock()
		go h.sync(ctx)
	}
}

func (h *hub) sync(ctx context.Context) {
	defer h.syncing.Store(false)
	ctx, cancel := context.WithTimeout(ctx, syncBudget)
	defer cancel()
	if err := h.backend.Sync(ctx); err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		h.logf("web: sync: %v", err)
	}
}

func (h *hub) refresh() error {
	h.refreshing.Lock()
	defer h.refreshing.Unlock()
	sessions, err := h.backend.Refresh()
	if err != nil {
		return h.failed(err)
	}
	teams, err := h.backend.Teams()
	if err != nil {
		return h.failed(err)
	}
	usages, usagesErr := h.backend.Usages()
	feeds := h.newMessages(teams.Teams)
	if h.watch != nil {
		h.watch.rebase()
	}
	now := h.now()

	h.mu.Lock()
	defer h.mu.Unlock()
	h.refreshedAt = now
	h.sessions = make(map[string]store.Session, len(sessions))
	for _, s := range sessions {
		h.sessions[s.ID] = s
	}
	if usagesErr != nil {
		usages = h.inputs.usages
	}
	h.inputs = stateInput{now: now.UnixMilli(), sessions: sessions, teams: teams, usages: usages,
		lastMessage: h.lastMessage, canResume: h.canResumeLocked}
	snapshot := buildState(h.inputs)
	h.forgetVerdictsLocked()
	wasPrimed := h.primed
	h.primed = true
	hashes := hashesOf(snapshot)
	change := changeBetween(h.snapshot, snapshot, h.hashes, hashes)
	countsChanged := snapshot.Counts != h.snapshot.Counts
	h.snapshot, h.hashes = snapshot, hashes
	if wasPrimed && (countsChanged || !change.saysNothing()) {
		h.broadcastLocked(eventFrame("change", change))
	}
	for _, frame := range h.attentionFramesLocked(sessions, wasPrimed) {
		h.broadcastLocked(frame)
	}
	if wasPrimed {
		for _, frame := range feeds {
			h.broadcastLocked(frame)
		}
	}
	return nil
}

func (h *hub) failed(err error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refreshedAt = h.now()
	return err
}

type feedEvent struct {
	Team     string    `json:"team"`
	Messages []Message `json:"messages"`
}

func (h *hub) newMessages(teams []store.Team) [][]byte {
	var frames [][]byte
	for _, t := range teams {
		if t.Status != store.TeamActive {
			continue
		}
		latest, err := h.backend.TeamFeed(t.ID, 1)
		if err != nil || len(latest) == 0 {
			continue
		}
		h.mu.Lock()
		known, seen := h.lastMessage[t.ID]
		h.lastMessage[t.ID] = latest[len(latest)-1].ID
		h.mu.Unlock()
		if !seen || latest[len(latest)-1].ID <= known {
			continue
		}
		recent, err := h.backend.TeamFeed(t.ID, feedBatch)
		if err != nil {
			continue
		}
		var fresh []store.Message
		for _, m := range recent {
			if m.ID > known {
				fresh = append(fresh, m)
			}
		}
		if len(fresh) > 0 {
			frames = append(frames, eventFrame("feed", feedEvent{Team: t.ID, Messages: messagesOf(fresh)}))
		}
	}
	return frames
}

type attentionEvent struct {
	ID    string `json:"id"`
	Tool  string `json:"tool"`
	Title string `json:"title,omitempty"`
	At    int64  `json:"at"`
}

func (h *hub) attentionFramesLocked(sessions []store.Session, announce bool) [][]byte {
	var frames [][]byte
	waiting := map[string]bool{}
	for _, s := range sessions {
		if !s.Live() || s.Status != store.StatusAttention {
			continue
		}
		waiting[s.ID] = true
		if announce && !h.attention[s.ID] {
			frames = append(frames, eventFrame("attention", attentionEvent{ID: s.ID, Tool: s.Tool, Title: s.Title, At: s.StatusAt}))
		}
	}
	h.attention = waiting
	return frames
}

func (h *hub) canResumeLocked(s store.Session) error {
	if v, ok := h.resumable[s.ID]; ok && v.updatedAt == s.UpdatedAt && v.status == s.Status {
		return v.err
	}
	err := h.backend.CanResume(s)
	h.resumable[s.ID] = resumeVerdict{updatedAt: s.UpdatedAt, status: s.Status, err: err}
	return err
}

func (h *hub) forgetVerdictsLocked() {
	for id := range h.resumable {
		if _, known := h.sessions[id]; !known {
			delete(h.resumable, id)
		}
	}
}

func (h *hub) broadcastLocked(frame []byte) {
	for l := range h.listeners {
		select {
		case l.frames <- frame:
		default:
			delete(h.listeners, l)
			close(l.frames)
		}
	}
}

func (h *hub) fresh(maxAge time.Duration) error {
	h.mu.Lock()
	stale := !h.primed || h.now().Sub(h.refreshedAt) > maxAge
	h.mu.Unlock()
	if !stale {
		return nil
	}
	return h.refresh()
}

func (h *hub) subscribe() (*listener, error) { return h.subscribeAs("") }

func (h *hub) dropDevice(device string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for l := range h.listeners {
		if l.device == device {
			delete(h.listeners, l)
			close(l.frames)
		}
	}
}

func (h *hub) subscribeAs(device string) (*listener, error) {
	if err := h.fresh(watchedEvery); err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, errHubClosed
	}
	l := &listener{device: device, frames: make(chan []byte, listenerBuffer)}
	l.frames <- eventFrame("state", h.snapshot)
	h.listeners[l] = struct{}{}
	return l, nil
}

func (h *hub) unsubscribe(l *listener) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, listening := h.listeners[l]; listening {
		delete(h.listeners, l)
		close(l.frames)
	}
}

func (h *hub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for l := range h.listeners {
		delete(h.listeners, l)
		close(l.frames)
	}
}

func (h *hub) current() Snapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.snapshot
}

func (h *hub) allHistory() Snapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	inputs := h.inputs
	inputs.allHistory = true
	return buildState(inputs)
}

func (h *hub) withFullTexts() Snapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	inputs := h.inputs
	inputs.allHistory, inputs.fullText = true, true
	return buildState(inputs)
}

func (h *hub) hasTeam(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, t := range h.snapshot.Teams {
		if t.ID == id {
			return true
		}
	}
	return false
}

func (h *hub) session(id string) (store.Session, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.sessions[id]
	return s, ok
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	r, leave := s.enterStream(r)
	defer leave()
	l, err := s.hub.subscribeAs(deviceFrom(r.Context()).ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	defer s.hub.unsubscribe(l)
	s.streamFrames(w, r, l)
}

func (s *Server) streamFrames(w http.ResponseWriter, r *http.Request, l *listener) {
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-store")
	header.Set("X-Accel-Buffering", "no")
	events := newEventWriter(w, s.limits.event)
	if err := events.send(nil); err != nil {
		return
	}
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()
	for {
		event := pingFrame
		select {
		case <-r.Context().Done():
			events.finish()
			return
		case <-ping.C:
		case frame, open := <-l.frames:
			if !open {
				events.finish()
				return
			}
			event = frame
		}
		if err := events.send(event); err != nil {
			return
		}
	}
}
