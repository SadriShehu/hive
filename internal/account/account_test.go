package account

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func noEnv(string) string { return "" }

func TestValidate(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(ConfigDirEnv, "")
	good := []Account{
		{Tool: "claude", Name: "backup", ConfigDir: "~/.claude-backup"},
		{Tool: "claude", Name: "team-2", ConfigDir: "~/.claude-team-2"},
	}
	if err := Validate(good); err != nil {
		t.Fatalf("valid accounts: %v", err)
	}
	for name, bad := range map[string][]Account{
		"another tool":       {{Tool: "codex", Name: "backup", ConfigDir: "~/x"}},
		"bad name":           {{Tool: "claude", Name: "Back Up", ConfigDir: "~/x"}},
		"the default name":   {{Tool: "claude", Name: Default, ConfigDir: "~/x"}},
		"defined twice":      {{Tool: "claude", Name: "b", ConfigDir: "~/x"}, {Tool: "claude", Name: "b", ConfigDir: "~/y"}},
		"no folder":          {{Tool: "claude", Name: "b"}},
		"the default folder": {{Tool: "claude", Name: "b", ConfigDir: "~/.claude"}},
		"one folder twice":   {{Tool: "claude", Name: "b", ConfigDir: "~/x"}, {Tool: "claude", Name: "c", ConfigDir: "~/x/"}},
	} {
		if err := Validate(bad); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestSetupSharesSessionsAndSettingsAndKeepsTheLoginApart(t *testing.T) {
	defaultDir, backupDir := filepath.Join(t.TempDir(), "claude"), filepath.Join(t.TempDir(), "backup")
	os.MkdirAll(filepath.Join(defaultDir, "projects", "-work"), 0o755)
	os.WriteFile(filepath.Join(defaultDir, "projects", "-work", "S.jsonl"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(defaultDir, "settings.json"), []byte(`{"hooks":{}}`), 0o644)
	os.WriteFile(filepath.Join(defaultDir, ".claude.json"), []byte(`{"oauthAccount":{}}`), 0o600)
	backup := Account{Tool: "claude", Name: "backup", ConfigDir: backupDir}

	if err := backup.CheckReady(defaultDir); err == nil || !strings.Contains(err.Error(), "hive account setup backup") {
		t.Fatalf("before setup: err = %v, want it to name the setup command", err)
	}
	result, err := backup.Setup(defaultDir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(result.Linked, []string{"projects", "settings.json"}) {
		t.Fatalf("linked = %v, want projects and settings.json", result.Linked)
	}
	if _, err := os.Stat(filepath.Join(backupDir, "projects", "-work", "S.jsonl")); err != nil {
		t.Fatalf("the session is not visible in the backup folder: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(backupDir, ".claude.json")); err == nil {
		t.Fatal("the login file of the default account must not be shared")
	}
	if err := backup.CheckReady(defaultDir); err != nil {
		t.Fatalf("after setup: %v", err)
	}

	again, err := backup.Setup(defaultDir)
	if err != nil || len(again.Linked) != 0 || len(again.KeptOwn) != 0 {
		t.Fatalf("second setup: %+v, err = %v, want nothing to do", again, err)
	}
}

func TestSetupLeavesWhatTheFolderHasOfItsOwnAndRefusesOwnSessions(t *testing.T) {
	defaultDir, backupDir := filepath.Join(t.TempDir(), "claude"), filepath.Join(t.TempDir(), "backup")
	os.MkdirAll(filepath.Join(defaultDir, "projects"), 0o755)
	os.WriteFile(filepath.Join(defaultDir, "settings.json"), []byte(`{}`), 0o644)
	os.MkdirAll(backupDir, 0o755)
	os.WriteFile(filepath.Join(backupDir, "settings.json"), []byte(`{"own":true}`), 0o644)
	backup := Account{Tool: "claude", Name: "backup", ConfigDir: backupDir}

	result, err := backup.Setup(defaultDir)
	if err != nil || !slices.Equal(result.KeptOwn, []string{"settings.json"}) {
		t.Fatalf("result = %+v, err = %v, want its own settings.json kept", result, err)
	}
	if own, _ := os.ReadFile(filepath.Join(backupDir, "settings.json")); string(own) != `{"own":true}` {
		t.Fatalf("settings.json = %s, want it untouched", own)
	}

	withOwnSessions := Account{Tool: "claude", Name: "other", ConfigDir: filepath.Join(t.TempDir(), "other")}
	os.MkdirAll(filepath.Join(withOwnSessions.Dir(), "projects"), 0o755)
	if _, err := withOwnSessions.Setup(defaultDir); err == nil {
		t.Fatal("a folder with sessions of its own: want an error")
	}
	if err := withOwnSessions.CheckReady(defaultDir); err == nil {
		t.Fatal("a folder with sessions of its own is not ready")
	}
}

func TestDefaultConfigDirIgnoresTheFolderOfABackupSession(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	inBackupSession := func(key string) string {
		return map[string]string{ConfigDirEnv: "/home/me/.claude-backup", Env: "backup"}[key]
	}
	ownChoice := func(key string) string { return map[string]string{ConfigDirEnv: "/elsewhere"}[key] }
	for name, tc := range map[string]struct {
		getenv func(string) string
		want   string
	}{
		"nothing set":             {noEnv, "/home/me/.claude"},
		"inside a backup session": {inBackupSession, "/home/me/.claude"},
		"the user's own folder":   {ownChoice, "/elsewhere"},
	} {
		if got := DefaultConfigDir(tc.getenv); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

func TestNamesInOrderStartWithTheDefaultLogin(t *testing.T) {
	accounts := []Account{{Tool: "claude", Name: "b1"}, {Tool: "claude", Name: "b2"}}
	if got := NamesInOrder(accounts, "claude"); !slices.Equal(got, []string{Default, "b1", "b2"}) {
		t.Fatalf("names = %v", got)
	}
	if got := NamesInOrder(accounts, "codex"); !slices.Equal(got, []string{Default}) {
		t.Fatalf("codex names = %v, want only the default", got)
	}
}
