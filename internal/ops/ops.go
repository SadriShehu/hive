package ops

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/sadrishehu/hive/internal/account"
	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/fusion"
	"github.com/sadrishehu/hive/internal/gitx"
	"github.com/sadrishehu/hive/internal/store"
	"github.com/sadrishehu/hive/internal/tmux"
	"github.com/sadrishehu/hive/internal/tracker"
	"github.com/sadrishehu/hive/internal/usage"
)

// Ops is everything a front end (the TUI, the web server) asks of the outside world. Live drives the
// tracker and tmux; tests substitute a fake.
type Ops interface {
	Refresh() ([]store.Session, error)
	Sync(ctx context.Context) error
	Tail(s store.Session, n int) ([]agent.Line, error)
	Capture(pane string) (string, error)
	Focus(pane string) error
	Launch(o tracker.LaunchOptions) (tracker.Launched, error)
	CanResume(s store.Session) error
	Resume(s store.Session, prompt string) (tracker.Launched, error)
	Send(s store.Session, text string) (string, error)
	Stop(s store.Session) error
	Trash(s store.Session) ([]store.Session, error)
	Trashed() ([]store.Session, error)
	Restore(s store.Session) ([]store.Session, error)
	Purge(s store.Session) (tracker.Purged, error)
	Copy(text string) error
	Popup(command string) error           // run a shell command in a tmux popup
	Tools() []string                      // tools that can be started here
	Models(tool string) ([]string, error) // what tool can run, as it names them; may take a second
	Fusion() fusion.Settings              // what auto means
	Usages() (map[string]store.Usage, error)
	Usage(ctx context.Context, s store.Session) (store.Usage, error)
	Quotas() (map[string]store.Quota, error) // each tool account's last reported rate limits

	// Teams. The user writes to a team as "you", through the same mailbox
	// the members use.
	Teams() (TeamSnapshot, error)
	TeamTemplates() []TeamTemplate // the [[team]] templates the config holds, for the new-team form
	TeamFeed(teamID string, n int) ([]store.Message, error)
	TeamWaiting(teamID string) (map[int64][]string, error) // message ID -> roles it still waits for
	TeamSay(teamID, to, text string) (string, error)       // to: a role or "all"; says what happened to each
	TeamPause(teamID string, paused bool) error
	TeamLead(teamID, role string) error // "" for the user
	TeamStop(teamID string) (int, error)
	TeamStart(o tracker.TeamOptions) (string, error)
	TeamRead(teamID string, upTo int64) error
	TeamRunning(teamID string) ([]string, error) // roles whose agents run, panes only too
	TeamBranches(teamID string) (BranchReport, error)
	Changes(s store.Session, teamID, role string) (tracker.ChangeReport, error)
	TeamTaskAdd(teamID, title, body, owner string, after []int) (store.Task, error)
	TeamTaskEdit(teamID string, n int, title, body, owner string, after []int) (store.Task, error)
	TeamTaskDone(teamID string, n int, note string) (store.Task, error)
	TeamTaskBlock(teamID string, n int, why string) (store.Task, error)
	TrashTeam(tm store.Team) ([]store.Session, error)
	RestoreTeam(tm store.Team) ([]store.Session, error)
	PurgeTeam(tm store.Team) (tracker.Purged, error)
}

// TeamSnapshot is every team, who is on them, the teams in the trash, and how
// many channel messages the user hasn't read.
type TeamSnapshot struct {
	Teams   []store.Team
	Trashed []store.Team // in the trash
	Members []store.Member
	Unread  map[string]int
	Tasks   []store.Task // every team's board
}

// TeamTemplate is a [[team]] table of config.toml, as the new-team form fills
// itself from it. It is TUI-facing so the form needn't know about adapters.
type TeamTemplate struct {
	Name      string
	Goal      string
	Lead      string // a tool[:model], or none
	Cwd       string
	Worktrees bool
	Members   []TeamTemplateMember
}

// TeamTemplateMember is one member of a TeamTemplate.
type TeamTemplateMember struct {
	Role   string
	Tool   string
	Model  string
	Prompt string
}

type Live struct {
	st        *store.Store
	adapters  []agent.Adapter
	models    usage.Catalog
	fusion    fusion.Settings
	templates []TeamTemplate
	accounts  []account.Account

	mu        sync.Mutex
	refresher *tracker.Tracker // long-lived: it remembers process folders
}

// NewLive returns the Ops that act on this machine.
func NewLive(st *store.Store, adapters []agent.Adapter, models usage.Catalog, settings fusion.Settings, templates []TeamTemplate, accounts []account.Account) *Live {
	return &Live{accounts: accounts, st: st, adapters: adapters, models: models, fusion: settings, templates: templates,
		refresher: tracker.New(st, adapters, &tracker.System{})}
}

// tracker returns a tracker with a fresh view of processes and panes.
func (o *Live) tracker() *tracker.Tracker {
	tr := tracker.New(o.st, o.adapters, &tracker.System{})
	tr.Models = o.models
	tr.Fusion = o.fusion
	tr.Accounts = o.accounts
	return tr
}

func (o *Live) Usages() (map[string]store.Usage, error) { return o.tracker().AllUsage() }

func (o *Live) Quotas() (map[string]store.Quota, error) { return o.st.Quotas() }

func (o *Live) Usage(ctx context.Context, s store.Session) (store.Usage, error) {
	return o.tracker().Usage(ctx, s)
}

func (o *Live) Refresh() ([]store.Session, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.refresher.World = &tracker.System{}
	return o.refresher.Refresh()
}

func (o *Live) Sync(ctx context.Context) error {
	_, err := o.tracker().Sync(ctx)
	return err
}

func (o *Live) Tail(s store.Session, n int) ([]agent.Line, error) { return o.tracker().Tail(s, n) }
func (o *Live) Capture(pane string) (string, error)               { return tmux.Capture(pane) }
func (o *Live) Focus(pane string) error                           { return tmux.Focus(pane) }
func (o *Live) CanResume(s store.Session) error                   { return o.tracker().CanResume(s) }
func (o *Live) Stop(s store.Session) error                        { return o.tracker().Stop(s) }
func (o *Live) Trash(s store.Session) ([]store.Session, error)    { return o.tracker().Trash(s) }
func (o *Live) Trashed() ([]store.Session, error)                 { return o.st.Trashed() }
func (o *Live) Restore(s store.Session) ([]store.Session, error)  { return o.tracker().Restore(s) }

func (o *Live) Purge(s store.Session) (tracker.Purged, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return o.tracker().Purge(ctx, s)
}

func (o *Live) Launch(opts tracker.LaunchOptions) (tracker.Launched, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return o.tracker().Launch(ctx, opts)
}

func (o *Live) Models(tool string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return o.tracker().ToolModels(ctx, tool)
}

func (o *Live) Fusion() fusion.Settings { return o.fusion }

func (o *Live) Resume(s store.Session, prompt string) (tracker.Launched, error) {
	return o.tracker().Resume(s, prompt, tracker.LaunchOptions{})
}

func (o *Live) Keys(s store.Session, keys []string) error { return o.tracker().Keys(s, keys) }

func (o *Live) Send(s store.Session, text string) (string, error) {
	return o.tracker().Send(s, text, tracker.LaunchOptions{})
}

// Copy puts text on the tmux paste buffer and, on macOS, the clipboard.
func (o *Live) Copy(text string) error {
	_, err := tmux.Run("set-buffer", "--", text)
	if runtime.GOOS == "darwin" {
		cmd := exec.Command("pbcopy")
		cmd.Stdin = strings.NewReader(text)
		err = cmd.Run()
	}
	return err
}

func (o *Live) Popup(command string) error {
	_, err := tmux.Run("display-popup", "-E", "-w", "95%", "-h", "90%", command)
	return err
}

func (o *Live) Tools() []string { return o.tracker().InstalledTools() }

func (o *Live) TeamTemplates() []TeamTemplate { return o.templates }

func (o *Live) Teams() (TeamSnapshot, error) {
	var snap TeamSnapshot
	var err error
	if snap.Teams, err = o.st.Teams(); err != nil {
		return snap, err
	}
	if snap.Trashed, err = o.st.TrashedTeams(); err != nil {
		return snap, err
	}
	if snap.Members, err = o.st.AllMembers(); err != nil {
		return snap, err
	}
	if snap.Tasks, err = o.st.AllTasks(); err != nil {
		return snap, err
	}
	snap.Unread, err = o.st.Unread()
	return snap, err
}

func (o *Live) TrashTeam(tm store.Team) ([]store.Session, error) { return o.tracker().TrashTeam(tm) }
func (o *Live) RestoreTeam(tm store.Team) ([]store.Session, error) {
	return o.tracker().RestoreTeam(tm)
}

func (o *Live) PurgeTeam(tm store.Team) (tracker.Purged, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return o.tracker().PurgeTeam(ctx, tm)
}

func (o *Live) TeamFeed(teamID string, n int) ([]store.Message, error) {
	return o.st.Messages(teamID, n, false)
}

func (o *Live) TeamWaiting(teamID string) (map[int64][]string, error) {
	return o.st.WaitingByMessage(teamID)
}

func (o *Live) TeamSay(teamID, to, text string) (string, error) {
	tm, err := o.st.TeamByID(teamID)
	if err != nil {
		return "", err
	}
	_, sent, err := o.tracker().Say(tm, store.FromYou, to, text, false)
	if err != nil {
		return "", err
	}
	var parts []string
	for _, s := range sent {
		parts = append(parts, s.Role+": "+s.How)
	}
	return strings.Join(parts, " · "), nil
}

func (o *Live) TeamPause(teamID string, paused bool) error {
	tm, err := o.st.TeamByID(teamID)
	if err != nil {
		return err
	}
	return o.tracker().SetPaused(tm, paused)
}

func (o *Live) TeamLead(teamID, role string) error {
	tm, err := o.st.TeamByID(teamID)
	if err != nil {
		return err
	}
	return o.tracker().SetLead(tm, role)
}

func (o *Live) TeamStop(teamID string) (int, error) {
	tm, err := o.st.TeamByID(teamID)
	if err != nil {
		return 0, err
	}
	return o.tracker().StopTeam(tm)
}

func (o *Live) TeamRunning(teamID string) ([]string, error) {
	tm, err := o.st.TeamByID(teamID)
	if err != nil {
		return nil, err
	}
	return o.tracker().TeamRunning(tm)
}

func (o *Live) TeamBranches(teamID string) (BranchReport, error) {
	tm, err := o.st.TeamByID(teamID)
	if err != nil {
		return BranchReport{}, err
	}
	rep := BranchReport{Worktrees: tm.Workspace == store.WorkspaceWorktrees}
	if rep.Worktrees {
		trees, base, err := o.tracker().TeamWorktrees(tm)
		rep.Trees, rep.Base = trees, base
		return rep, err
	}
	head, err := gitx.Head(tm.Cwd)
	if err != nil {
		return rep, err
	}
	rep.Head = head
	rep.Uncommitted, err = gitx.Uncommitted(tm.Cwd)
	return rep, err
}

func (o *Live) Changes(s store.Session, teamID, role string) (tracker.ChangeReport, error) {
	return o.tracker().Changes(s.Cwd, teamID, role)
}

func (o *Live) TeamStart(opts tracker.TeamOptions) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tm, launched, err := o.tracker().NewTeam(ctx, opts)
	if err != nil {
		return "", err
	}
	started, failed := 0, ""
	for _, l := range launched {
		if l.Err == nil {
			started++
		} else if failed == "" {
			failed = l.Member.Role + ": " + l.Err.Error()
		}
	}
	text := fmt.Sprintf("team %s: %d of %d members started", tm.Name, started, len(launched))
	if failed != "" {
		return text, errors.New(text + "; " + failed)
	}
	return text, nil
}

func (o *Live) TeamRead(teamID string, upTo int64) error { return o.st.MarkRead(teamID, upTo) }

// Task changes come from the tree, as the user: the same tracker calls the
// `hive team task` commands make.
func (o *Live) TeamTaskAdd(teamID, title, body, owner string, after []int) (store.Task, error) {
	tm, err := o.st.TeamByID(teamID)
	if err != nil {
		return store.Task{}, err
	}
	task, _, err := o.tracker().AddTask(tm, store.FromYou, title, body, owner, after)
	return task, err
}

func (o *Live) TeamTaskEdit(teamID string, n int, title, body, owner string, after []int) (store.Task, error) {
	tm, err := o.st.TeamByID(teamID)
	if err != nil {
		return store.Task{}, err
	}
	return o.tracker().EditTask(tm, n, title, body, owner, after)
}

func (o *Live) TeamTaskDone(teamID string, n int, note string) (store.Task, error) {
	tm, err := o.st.TeamByID(teamID)
	if err != nil {
		return store.Task{}, err
	}
	task, _, _, err := o.tracker().DoneTask(tm, store.FromYou, n, note)
	return task, err
}

func (o *Live) TeamTaskBlock(teamID string, n int, why string) (store.Task, error) {
	tm, err := o.st.TeamByID(teamID)
	if err != nil {
		return store.Task{}, err
	}
	task, _, err := o.tracker().BlockTask(tm, store.FromYou, n, why)
	return task, err
}
