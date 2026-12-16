package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func (h *liveHive) addToConfig(extra string) {
	h.t.Helper()
	for i, kv := range h.env {
		demoConfig, ok := strings.CutPrefix(kv, "HIVE_CONFIG=")
		if !ok {
			continue
		}
		text, err := os.ReadFile(demoConfig)
		if err != nil {
			h.t.Fatal(err)
		}
		config := filepath.Join(h.dir, "config.toml")
		if err := os.WriteFile(config, append(text, []byte("\n"+extra)...), 0o644); err != nil {
			h.t.Fatal(err)
		}
		h.env[i] = "HIVE_CONFIG=" + config
		return
	}
	h.t.Fatal("the live environment has no HIVE_CONFIG")
}

func (h *liveHive) firstNote(event string, match func(note) bool) (note, bool) {
	for _, n := range h.notes() {
		if n.Event == event && match(n) {
			return n, true
		}
	}
	return note{}, false
}

func (h *liveHive) waitNote(what, event string, match func(note) bool) note {
	h.t.Helper()
	var found note
	h.waitFor(what, 30*time.Second, func() bool {
		var ok bool
		found, ok = h.firstNote(event, match)
		return ok
	})
	return found
}

func TestSessionAtTheUsageLimitMovesToTheBackupAccountLive(t *testing.T) {
	h := startLive(t)
	backupDir := filepath.Join(h.dir, "claude-backup")
	h.addToConfig("[[account]]\ntool = \"claude\"\nname = \"backup\"\nconfig_dir = \"" + backupDir + "\"\n")
	if _, err := h.tmux("kill-server"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.tmux("-f", "/dev/null", "new-session", "-d", "-s", "base", "-x", "200", "-y", "50"); err != nil {
		t.Fatal(err)
	}
	if notReady, _ := h.must("account", "ls"); !strings.Contains(notReady, "hive account setup backup") {
		t.Fatalf("hive account ls before the setup:\n%s\nwant it to name the setup command", notReady)
	}
	h.must("account", "setup", "backup")

	h.must("new", "claude", "-p", "first task", "--cwd", h.work)
	first := h.waitNote("the agent to start", "start", func(n note) bool { return n.Tool == "claude" })
	session := first.session()
	h.waitIdle(session, first.At)

	limitPayload, _ := json.Marshal(map[string]string{
		"session_id": first.ID, "hook_event_name": "StopFailure", "error": "rate_limit",
		"last_assistant_message": "You've hit your 5-hour limit · resets 2:20pm",
	})
	payloadFile := filepath.Join(h.dir, "limit.json")
	if err := os.WriteFile(payloadFile, limitPayload, 0o644); err != nil {
		t.Fatal(err)
	}
	h.must("send", session, "$ hive hook claude < "+payloadFile)

	reopened := h.waitNote("the session to start again as another process", "start",
		func(n note) bool { return n.session() == session && n.PID != first.PID })
	h.waitFor("the first process to stop", 10*time.Second, func() bool {
		return syscall.Kill(first.PID, 0) != nil
	})
	h.waitNote("the reopened session to get the message to continue", "got", func(n note) bool {
		return n.PID == reopened.PID && strings.HasPrefix(n.Text, "Continue from where you stopped")
	})
	h.waitIdle(session, reopened.At)

	h.must("send", session, "$ echo account=$HIVE_ACCOUNT folder=$CLAUDE_CONFIG_DIR dialog=$CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG")
	h.waitNote("the reopened session to show the backup account in its environment", "ran", func(n note) bool {
		return n.PID == reopened.PID && n.Text == "account=backup folder="+backupDir+" dialog=1"
	})

	accounts, _ := h.must("account", "ls")
	lines := strings.Split(strings.TrimSpace(accounts), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "at its limit until") || !strings.Contains(lines[1], "in use") {
		t.Fatalf("hive account ls:\n%s\nwant default at its limit and backup in use", accounts)
	}
}
