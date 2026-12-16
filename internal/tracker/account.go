package tracker

import (
	"errors"
	"fmt"
	"time"

	"github.com/sadrishehu/hive/internal/account"
	"github.com/sadrishehu/hive/internal/store"
	"github.com/sadrishehu/hive/internal/tmux"
)

const (
	limitWithoutKnownReset = 5 * time.Hour
	quotaSaysLimited       = 99.0
	waitForStop            = 15 * time.Second
	waitForStopStep        = 250 * time.Millisecond

	continueAfterSwitch = "Continue from where you stopped. The last turn ended at the usage limit of the account; hive reopened this session with another account."
)

var ErrEveryAccountLimited = errors.New("every account is at its usage limit")

type AccountState struct {
	Name         string
	LimitedUntil int64
	Active       bool
}

func (t *Tracker) hasBackupAccount(tool string) bool {
	return len(account.NamesInOrder(t.Accounts, tool)) > 1
}

func (t *Tracker) AccountStates(tool string) ([]AccountState, error) {
	limited, err := t.Store.LimitedAccounts(tool, t.World.Now())
	if err != nil {
		return nil, err
	}
	var states []AccountState
	activeFound := false
	for _, name := range account.NamesInOrder(t.Accounts, tool) {
		state := AccountState{Name: name, LimitedUntil: limited[name]}
		if state.LimitedUntil == 0 && !activeFound {
			state.Active, activeFound = true, true
		}
		states = append(states, state)
	}
	return states, nil
}

func (t *Tracker) ActiveAccount(tool string) (string, error) {
	states, err := t.AccountStates(tool)
	if err != nil {
		return "", err
	}
	for _, state := range states {
		if state.Active {
			return state.Name, nil
		}
	}
	return "", ErrEveryAccountLimited
}

func (t *Tracker) accountToStartWith(tool string) string {
	name, err := t.ActiveAccount(tool)
	if err != nil {
		return account.Default
	}
	return name
}

func (t *Tracker) accountEnv(tool, name string) (map[string]string, error) {
	if !t.hasBackupAccount(tool) {
		return nil, nil
	}
	if name == "" {
		name = t.accountToStartWith(tool)
	}
	if name == account.Default {
		return nil, nil
	}
	configured, ok := account.Find(t.Accounts, tool, name)
	if !ok {
		return nil, fmt.Errorf("no account %q for %s in config.toml", name, tool)
	}
	if err := configured.CheckReady(account.DefaultConfigDir(t.World.Getenv)); err != nil {
		return nil, err
	}
	return configured.Environ(), nil
}

func (t *Tracker) resumeEnv(s store.Session, accountName string) (map[string]string, error) {
	env := map[string]string{}
	for k, v := range t.memberEnv(s.ID) {
		env[k] = v
	}
	if !t.hasBackupAccount(s.Tool) {
		return env, nil
	}
	env[account.NoAccountDialogEnv] = "1"
	ofAccount, err := t.accountEnv(s.Tool, accountName)
	for k, v := range ofAccount {
		env[k] = v
	}
	return env, err
}

func (t *Tracker) MarkAccountLimited(tool, name string) error {
	now := t.World.Now()
	return t.Store.LimitAccount(tool, name, t.limitEnd(tool, name, now), now)
}

func (t *Tracker) limitEnd(tool, name string, nowMs int64) int64 {
	fallback := nowMs + limitWithoutKnownReset.Milliseconds()
	quota, ok, err := t.Store.Quota(store.QuotaKey(tool, name))
	if err != nil || !ok || nowMs/1000-quota.At > int64(limitWithoutKnownReset/time.Second) {
		return fallback
	}
	var latestReset int64
	for _, window := range []struct {
		used  float64
		reset int64
	}{{quota.FiveUsed, quota.FiveReset}, {quota.SevenUsed, quota.SevenReset}} {
		if window.used >= quotaSaysLimited && window.reset*1000 > nowMs {
			latestReset = max(latestReset, window.reset*1000)
		}
	}
	if latestReset == 0 {
		return fallback
	}
	return latestReset
}

func (t *Tracker) CanSwitchAccount(s store.Session) error {
	switch {
	case !account.Supports(s.Tool):
		return fmt.Errorf("hive switches accounts only for claude, not for %s", s.Tool)
	case !t.hasBackupAccount(s.Tool):
		return fmt.Errorf("no backup account for %s; add an [[account]] table to config.toml", s.Tool)
	case s.Synthetic():
		return errors.New("hive doesn't know which session this process runs yet")
	case s.Kind == store.KindInternal:
		return errors.New("a subagent runs with the account of its parent; switch the parent")
	case s.Live() && s.Kind == store.KindHeadless:
		return fmt.Errorf("it's a headless run (pid %d); hive can't reopen it with another account", s.PID)
	case s.Live() && (s.Pane == "" || !t.paneExists(s.Pane)):
		return fmt.Errorf("it runs outside tmux (pid %d), where hive can't reopen it", s.PID)
	}
	return nil
}

func (t *Tracker) SwitchAccount(s store.Session, to string) (Launched, error) {
	if err := t.CanSwitchAccount(s); err != nil {
		return Launched{}, err
	}
	if err := t.checkAccountUsable(s.Tool, to); err != nil {
		return Launched{}, err
	}
	tmuxSession := t.tmuxSessionOf(s.Pane)
	stopped, err := t.stopAndWait(s)
	if err != nil {
		return Launched{}, err
	}
	launched, err := t.Resume(stopped, continueAfterSwitch, LaunchOptions{Session: tmuxSession, Detached: true, Account: to})
	if err != nil {
		return Launched{}, err
	}
	t.teamNote(s.ID, "switched to account "+to)
	return launched, nil
}

func (t *Tracker) checkAccountUsable(tool, name string) error {
	_, err := t.accountEnv(tool, name)
	return err
}

func (t *Tracker) SwitchLimitedAccount(s store.Session, limited string) (string, Launched, error) {
	if !t.hasBackupAccount(s.Tool) {
		return "", Launched{}, t.CanSwitchAccount(s)
	}
	if err := t.MarkAccountLimited(s.Tool, limited); err != nil {
		return "", Launched{}, err
	}
	if err := t.CanSwitchAccount(s); err != nil {
		return "", Launched{}, err
	}
	next, err := t.ActiveAccount(s.Tool)
	if err != nil {
		t.teamNote(s.ID, "is at the usage limit of every account")
		return "", Launched{}, err
	}
	launched, err := t.SwitchAccount(s, next)
	return next, launched, err
}

func (t *Tracker) tmuxSessionOf(pane string) string {
	for _, p := range t.World.Panes() {
		if p.ID == pane {
			return p.Session
		}
	}
	return ""
}

func (t *Tracker) stopAndWait(s store.Session) (store.Session, error) {
	if !s.Live() {
		return s, nil
	}
	if err := t.Stop(s); err != nil {
		return s, err
	}
	for waited := time.Duration(0); waited < waitForStop; waited += waitForStopStep {
		t.pause(waitForStopStep)
		t.World.Forget()
		if _, err := t.Refresh(); err != nil {
			return s, err
		}
		current, ok, err := t.Store.Get(s.ID)
		if err != nil {
			return s, err
		}
		if ok && !current.Live() {
			return current, nil
		}
	}
	return s, fmt.Errorf("%s did not stop in %s", s.ID, waitForStop)
}

func (t *Tracker) killPane(pane string) error {
	if t.KillPane != nil {
		return t.KillPane(pane)
	}
	_, err := tmux.Run("kill-pane", "-t", pane)
	return err
}

func (t *Tracker) pause(d time.Duration) {
	if t.Pause != nil {
		t.Pause(d)
		return
	}
	time.Sleep(d)
}
