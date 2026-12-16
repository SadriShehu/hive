package tracker

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sadrishehu/hive/internal/account"
	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/store"
	"github.com/sadrishehu/hive/internal/tmux"
)

type accountWorld struct {
	tr      *Tracker
	w       *fakeWorld
	opened  []tmux.Window
	killed  []string
	nextPID int
}

func newAccountWorld(t *testing.T, backups ...string) *accountWorld {
	t.Helper()
	tr, w := newWorld(t)
	w.panes = []tmux.Pane{{ID: "%1", PID: 100, Session: "work"}}
	w.add(100, 80, "claude")
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	tr.Accounts = accountsSetUp(t, w, backups...)
	tr.Pause = func(time.Duration) {}
	world := &accountWorld{tr: tr, w: w, nextPID: 500}
	tr.HasPane = func(pane string) bool {
		return slices.ContainsFunc(w.panes, func(p tmux.Pane) bool { return p.ID == pane })
	}
	tr.KillPane = func(pane string) error {
		world.killed = append(world.killed, pane)
		for _, p := range w.panes {
			if p.ID == pane {
				delete(w.procs, p.PID)
			}
		}
		w.panes = slices.DeleteFunc(w.panes, func(p tmux.Pane) bool { return p.ID == pane })
		return nil
	}
	tr.StartWindow = func(win tmux.Window) (tmux.Pane, error) {
		world.opened = append(world.opened, win)
		world.nextPID++
		pane := tmux.Pane{ID: "%9", PID: world.nextPID, Session: win.Session}
		w.add(pane.PID, 80, "claude --resume A")
		w.panes = append(w.panes, pane)
		return pane, nil
	}
	claudeHook(t, tr, w, 100, "A", agent.Start)
	return world
}

func accountsSetUp(t *testing.T, w *fakeWorld, names ...string) []account.Account {
	t.Helper()
	defaultDir := filepath.Join(t.TempDir(), "claude")
	w.env[account.ConfigDirEnv] = defaultDir
	var accounts []account.Account
	for _, name := range names {
		backup := account.Account{Tool: "claude", Name: name, ConfigDir: filepath.Join(t.TempDir(), "claude-"+name)}
		if _, err := backup.Setup(defaultDir); err != nil {
			t.Fatal(err)
		}
		accounts = append(accounts, backup)
	}
	return accounts
}

func (a *accountWorld) session(t *testing.T) store.Session {
	t.Helper()
	return get(t, a.tr, "claude:A")
}

func TestLimitedSessionStopsAndReopensWithTheBackupAccount(t *testing.T) {
	world := newAccountWorld(t, "backup")

	next, launched, err := world.tr.SwitchLimitedAccount(world.session(t), account.Default)
	if err != nil {
		t.Fatal(err)
	}
	if next != "backup" || launched.SessionID != "claude:A" {
		t.Fatalf("next = %q, launched = %+v, want backup and claude:A", next, launched)
	}
	if !slices.Equal(world.killed, []string{"%1"}) {
		t.Fatalf("killed = %v, want the old pane %%1", world.killed)
	}
	if len(world.opened) != 1 {
		t.Fatalf("opened %d windows, want 1", len(world.opened))
	}
	win := world.opened[0]
	command := strings.Join(win.Argv, " ")
	if !strings.Contains(command, "--resume A") || !strings.Contains(command, "Continue from where you stopped") {
		t.Fatalf("argv = %q, want a resume of A with the message to continue", command)
	}
	backupDir := world.tr.Accounts[0].Dir()
	if win.Env[account.ConfigDirEnv] != backupDir || win.Env[account.Env] != "backup" || win.Env[account.NoAccountDialogEnv] != "1" {
		t.Fatalf("window env = %v, want the folder %s, the account name, and Claude Code's account dialog off", win.Env, backupDir)
	}
	if win.Session != "work" || !win.Detached {
		t.Fatalf("window = %+v, want detached in tmux session work", win)
	}
	if s := world.session(t); s.Pane != "%9" || s.Status != store.StatusWorking {
		t.Fatalf("session = %+v, want pane %%9 and working", s)
	}
}

func TestNewAndReopenedSessionsUseTheFirstAccountNotAtItsLimit(t *testing.T) {
	world := newAccountWorld(t, "backup")
	tr := world.tr

	if env, err := tr.accountEnv("claude", ""); err != nil || len(env) != 0 {
		t.Fatalf("with no limit: env = %v, err = %v, want nothing added", env, err)
	}

	if err := tr.MarkAccountLimited("claude", account.Default); err != nil {
		t.Fatal(err)
	}
	env, err := tr.accountEnv("claude", "")
	if err != nil || env[account.ConfigDirEnv] != tr.Accounts[0].Dir() || env[account.Env] != "backup" {
		t.Fatalf("default at its limit: env = %v, err = %v, want the backup folder and name", env, err)
	}

	world.w.now += (5*time.Hour + time.Minute).Milliseconds()
	if env, _ := tr.accountEnv("claude", ""); len(env) != 0 {
		t.Fatalf("after the limit ended: env = %v, want nothing added", env)
	}
	if env, _ := tr.accountEnv("codex", ""); len(env) != 0 {
		t.Fatalf("codex env = %v, want nothing added", env)
	}
}

func TestEveryAccountAtItsLimitLeavesTheSessionRunning(t *testing.T) {
	world := newAccountWorld(t, "backup")
	if err := world.tr.MarkAccountLimited("claude", "backup"); err != nil {
		t.Fatal(err)
	}

	_, _, err := world.tr.SwitchLimitedAccount(world.session(t), account.Default)
	if !errors.Is(err, ErrEveryAccountLimited) {
		t.Fatalf("err = %v, want ErrEveryAccountLimited", err)
	}
	if len(world.killed) != 0 || len(world.opened) != 0 {
		t.Fatalf("killed %v, opened %d windows; want nothing touched", world.killed, len(world.opened))
	}
}

func TestBackupAtItsLimitGoesBackToDefaultOnceItsLimitEnded(t *testing.T) {
	world := newAccountWorld(t, "backup")
	tr := world.tr
	if err := tr.MarkAccountLimited("claude", account.Default); err != nil {
		t.Fatal(err)
	}
	world.w.now += (5*time.Hour + time.Minute).Milliseconds()

	next, _, err := tr.SwitchLimitedAccount(world.session(t), "backup")
	if err != nil || next != account.Default {
		t.Fatalf("next = %q, err = %v, want default", next, err)
	}
	env := world.opened[0].Env
	if _, set := env[account.ConfigDirEnv]; set || env[account.NoAccountDialogEnv] != "1" {
		t.Fatalf("window env = %v, want no other folder for the default account, and the account dialog off", env)
	}
}

func TestLimitEndsWhenTheFullWindowResets(t *testing.T) {
	world := newAccountWorld(t, "backup")
	tr := world.tr
	nowSec := world.w.now / 1000
	weeklyReset := nowSec + 3*24*3600
	tr.Store.SetQuota(store.Quota{Tool: "claude", FiveUsed: 40, FiveReset: nowSec + 3600,
		SevenUsed: 100, SevenReset: weeklyReset, At: nowSec})

	if err := tr.MarkAccountLimited("claude", account.Default); err != nil {
		t.Fatal(err)
	}
	limited, err := tr.Store.LimitedAccounts("claude", world.w.now)
	if err != nil || limited[account.Default] != weeklyReset*1000 {
		t.Fatalf("limited = %v, err = %v, want default until the weekly reset %d", limited, err, weeklyReset*1000)
	}
}

func TestSwitchRefusesWhatItCannotReopen(t *testing.T) {
	world := newAccountWorld(t)
	if err := world.tr.CanSwitchAccount(world.session(t)); err == nil || !strings.Contains(err.Error(), "no backup account") {
		t.Fatalf("with no [[account]]: err = %v, want no backup account", err)
	}

	world = newAccountWorld(t, "backup")
	headless := world.session(t)
	headless.Kind = store.KindHeadless
	if err := world.tr.CanSwitchAccount(headless); err == nil || !strings.Contains(err.Error(), "headless") {
		t.Fatalf("headless: err = %v, want a refusal", err)
	}
	outside := world.session(t)
	outside.Pane = ""
	if err := world.tr.CanSwitchAccount(outside); err == nil || !strings.Contains(err.Error(), "outside tmux") {
		t.Fatalf("outside tmux: err = %v, want a refusal", err)
	}
	if _, err := world.tr.SwitchAccount(world.session(t), "nope"); err == nil {
		t.Fatal("unknown account: want an error")
	}
}

func TestLimitedTurnDoesNotDeliverMailIntoThePaneThatCloses(t *testing.T) {
	for _, tc := range []struct {
		name        string
		backups     []string
		wantDeliver bool
	}{
		{"with a backup account", []string{"backup"}, false},
		{"with no backup account", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr, w, _ := newTeamWorld(t)
			tr.Accounts = accountsSetUp(t, w, tc.backups...)
			backendUp(t, tr, w)
			tm := theTeam(t, tr)
			claudeHook(t, tr, w, 100, "A", agent.Busy)
			if _, _, err := tr.Say(tm, "lead", "backend", "check the tests", false); err != nil {
				t.Fatal(err)
			}
			delivered := false
			tr.OnDeliverable = func(store.Session) { delivered = true }
			ingest(t, tr, agent.Event{Tool: "claude", SessionID: "A", Type: agent.Idle, AccountLimited: true})
			if delivered != tc.wantDeliver {
				t.Fatalf("delivered = %v, want %v", delivered, tc.wantDeliver)
			}
		})
	}
}

func TestALimitedHeadlessRunStillMarksItsAccount(t *testing.T) {
	world := newAccountWorld(t, "backup")
	headless := world.session(t)
	headless.Kind = store.KindHeadless

	if _, _, err := world.tr.SwitchLimitedAccount(headless, account.Default); err == nil {
		t.Fatal("want a refusal for a headless run")
	}
	if active, err := world.tr.ActiveAccount("claude"); err != nil || active != "backup" {
		t.Fatalf("active = %q, err = %v, want backup for the next session", active, err)
	}
	if len(world.killed) != 0 {
		t.Fatalf("killed = %v, want the headless run left alone", world.killed)
	}
}

func TestAnAccountThatIsNotSetUpLeavesTheSessionRunning(t *testing.T) {
	world := newAccountWorld(t)
	world.tr.Accounts = []account.Account{{Tool: "claude", Name: "backup", ConfigDir: filepath.Join(t.TempDir(), "never-set-up")}}

	_, _, err := world.tr.SwitchLimitedAccount(world.session(t), account.Default)
	if err == nil || !strings.Contains(err.Error(), "hive account setup backup") {
		t.Fatalf("err = %v, want an error that names the setup command", err)
	}
	if len(world.killed) != 0 || len(world.opened) != 0 {
		t.Fatalf("killed %v, opened %d windows; want the session left running", world.killed, len(world.opened))
	}
}
