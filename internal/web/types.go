package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/ops"
	"github.com/sadrishehu/hive/internal/store"
	"github.com/sadrishehu/hive/internal/tracker"
	"github.com/sadrishehu/hive/internal/tree"
)

type Backend interface {
	Refresh() ([]store.Session, error)
	Sync(ctx context.Context) error
	Tail(s store.Session, n int) ([]agent.Line, error)
	Capture(pane string) (string, error)
	CanResume(s store.Session) error
	Resume(s store.Session, prompt string) (tracker.Launched, error)
	Send(s store.Session, text string) (string, error)
	Keys(s store.Session, keys []string) error
	Stop(s store.Session) error
	Usages() (map[string]store.Usage, error)
	Teams() (ops.TeamSnapshot, error)
	TeamFeed(teamID string, n int) ([]store.Message, error)
	TeamWaiting(teamID string) (map[int64][]string, error)
	TeamSay(teamID, to, text string) (string, error)
	TeamRead(teamID string, upTo int64) error
}

type Action struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason"`
}

type SendAction struct {
	OK      bool   `json:"ok"`
	Reason  string `json:"reason"`
	Reopens bool   `json:"reopens"`
}

type Actions struct {
	Send   SendAction `json:"send"`
	Keys   Action     `json:"keys"`
	Stop   Action     `json:"stop"`
	Reopen Action     `json:"reopen"`
}

type Session struct {
	ID             string  `json:"id"`
	ShortID        string  `json:"short_id"`
	ParentID       string  `json:"parent_id,omitempty"`
	Tool           string  `json:"tool"`
	Kind           string  `json:"kind"`
	Status         string  `json:"status"`
	StatusAt       int64   `json:"status_at"`
	Title          string  `json:"title,omitempty"`
	Cwd            string  `json:"cwd,omitempty"`
	Folder         string  `json:"folder,omitempty"`
	Model          string  `json:"model,omitempty"`
	Live           bool    `json:"live"`
	HasPane        bool    `json:"has_pane"`
	Untracked      bool    `json:"untracked"`
	TeamID         string  `json:"team_id,omitempty"`
	Role           string  `json:"role,omitempty"`
	LastPrompt     string  `json:"last_prompt,omitempty"`
	LastPromptMore bool    `json:"last_prompt_more,omitempty"`
	CreatedAt      int64   `json:"created_at"`
	UpdatedAt      int64   `json:"updated_at"`
	Actions        Actions `json:"actions"`
}

type Member struct {
	Role      string `json:"role"`
	Tool      string `json:"tool"`
	Model     string `json:"model,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	Prompt    string `json:"prompt,omitempty"`
	Left      bool   `json:"left"`
}

type Task struct {
	N         int    `json:"n"`
	Title     string `json:"title"`
	Body      string `json:"body,omitempty"`
	BodyMore  bool   `json:"body_more,omitempty"`
	Status    string `json:"status"`
	Owner     string `json:"owner,omitempty"`
	After     []int  `json:"after"`
	Note      string `json:"note,omitempty"`
	UpdatedAt int64  `json:"updated_at"`
}

type Team struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	ParentID      string   `json:"parent_id,omitempty"`
	Goal          string   `json:"goal,omitempty"`
	Cwd           string   `json:"cwd"`
	Workspace     string   `json:"workspace"`
	Status        string   `json:"status"`
	Paused        bool     `json:"paused"`
	Lead          string   `json:"lead,omitempty"`
	Unread        int      `json:"unread"`
	LastMessageID int64    `json:"last_message_id"`
	Members       []Member `json:"members"`
	Tasks         []Task   `json:"tasks"`
}

type Counts struct {
	Attention int `json:"attention"`
	Working   int `json:"working"`
	Idle      int `json:"idle"`
}

type Snapshot struct {
	At       int64     `json:"at"`
	Counts   Counts    `json:"counts"`
	Sessions []Session `json:"sessions"`
	Teams    []Team    `json:"teams"`
}

type Message struct {
	ID   int64  `json:"id"`
	From string `json:"from"`
	To   string `json:"to"`
	Body string `json:"body"`
	Kind string `json:"kind"`
	At   int64  `json:"at"`
}

const (
	recentWindow  = 24 * time.Hour
	shownTextMax  = 200
	lineBreakers  = "\r\n"
	compressAbove = 1024
)

func firstLine(text string) (line string, more bool) {
	line = strings.TrimLeftFunc(text, unicode.IsSpace)
	if at := strings.IndexAny(line, lineBreakers); at >= 0 {
		line = line[:at]
	}
	if runes := []rune(line); len(runes) > shownTextMax {
		line = string(runes[:shownTextMax])
	}
	return line, line != text
}

func (in stateInput) shown(text string) (string, bool) {
	if in.fullText {
		return text, false
	}
	return firstLine(text)
}

type stateInput struct {
	now         int64
	sessions    []store.Session
	teams       ops.TeamSnapshot
	usages      map[string]store.Usage
	lastMessage map[string]int64
	canResume   func(store.Session) error
	allHistory  bool
	fullText    bool
}

func buildState(in stateInput) Snapshot {
	roots := tree.DropEmpty(tree.BuildTeams(in.sessions, in.teams.Teams, in.teams.Members))
	if !in.allHistory {
		roots = tree.Recent(roots, in.now-recentWindow.Milliseconds())
	}
	shortIDs := ops.ShortIDs(in.sessions)
	state := Snapshot{At: in.now, Counts: countsOf(in.sessions), Sessions: []Session{}, Teams: teamsOf(in)}
	seen := map[string]bool{}
	tree.Walk(roots, func(n *tree.Node, _ string) {
		if n.Team != nil || seen[n.ID] {
			return
		}
		seen[n.ID] = true
		state.Sessions = append(state.Sessions, sessionOf(n, shortIDs, in))
	})
	return state
}

func sessionOf(n *tree.Node, shortIDs map[string]string, in stateInput) Session {
	s := n.Session
	short, known := shortIDs[s.ID]
	if !known {
		short = ops.MinShortID(s.ID)
	}
	folder := ""
	if s.Cwd != "" {
		folder = filepath.Base(s.Cwd)
	}
	prompt, promptMore := in.shown(s.LastPrompt)
	return Session{
		ID: s.ID, ShortID: short, ParentID: s.ParentID, Tool: s.Tool, Kind: s.Kind, Status: s.Status, StatusAt: s.StatusAt,
		Title: s.Title, Cwd: s.Cwd, Folder: folder, Model: in.usages[s.ID].Model, Live: s.Live(),
		HasPane: ownPane(s) != "", Untracked: s.Synthetic(), TeamID: n.TeamID, Role: n.Role,
		LastPrompt: prompt, LastPromptMore: promptMore, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt, Actions: actionsOf(s, in.canResume),
	}
}

func ownPane(s store.Session) string {
	if s.Kind == store.KindInternal {
		return ""
	}
	return s.Pane
}

func actionsOf(s store.Session, canResume func(store.Session) error) Actions {
	hasPane := s.Pane != ""
	return Actions{Send: sendAction(s, hasPane, canResume), Keys: action(tracker.KeyRefusal(s, hasPane)),
		Stop: stopAction(s), Reopen: reopenAction(s, canResume)}
}

func action(refusal error) Action {
	if refusal != nil {
		return Action{Reason: refusal.Error()}
	}
	return Action{OK: true}
}

func sendAction(s store.Session, hasPane bool, canResume func(store.Session) error) SendAction {
	if hasPane {
		return SendAction{OK: true}
	}
	if err := tracker.InputRefusal(s); err != nil {
		return SendAction{Reason: err.Error()}
	}
	if err := canResume(s); err != nil {
		return SendAction{Reason: err.Error()}
	}
	return SendAction{OK: true, Reopens: true}
}

func stopAction(s store.Session) Action {
	if !s.Live() {
		return Action{Reason: "it isn't running"}
	}
	return action(tracker.StopRefusal(s))
}

func reopenAction(s store.Session, canResume func(store.Session) error) Action {
	if s.Live() {
		return Action{Reason: "it is still running"}
	}
	return action(canResume(s))
}

func countsOf(sessions []store.Session) Counts {
	var c Counts
	for _, s := range sessions {
		switch {
		case !s.Live():
		case s.Status == store.StatusAttention:
			c.Attention++
		case s.Kind == store.KindInternal:
		case s.Status == store.StatusWorking:
			c.Working++
		case s.Status == store.StatusIdle:
			c.Idle++
		}
	}
	return c
}

func teamsOf(in stateInput) []Team {
	out := []Team{}
	for _, t := range in.teams.Teams {
		team := Team{ID: t.ID, Name: t.Name, ParentID: t.CreatedBy, Goal: t.Goal, Cwd: t.Cwd, Workspace: t.Workspace,
			Status: t.Status, Paused: t.Paused, Lead: t.LeadRole, Unread: in.teams.Unread[t.ID],
			LastMessageID: in.lastMessage[t.ID], Members: []Member{}, Tasks: []Task{}}
		for _, m := range in.teams.Members {
			if m.TeamID == t.ID {
				team.Members = append(team.Members, Member{Role: m.Role, Tool: m.Tool, Model: m.Model,
					SessionID: m.SessionID, Prompt: m.Prompt, Left: !m.Active()})
			}
		}
		for _, k := range in.teams.Tasks {
			if k.TeamID == t.ID {
				after := k.After
				if after == nil {
					after = []int{}
				}
				body, bodyMore := in.shown(k.Body)
				team.Tasks = append(team.Tasks, Task{N: k.N, Title: k.Title, Body: body, BodyMore: bodyMore, Status: k.Status,
					Owner: k.Owner, After: after, Note: k.Note, UpdatedAt: k.UpdatedAt})
			}
		}
		out = append(out, team)
	}
	return out
}

func messagesOf(messages []store.Message) []Message {
	out := []Message{}
	for _, m := range messages {
		out = append(out, Message{ID: m.ID, From: m.From, To: m.To, Body: m.Body, Kind: m.Kind, At: m.At})
	}
	return out
}

func hashOfPart(part any) string {
	data, _ := json.Marshal(part)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}
