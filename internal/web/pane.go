package web

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sadrishehu/hive/internal/store"
)

const paneEvery = time.Second

type Pane struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Hash string `json:"hash"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
	At   int64  `json:"at"`
}

type goneEvent struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

var escapeSequence = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func paneHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8])
}

func newPane(id, text string, at time.Time) Pane {
	lines := strings.Split(text, "\n")
	cols := 0
	for _, line := range lines {
		cols = max(cols, utf8.RuneCountInString(escapeSequence.ReplaceAllString(line, "")))
	}
	return Pane{ID: id, Text: text, Hash: paneHash(text), Cols: cols, Rows: len(lines), At: at.UnixMilli()}
}

type paneKey struct {
	session, pane string
}

type paneWatcher struct {
	listeners map[*listener]struct{}
	last      string
	stop      chan struct{}
}

type paneHub struct {
	capture func(pane string) (string, error)
	now     func() time.Time
	every   time.Duration

	mu       sync.Mutex
	watchers map[paneKey]*paneWatcher
	closed   bool
}

func newPaneHub(capture func(string) (string, error), now func() time.Time) *paneHub {
	return &paneHub{capture: capture, now: now, every: paneEvery, watchers: map[paneKey]*paneWatcher{}}
}

func (p *paneHub) snapshot(session, pane string) (Pane, error) {
	text, err := p.capture(pane)
	if err != nil {
		return Pane{}, err
	}
	return newPane(session, text, p.now()), nil
}

func (p *paneHub) subscribe(session, pane string) (*listener, error) {
	return p.subscribeAs("", session, pane)
}

func (p *paneHub) dropDevice(device string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for key, w := range p.watchers {
		for l := range w.listeners {
			if l.device == device {
				delete(w.listeners, l)
				close(l.frames)
			}
		}
		if len(w.listeners) == 0 {
			p.endLocked(key, w)
		}
	}
}

func (p *paneHub) subscribeAs(device, session, pane string) (*listener, error) {
	first, err := p.snapshot(session, pane)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, errHubClosed
	}
	key := paneKey{session, pane}
	w, watching := p.watchers[key]
	if !watching {
		w = &paneWatcher{listeners: map[*listener]struct{}{}, last: first.Hash, stop: make(chan struct{})}
		p.watchers[key] = w
		go p.watch(key, w)
	}
	l := &listener{device: device, frames: make(chan []byte, listenerBuffer)}
	l.frames <- eventFrame("pane", first)
	w.listeners[l] = struct{}{}
	return l, nil
}

func (p *paneHub) unsubscribe(session, pane string, l *listener) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := paneKey{session, pane}
	w, watching := p.watchers[key]
	if !watching {
		return
	}
	if _, listening := w.listeners[l]; listening {
		delete(w.listeners, l)
		close(l.frames)
	}
	if len(w.listeners) == 0 {
		p.endLocked(key, w)
	}
}

func (p *paneHub) endLocked(key paneKey, w *paneWatcher) {
	if p.watchers[key] != w {
		return
	}
	delete(p.watchers, key)
	close(w.stop)
	for l := range w.listeners {
		close(l.frames)
	}
	w.listeners = map[*listener]struct{}{}
}

func (p *paneHub) watch(key paneKey, w *paneWatcher) {
	ticker := time.NewTicker(p.every)
	defer ticker.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-ticker.C:
		}
		pane, err := p.snapshot(key.session, key.pane)
		p.mu.Lock()
		if p.watchers[key] != w {
			p.mu.Unlock()
			return
		}
		if err != nil {
			p.sendLocked(w, eventFrame("gone", goneEvent{ID: key.session, Reason: "the pane closed"}))
			p.endLocked(key, w)
			p.mu.Unlock()
			return
		}
		if pane.Hash != w.last {
			w.last = pane.Hash
			p.sendLocked(w, eventFrame("pane", pane))
		}
		p.mu.Unlock()
	}
}

func (p *paneHub) sendLocked(w *paneWatcher, frame []byte) {
	for l := range w.listeners {
		select {
		case l.frames <- frame:
		default:
			delete(w.listeners, l)
			close(l.frames)
		}
	}
}

func (p *paneHub) watching() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.watchers)
}

func (p *paneHub) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	for key, w := range p.watchers {
		p.endLocked(key, w)
	}
}

var (
	errNoPane     = errors.New("it has no live tmux pane, so there is no screen to show; its transcript is all there is")
	errParentPane = errors.New("a subagent has no screen of its own; open its parent to see one, or read its transcript")
)

func (s *Server) paneOfRequest(w http.ResponseWriter, r *http.Request) (session, pane string, ok bool) {
	id := r.URL.Query().Get("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, "say which session: ?id=<session>")
		return "", "", false
	}
	if err := s.hub.fresh(watchedEvery); err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return "", "", false
	}
	found, known := s.hub.session(id)
	if !known {
		writeError(w, http.StatusNotFound, codeNotFound, "hive has no session "+id)
		return "", "", false
	}
	if found.Kind == store.KindInternal {
		refuse(w, errParentPane)
		return "", "", false
	}
	pane = ownPane(found)
	if pane == "" {
		writeError(w, http.StatusConflict, codeRefused, errNoPane.Error())
		return "", "", false
	}
	return id, pane, true
}

func (s *Server) handlePane(w http.ResponseWriter, r *http.Request) {
	session, pane, ok := s.paneOfRequest(w, r)
	if !ok {
		return
	}
	snapshot, err := s.panes.snapshot(session, pane)
	if err != nil {
		writeError(w, http.StatusConflict, codeRefused, errNoPane.Error())
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (s *Server) handlePaneEvents(w http.ResponseWriter, r *http.Request) {
	session, pane, ok := s.paneOfRequest(w, r)
	if !ok {
		return
	}
	r, leave := s.enterStream(r)
	defer leave()
	l, err := s.panes.subscribeAs(deviceFrom(r.Context()).ID, session, pane)
	if err != nil {
		writeError(w, http.StatusConflict, codeRefused, errNoPane.Error())
		return
	}
	defer s.panes.unsubscribe(session, pane, l)
	s.streamFrames(w, r, l)
}
