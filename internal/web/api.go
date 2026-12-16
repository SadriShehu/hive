package web

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sadrishehu/hive/internal/store"
	"github.com/sadrishehu/hive/internal/tracker"
)

const (
	textLimit      = 64 << 10
	keysLimit      = 8
	tailDefault    = 200
	tailLimit      = 500
	feedDefault    = 100
	feedLimit      = 500
	keySettle      = 200 * time.Millisecond
	codeScreenMove = "screen_changed"
)

var unguardedKeys = []string{"Escape", "C-c"}

type paneLocks struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func (p *paneLocks) lock(pane string) func() {
	p.mu.Lock()
	if p.locks == nil {
		p.locks = map[string]*sync.Mutex{}
	}
	l, ok := p.locks[pane]
	if !ok {
		l = &sync.Mutex{}
		p.locks[pane] = l
	}
	p.mu.Unlock()
	l.Lock()
	return l.Unlock
}

func (s *Server) mountAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/state", s.handleState)
	mux.HandleFunc("GET /api/events", s.handleEvents)
	mux.HandleFunc("GET /api/pane", s.handlePane)
	mux.HandleFunc("GET /api/pane/events", s.handlePaneEvents)
	mux.HandleFunc("GET /api/tail", s.handleTail)
	mux.HandleFunc("POST /api/send", s.handleSend)
	mux.HandleFunc("POST /api/keys", s.handleKeys)
	mux.HandleFunc("POST /api/stop", s.handleStop)
	mux.HandleFunc("POST /api/reopen", s.handleReopen)
	mux.HandleFunc("GET /api/session", s.handleSession)
	mux.HandleFunc("GET /api/team/task", s.handleTeamTask)
	mux.HandleFunc("GET /api/team/feed", s.handleTeamFeed)
	mux.HandleFunc("POST /api/team/say", s.handleTeamSay)
	mux.HandleFunc("POST /api/team/read", s.handleTeamRead)
}

func (s *Server) audit(r *http.Request, format string, args ...any) {
	device := deviceFrom(r.Context())
	s.logf("web: device %s %q: %s", device.ID, device.Name, fmt.Sprintf(format, args...))
}

func (s *Server) changed() {
	go func() {
		if err := s.hub.refresh(); err != nil {
			s.logf("web: refresh: %v", err)
		}
	}()
}

func (s *Server) sessionNamed(w http.ResponseWriter, id string) (store.Session, bool) {
	if id == "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, "say which session: id")
		return store.Session{}, false
	}
	if err := s.hub.fresh(watchedEvery); err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return store.Session{}, false
	}
	found, known := s.hub.session(id)
	if !known {
		writeError(w, http.StatusNotFound, codeNotFound, "hive has no session "+id)
		return store.Session{}, false
	}
	return found, true
}

func refuse(w http.ResponseWriter, err error) {
	writeError(w, http.StatusConflict, codeRefused, err.Error())
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	if err := s.hub.fresh(watchedEvery); err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	if r.URL.Query().Get("all") == "1" {
		writeJSON(w, http.StatusOK, s.hub.allHistory())
		return
	}
	writeJSON(w, http.StatusOK, s.hub.current())
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	if err := s.hub.fresh(watchedEvery); err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	id := r.URL.Query().Get("id")
	for _, session := range s.hub.withFullTexts().Sessions {
		if session.ID == id {
			writeJSON(w, http.StatusOK, session)
			return
		}
	}
	writeError(w, http.StatusNotFound, codeNotFound, "no session "+strconv.Quote(id))
}

func (s *Server) handleTeamTask(w http.ResponseWriter, r *http.Request) {
	if err := s.hub.fresh(watchedEvery); err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	team, number := r.URL.Query().Get("team"), r.URL.Query().Get("n")
	for _, t := range s.hub.withFullTexts().Teams {
		if t.ID != team {
			continue
		}
		for _, task := range t.Tasks {
			if strconv.Itoa(task.N) == number {
				writeJSON(w, http.StatusOK, task)
				return
			}
		}
	}
	writeError(w, http.StatusNotFound, codeNotFound, "no task "+strconv.Quote(number)+" in team "+strconv.Quote(team))
}

func clamped(text string, fallback, limit int) int {
	n, err := strconv.Atoi(text)
	if err != nil || n < 1 {
		return fallback
	}
	return min(n, limit)
}

type tailLine struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type tailReply struct {
	ID    string     `json:"id"`
	Lines []tailLine `json:"lines"`
}

func (s *Server) handleTail(w http.ResponseWriter, r *http.Request) {
	session, ok := s.sessionNamed(w, r.URL.Query().Get("id"))
	if !ok {
		return
	}
	lines, err := s.cfg.Backend.Tail(session, clamped(r.URL.Query().Get("n"), tailDefault, tailLimit))
	if err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	reply := tailReply{ID: session.ID, Lines: []tailLine{}}
	for _, line := range lines {
		reply.Lines = append(reply.Lines, tailLine{Role: line.Role, Text: line.Text})
	}
	writeJSON(w, http.StatusOK, reply)
}

type sendRequest struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type sendReply struct {
	Result string `json:"result"`
	ID     string `json:"id,omitempty"`
}

func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	var req sendRequest
	if !readJSON(w, r, &req) {
		return
	}
	switch {
	case strings.TrimSpace(req.Text) == "":
		writeError(w, http.StatusBadRequest, codeBadRequest, "there is nothing to send")
		return
	case len(req.Text) > textLimit:
		writeError(w, http.StatusBadRequest, codeBadRequest, "the message is larger than 64 KiB")
		return
	}
	session, ok := s.sessionNamed(w, req.ID)
	if !ok {
		return
	}
	defer s.changed()
	if session.Pane != "" {
		defer s.panesBusy.lock(session.Pane)()
		result, err := s.cfg.Backend.Send(session, req.Text)
		if err != nil {
			refuse(w, err)
			return
		}
		s.audit(r, "send to %s: %s", session.ID, result)
		writeJSON(w, http.StatusOK, sendReply{Result: result, ID: session.ID})
		return
	}
	if err := tracker.InputRefusal(session); err != nil {
		refuse(w, err)
		return
	}
	launched, err := s.cfg.Backend.Resume(session, req.Text)
	if err != nil {
		refuse(w, err)
		return
	}
	s.audit(r, "send to %s: reopened with the message as %s", session.ID, launched.SessionID)
	writeJSON(w, http.StatusOK, sendReply{Result: "reopened with your message", ID: launched.SessionID})
}

type keysRequest struct {
	ID    string   `json:"id"`
	Keys  []string `json:"keys"`
	Hash  string   `json:"hash"`
	Force bool     `json:"force"`
}

type keysReply struct {
	Pane Pane `json:"pane"`
}

type screenChanged struct {
	Error string `json:"error"`
	Code  string `json:"code"`
	Pane  Pane   `json:"pane"`
}

func keysRefusal(keys []string) string {
	if len(keys) == 0 || len(keys) > keysLimit {
		return fmt.Sprintf("send 1 to %d keys", keysLimit)
	}
	allowed := tracker.AllowedKeys()
	for _, key := range keys {
		if !slices.Contains(allowed, key) {
			return fmt.Sprintf("hive doesn't press %q; the keys are %s", key, strings.Join(allowed, " "))
		}
	}
	return ""
}

func guarded(keys []string) bool {
	return slices.ContainsFunc(keys, func(key string) bool { return !slices.Contains(unguardedKeys, key) })
}

func (s *Server) handleKeys(w http.ResponseWriter, r *http.Request) {
	var req keysRequest
	if !readJSON(w, r, &req) {
		return
	}
	if sentence := keysRefusal(req.Keys); sentence != "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, sentence)
		return
	}
	session, ok := s.sessionNamed(w, req.ID)
	if !ok {
		return
	}
	if err := tracker.KeyRefusal(session, session.Pane != ""); err != nil {
		refuse(w, err)
		return
	}
	defer s.panesBusy.lock(session.Pane)()
	if guarded(req.Keys) && !req.Force {
		now, err := s.panes.snapshot(session.ID, session.Pane)
		if err != nil {
			refuse(w, errNoPane)
			return
		}
		if now.Hash != req.Hash {
			writeJSON(w, http.StatusConflict, screenChanged{Error: "the screen changed; look again before you send the key",
				Code: codeScreenMove, Pane: now})
			return
		}
	}
	if err := s.cfg.Backend.Keys(session, req.Keys); err != nil {
		refuse(w, err)
		return
	}
	s.audit(r, "keys to %s: %s", session.ID, strings.Join(req.Keys, " "))
	time.Sleep(s.keySettle)
	after, err := s.panes.snapshot(session.ID, session.Pane)
	if err != nil {
		after = Pane{ID: session.ID}
	}
	s.changed()
	writeJSON(w, http.StatusOK, keysReply{Pane: after})
}

type idRequest struct {
	ID string `json:"id"`
}

type idReply struct {
	ID string `json:"id"`
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if !readJSON(w, r, &req) {
		return
	}
	session, ok := s.sessionNamed(w, req.ID)
	if !ok {
		return
	}
	if refusal := stopAction(session); !refusal.OK {
		writeError(w, http.StatusConflict, codeRefused, refusal.Reason)
		return
	}
	if err := s.cfg.Backend.Stop(session); err != nil {
		refuse(w, err)
		return
	}
	s.audit(r, "stop %s", session.ID)
	s.changed()
	writeJSON(w, http.StatusOK, struct{}{})
}

func (s *Server) handleReopen(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if !readJSON(w, r, &req) {
		return
	}
	session, ok := s.sessionNamed(w, req.ID)
	if !ok {
		return
	}
	if session.Live() {
		writeError(w, http.StatusConflict, codeRefused, "it is still running")
		return
	}
	launched, err := s.cfg.Backend.Resume(session, "")
	if err != nil {
		refuse(w, err)
		return
	}
	id := launched.SessionID
	if id == "" {
		id = session.ID
	}
	s.audit(r, "reopen %s as %s", session.ID, id)
	s.changed()
	writeJSON(w, http.StatusOK, idReply{ID: id})
}

func (s *Server) teamNamed(w http.ResponseWriter, id string) bool {
	if id == "" {
		writeError(w, http.StatusBadRequest, codeBadRequest, "say which team: team")
		return false
	}
	if err := s.hub.fresh(watchedEvery); err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return false
	}
	if !s.hub.hasTeam(id) {
		writeError(w, http.StatusNotFound, codeNotFound, "hive has no team "+id)
		return false
	}
	return true
}

type feedReply struct {
	Team     string              `json:"team"`
	Messages []Message           `json:"messages"`
	Waiting  map[string][]string `json:"waiting"`
}

func (s *Server) handleTeamFeed(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	team := query.Get("team")
	if !s.teamNamed(w, team) {
		return
	}
	messages, err := s.cfg.Backend.TeamFeed(team, clamped(query.Get("n"), feedDefault, feedLimit))
	if err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	after, _ := strconv.ParseInt(query.Get("after"), 10, 64)
	messages = slices.DeleteFunc(messages, func(m store.Message) bool { return m.ID <= after })
	waiting, err := s.cfg.Backend.TeamWaiting(team)
	if err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	reply := feedReply{Team: team, Messages: messagesOf(messages), Waiting: map[string][]string{}}
	for id, roles := range waiting {
		reply.Waiting[strconv.FormatInt(id, 10)] = roles
	}
	writeJSON(w, http.StatusOK, reply)
}

type sayRequest struct {
	Team string `json:"team"`
	To   string `json:"to"`
	Text string `json:"text"`
}

type resultReply struct {
	Result string `json:"result"`
}

func (s *Server) handleTeamSay(w http.ResponseWriter, r *http.Request) {
	var req sayRequest
	if !readJSON(w, r, &req) {
		return
	}
	switch {
	case strings.TrimSpace(req.Text) == "":
		writeError(w, http.StatusBadRequest, codeBadRequest, "there is nothing to say")
		return
	case len(req.Text) > textLimit:
		writeError(w, http.StatusBadRequest, codeBadRequest, "the message is larger than 64 KiB")
		return
	}
	if !s.teamNamed(w, req.Team) {
		return
	}
	if req.To == "" {
		req.To = store.ToAll
	}
	result, err := s.cfg.Backend.TeamSay(req.Team, req.To, req.Text)
	if err != nil {
		refuse(w, err)
		return
	}
	s.audit(r, "say to %s of team %s: %s", req.To, req.Team, result)
	s.changed()
	writeJSON(w, http.StatusOK, resultReply{Result: result})
}

type readRequest struct {
	Team string `json:"team"`
	UpTo int64  `json:"up_to"`
}

func (s *Server) handleTeamRead(w http.ResponseWriter, r *http.Request) {
	var req readRequest
	if !readJSON(w, r, &req) {
		return
	}
	if !s.teamNamed(w, req.Team) {
		return
	}
	if err := s.cfg.Backend.TeamRead(req.Team, req.UpTo); err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	s.changed()
	writeJSON(w, http.StatusOK, struct{}{})
}
