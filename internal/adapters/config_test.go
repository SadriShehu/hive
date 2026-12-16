package adapters

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/fusion"
)

func writeConfig(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func find(t *testing.T, all []agent.Adapter, name string) agent.Adapter {
	t.Helper()
	for _, a := range all {
		if a.Spec().Name == name {
			return a
		}
	}
	t.Fatalf("no %s adapter", name)
	return nil
}

func TestLoadWithoutConfig(t *testing.T) {
	all, err := Load(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil || len(all) != len(Builtin()) {
		t.Fatalf("Load(missing) = %d adapters, %v", len(all), err)
	}
}

func TestLoadAddsAndOverrides(t *testing.T) {
	all, err := Load(writeConfig(t, `
[[agent]]
name     = "aider"
new      = ["aider", "--message", "{prompt}"]
resume   = ["aider", "--restore-chat-history"]
headless = ["--message"]

[[agent]]
name = "opencode"
new  = ["opencode", "-m", "deepseek/deepseek-v4-pro", "--prompt", "{prompt}"]
`))
	if err != nil {
		t.Fatal(err)
	}

	aider := find(t, all, "aider")
	if spec := aider.Spec(); !slices.Equal(spec.Process, []string{"aider"}) || spec.New[0] != "aider" {
		t.Errorf("aider spec = %+v", spec)
	}
	if !aider.Installed() {
		t.Error("a config-only tool has nothing to install, so it counts as installed")
	}
	evs, err := aider.ParseHook([]byte(`{"event":"start","session_id":"a1","cwd":"/src"}`), nil, os.Getenv)
	if err != nil || len(evs) != 1 || evs[0].Tool != "aider" || evs[0].SessionID != "a1" || evs[0].Type != agent.Start {
		t.Errorf("aider ParseHook = %+v, %v", evs, err)
	}

	opencode := find(t, all, "opencode")
	spec := opencode.Spec()
	if spec.New[2] != "deepseek/deepseek-v4-pro" || len(spec.Resume) == 0 || len(spec.Process) == 0 {
		t.Errorf("opencode override lost built-in fields: %+v", spec)
	}
	// The built-in's optional abilities survive the override.
	if _, ok := opencode.(agent.Importer); !ok {
		t.Error("overridden opencode is no longer an Importer")
	}
	if _, ok := opencode.(agent.Tailer); !ok {
		t.Error("overridden opencode is no longer a Tailer")
	}
	if _, ok := opencode.(agent.UsageReader); !ok {
		t.Error("overridden opencode is no longer a UsageReader")
	}
}

func TestLoadConfigModels(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, `
[[model]]
name           = "gpt-6-luna"
input          = 1.25
output         = 10
cache_read     = 0.125
cache_write    = 1.5
context_window = 258400

[[model]]
name           = "claude-fable-5-1"
context_window = 1000000
`))
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := cfg.Models.Lookup("gpt-6-luna"); !ok || m.Output != 10 || m.ContextWindow != 258400 {
		t.Errorf("gpt-6-luna = %+v, %v", m, ok)
	}
	if m, ok := cfg.Models.Lookup("claude-fable-5-1"); !ok || m.Priced() {
		t.Errorf("a config entry without prices should replace the built-in row: %+v, %v", m, ok)
	}
	if m, ok := cfg.Models.Lookup("claude-opus-5-5"); !ok || !m.Priced() {
		t.Error("built-in rows are gone")
	}
}

func TestLoadRejectsModelMistakes(t *testing.T) {
	for name, text := range map[string]string{
		"unknown key": "[[model]]\nname = \"x\"\ncache_reed = 1\n",
		"no name":     "[[model]]\ninput = 1\n",
		"duplicate":   "[[model]]\nname = \"x\"\n[[model]]\nname = \"x\"\n",
		"negative":    "[[model]]\nname = \"x\"\noutput = -1\n",
	} {
		cfg, err := LoadConfig(writeConfig(t, text))
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		if _, ok := cfg.Models.Lookup("claude-opus-5-5"); !ok {
			t.Errorf("%s: a bad config dropped the built-in prices", name)
		}
	}
}

func TestLoadRejectsMistakes(t *testing.T) {
	for name, text := range map[string]string{
		"syntax":    `[[agent]` + "\n",
		"unknown":   "[[agent]]\nname = \"x\"\nnwe = [\"x\"]\n",
		"bad name":  "[[agent]]\nname = \"My Tool\"\n",
		"no name":   "[[agent]]\nnew = [\"x\"]\n",
		"duplicate": "[[agent]]\nname = \"x\"\n[[agent]]\nname = \"x\"\n",
	} {
		all, err := Load(writeConfig(t, text))
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		if len(all) != len(Builtin()) {
			t.Errorf("%s: a bad config changed the adapters", name)
		}
	}
}

func TestAlerts(t *testing.T) {
	alerts := func(path string) (Alerts, error) {
		cfg, err := LoadConfig(path)
		return cfg.Alerts, err
	}
	same := func(a, b Alerts) bool {
		return a.Tmux == b.Tmux && a.Desktop == b.Desktop && slices.Equal(a.Command, b.Command)
	}
	got, err := alerts(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil || !same(got, Alerts{Tmux: true}) {
		t.Fatalf("without config: %+v, %v; want the tmux message only", got, err)
	}
	got, err = alerts(writeConfig(t, "[alerts]\ndesktop = true\n"))
	if err != nil || !same(got, Alerts{Tmux: true, Desktop: true}) {
		t.Fatalf("desktop on: %+v, %v", got, err)
	}
	got, err = alerts(writeConfig(t, "[alerts]\ntmux = false\n"))
	if err != nil || !same(got, Alerts{}) {
		t.Fatalf("tmux off: %+v, %v", got, err)
	}
	got, err = alerts(writeConfig(t, "[[agent]]\nname = \"aider\"\nnew = [\"aider\"]\n"))
	if err != nil || !same(got, Alerts{Tmux: true}) {
		t.Fatalf("a config without [alerts]: %+v, %v; want the defaults", got, err)
	}
	got, err = alerts(writeConfig(t, "[alerts]\ncommand = [\"ntfy\", \"pub\", \"my-topic\", \"{text}\"]\n"))
	want := Alerts{Tmux: true, Command: []string{"ntfy", "pub", "my-topic", "{text}"}}
	if err != nil || !same(got, want) {
		t.Fatalf("command: %+v, %v; want %+v", got, err, want)
	}

	// A mistake anywhere leaves the defaults, and says what it is.
	for name, text := range map[string]string{
		"unknown setting": "[alerts]\nsound = true\n",
		"empty command":   "[alerts]\ncommand = [\"\"]\n",
	} {
		got, err = alerts(writeConfig(t, text))
		if err == nil || !same(got, Alerts{Tmux: true}) {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
	}
	if _, err := Load(writeConfig(t, "[alerts]\ndesktop = true\n\n[[agent]]\nname = \"aider\"\nnew = [\"aider\"]\n")); err != nil {
		t.Fatalf("alerts next to agents: %v", err)
	}
}

func TestLoadConfigFusion(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, `
[fusion]
mode = "model"
tool = "claude"

[[agent]]
name   = "codex"
models = ["gpt-6-pro"]

[[model]]
name = "gpt-6-pro"
tier = "frontier"
coding = 9
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Fusion != (fusion.Settings{Mode: fusion.ModeModel, Tool: "claude"}) {
		t.Errorf("fusion = %+v", cfg.Fusion)
	}
	if spec := find(t, cfg.Adapters, "codex").Spec(); !slices.Equal(spec.Models, []string{"gpt-6-pro"}) || !spec.TakesModel() {
		t.Errorf("codex spec = %+v", spec)
	}
	if m, ok := cfg.Models.Match("gpt-6-pro"); !ok || m.Rating("coding") != 9 || m.Rating("reasoning") != 10 {
		t.Errorf("gpt-6-pro = %+v, %v", m, ok)
	}
	if _, ok := find(t, cfg.Adapters, "opencode").(agent.ModelLister); !ok {
		t.Error("opencode is no longer a ModelLister")
	}
}

func TestLoadConfigFusionDefaultsToProviderMode(t *testing.T) {
	cfg, err := LoadConfig(filepath.Join(t.TempDir(), "missing.toml"))
	if err != nil || cfg.Fusion.Mode != fusion.ModeProvider || cfg.Fusion.Tool != "" {
		t.Errorf("fusion = %+v, %v", cfg.Fusion, err)
	}
}

func TestLoadRejectsFusionMistakes(t *testing.T) {
	for name, text := range map[string]string{
		"mode":  "[fusion]\nmode = \"both\"\n",
		"tool":  "[fusion]\ntool = \"My Tool\"\n",
		"tier":  "[[model]]\nname = \"x\"\ntier = \"huge\"\n",
		"scale": "[[model]]\nname = \"x\"\nspeed = 12\n",
	} {
		cfg, err := LoadConfig(writeConfig(t, text))
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		if cfg.Fusion.Mode != fusion.ModeProvider {
			t.Errorf("%s: a bad config changed the fusion mode", name)
		}
	}
}

func TestLoadConfigTeams(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, `
[[team]]
name      = "api"
goal      = "add the admin API"
lead      = "claude:auto"
cwd       = "~/src/app"
worktrees = true

[[team.member]]
role   = "backend"
tool   = "claude"
model  = "auto"
prompt = "handlers"

[[team.member]]
role = "frontend"
tool = "codex"
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Teams) != 1 {
		t.Fatalf("Teams = %+v", cfg.Teams)
	}
	tm := cfg.Teams[0]
	if tm.Name != "api" || tm.Goal != "add the admin API" || tm.Lead != "claude:auto" ||
		tm.Cwd != "~/src/app" || !tm.Worktrees {
		t.Errorf("template = %+v", tm)
	}
	if len(tm.Members) != 2 {
		t.Fatalf("members = %+v", tm.Members)
	}
	if m := tm.Members[0]; m.Role != "backend" || m.Tool != "claude" || m.Model != "auto" || m.Prompt != "handlers" {
		t.Errorf("backend = %+v", m)
	}
	if m := tm.Members[1]; m.Role != "frontend" || m.Tool != "codex" {
		t.Errorf("frontend = %+v", m)
	}
}

func TestLoadRejectsTeamMistakes(t *testing.T) {
	for name, text := range map[string]string{
		"unknown key": "[[team]]\nname = \"api\"\n[[team.member]]\nrole = \"backend\"\ntool = \"claude\"\nnope = 1\n",
		"bad name":    "[[team]]\nname = \"api v2\"\n",
		"duplicate":   "[[team]]\nname = \"api\"\n[[team]]\nname = \"api\"\n",
		"bad role":    "[[team]]\nname = \"api\"\n[[team.member]]\nrole = \"Backend\"\ntool = \"claude\"\n",
		"roles twice": "[[team]]\nname = \"api\"\n[[team.member]]\nrole = \"backend\"\ntool = \"claude\"\n[[team.member]]\nrole = \"backend\"\ntool = \"codex\"\n",
		"lead twice":  "[[team]]\nname = \"api\"\nlead = \"claude\"\n[[team.member]]\nrole = \"lead\"\ntool = \"codex\"\n",
		"no tool":     "[[team]]\nname = \"api\"\n[[team.member]]\nrole = \"backend\"\n",
		"lead self":   "[[team]]\nname = \"api\"\nlead = \"self\"\n",
		"bad lead":    "[[team]]\nname = \"api\"\nlead = \"My Tool\"\n",
	} {
		cfg, err := LoadConfig(writeConfig(t, text))
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		if len(cfg.Teams) != 0 {
			t.Errorf("%s: a bad config kept the templates: %+v", name, cfg.Teams)
		}
		if _, ok := cfg.Models.Lookup("claude-opus-5-5"); !ok || len(cfg.Adapters) != len(Builtin()) {
			t.Errorf("%s: a bad config changed the defaults", name)
		}
	}
}

func TestLoadConfigAccounts(t *testing.T) {
	cfg, err := LoadConfig(writeConfig(t, `
[[account]]
tool       = "claude"
name       = "backup"
config_dir = "~/.claude-backup"

[[account]]
tool       = "claude"
name       = "second"
config_dir = "~/.claude-second"
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Accounts) != 2 || cfg.Accounts[0].Name != "backup" || cfg.Accounts[0].ConfigDir != "~/.claude-backup" ||
		cfg.Accounts[1].Name != "second" {
		t.Fatalf("accounts = %+v", cfg.Accounts)
	}
}

func TestLoadRejectsAccountMistakes(t *testing.T) {
	for name, text := range map[string]string{
		"unknown key":  "[[account]]\ntool = \"claude\"\nname = \"backup\"\nconfig_dir = \"~/b\"\ntoken = \"secret\"\n",
		"another tool": "[[account]]\ntool = \"codex\"\nname = \"backup\"\nconfig_dir = \"~/b\"\n",
		"no folder":    "[[account]]\ntool = \"claude\"\nname = \"backup\"\n",
		"default name": "[[account]]\ntool = \"claude\"\nname = \"default\"\nconfig_dir = \"~/b\"\n",
	} {
		cfg, err := LoadConfig(writeConfig(t, text))
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		if len(cfg.Accounts) != 0 {
			t.Errorf("%s: a bad config kept the accounts: %+v", name, cfg.Accounts)
		}
	}
}
