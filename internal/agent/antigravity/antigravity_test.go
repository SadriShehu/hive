package antigravity

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/agent/agenttest"
	"github.com/sadrishehu/hive/internal/proc"
)

func TestSpec(t *testing.T) {
	spec := New().Spec()
	if spec.Name != "antigravity" || spec.ParentEnv != "ANTIGRAVITY_CONVERSATION_ID" ||
		strings.Join(spec.Headless, ",") != "-p,--print,--prompt" ||
		strings.Join(spec.SessionFlags, ",") != "--conversation,-r" {
		t.Fatalf("Spec = %+v", spec)
	}
	if got := agent.Expand(spec.New, map[string]string{"prompt": "hello"}); strings.Join(got, " ") != "agy --prompt-interactive hello" {
		t.Errorf("new command = %q", got)
	}
	if got := agent.Expand(spec.New, map[string]string{"model": "gemini-4-neon-high", "prompt": "hello"}); strings.Join(got, " ") !=
		"agy --model gemini-4-neon-high --prompt-interactive hello" {
		t.Errorf("new command with model = %q", got)
	}
	if got := agent.Expand(spec.New, nil); strings.Join(got, " ") != "agy" {
		t.Errorf("new command without a prompt = %q", got)
	}
	if got := agent.Expand(spec.Resume, map[string]string{"id": "old-id", "prompt": "go on"}); strings.Join(got, " ") !=
		"agy --conversation old-id --prompt-interactive go on" {
		t.Errorf("resume command = %q", got)
	}
	if got := agent.Expand(spec.Resume, map[string]string{"id": "old-id"}); strings.Join(got, " ") != "agy --conversation old-id" {
		t.Errorf("resume command without a prompt = %q", got)
	}
	if !spec.IsHeadless([]string{"agy", "-p", "hi"}) || !spec.IsHeadless([]string{"agy", "--prompt", "hi"}) ||
		spec.IsHeadless([]string{"agy", "--prompt-interactive", "hi"}) || spec.IsHeadless([]string{"agy"}) {
		t.Fatal("headless flags don't match Antigravity")
	}
	if spec.Matches(proc.Proc{Args: []string{"/usr/local/bin/agy"}}) != true ||
		spec.Matches(proc.Proc{Args: []string{"agy", "models"}}) ||
		spec.Matches(proc.Proc{Args: []string{"agy", "--conversation", "abc"}}) != true {
		t.Fatal("process matching should skip helper subcommands and keep sessions")
	}
}

func TestPresent(t *testing.T) {
	base := t.TempDir()
	t.Setenv("ANTIGRAVITY_GEMINI_DIR", base)
	t.Setenv("ANTIGRAVITY_APP_DATA_DIR", "")
	t.Setenv("PATH", t.TempDir())
	a := New()
	if a.Present() {
		t.Fatal("present with no agy and no app data")
	}
	if err := os.MkdirAll(filepath.Join(base, "antigravity-ide"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !a.Present() {
		t.Fatal("not present with the IDE app data folder")
	}
}

func TestListModels(t *testing.T) {
	agenttest.FakeTool(t, "agy", `printf 'gemini-4-neon-high   Gemini Neon (High)\ngemini-3.8-flash-medium  Gemini 3.8 Flash (Medium)\n'`)
	models, err := New().ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(models, ",") != "gemini-4-neon-high,gemini-3.8-flash-medium" {
		t.Fatalf("models = %v", models)
	}
}

func parse(t *testing.T, payload string, args ...string) []agent.Event {
	t.Helper()
	evs, err := New().ParseHook([]byte(payload), args, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

func TestParseHook(t *testing.T) {
	tests := []struct {
		name    string
		payload string
		args    []string
		want    agent.EventType
		prompt  string
	}{
		{"session start", `{"conversationId":"c1","cwd":"/src","transcriptPath":"/t.jsonl","hookEventName":"SessionStart"}`, nil, agent.Start, ""},
		{"session start prompt", `{"conversationId":"c1","lastUserInput":"start here","hookEventName":"SessionStart"}`, nil, agent.Start, "start here"},
		{"pre invocation first", `{"conversationId":"c1","invocationNum":0,"lastUserInput":"fix it","hookEventName":"PreInvocation"}`, nil, agent.Prompt, "fix it"},
		{"pre invocation later", `{"conversationId":"c1","invocationNum":2,"lastUserInput":"fix it","hookEventName":"PreInvocation"}`, nil, agent.Busy, ""},
		{"pre tool", `{"conversationId":"c1","toolCall":{"name":"run_command"},"hookEventName":"PreToolUse"}`, nil, agent.Busy, ""},
		{"ask question", `{"conversationId":"c1","toolCall":{"name":"ask_question"},"hookEventName":"PreToolUse"}`, nil, agent.Attention, ""},
		{"ask permission", `{"conversationId":"c1","toolCall":{"name":"ask_permission"},"hookEventName":"PreToolUse"}`, nil, agent.Attention, ""},
		{"post tool", `{"conversationId":"c1","hookEventName":"PostToolUse"}`, nil, agent.Busy, ""},
		{"post invocation", `{"conversationId":"c1","hookEventName":"PostInvocation"}`, nil, agent.Busy, ""},
		{"stop", `{"conversationId":"c1","fullyIdle":true,"hookEventName":"Stop"}`, nil, agent.Idle, ""},
		{"session end", `{"conversationId":"c1","hookEventName":"SessionEnd"}`, nil, agent.End, ""},
		{"unknown", `{"conversationId":"c1","hookEventName":"SomethingNew"}`, nil, agent.Update, ""},
		{"event from arg", `{"conversationId":"c1"}`, []string{"Stop"}, agent.Idle, ""},
	}
	for _, tt := range tests {
		evs := parse(t, tt.payload, tt.args...)
		if len(evs) != 1 || evs[0].Type != tt.want || evs[0].Tool != "antigravity" ||
			evs[0].SessionID != "c1" || evs[0].Prompt != tt.prompt {
			t.Errorf("%s: %s → %+v, want %s", tt.name, tt.payload, evs, tt.want)
		}
	}
	start := parse(t, `{"conversationId":"c1","workspacePaths":["/work/a" ,"/work/b"],"transcriptPath":"/t.jsonl","hookEventName":"SessionStart"}`)
	if start[0].Cwd != "/work/a" || start[0].Transcript != "/t.jsonl" {
		t.Errorf("workspace fallback = %+v", start[0])
	}
	sub := parse(t, `{"conversationId":"child","parentConversationId":"parent","agentName":"researcher","cwd":"/src","hookEventName":"PreInvocation","invocationNum":1}`)
	if len(sub) != 1 || !sub[0].Internal || sub[0].ParentID != "antigravity:parent" || sub[0].Title != "researcher" {
		t.Errorf("subagent event = %+v", sub)
	}
	rooted := parse(t, `{"conversationId":"child","rootConversationId":"main","cwd":"/src","hookEventName":"Stop"}`)
	if rooted[0].ParentID != "antigravity:main" || !rooted[0].Internal {
		t.Errorf("root conversation fallback = %+v", rooted[0])
	}
	generic := parse(t, `{"event":"busy","session_id":"s4","at":7}`)
	if len(generic) != 1 || generic[0].Type != agent.Busy || generic[0].At != 7 {
		t.Errorf("generic event = %+v", generic)
	}
	if _, err := New().ParseHook([]byte(`{"hookEventName":"Stop"}`), nil, os.Getenv); err == nil {
		t.Error("payload without conversationId accepted")
	}
}

func TestInstallRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")
	original := `{
  "lint-checker": {
    "PostToolUse": [
      {
        "matcher": "run_command",
        "hooks": [{"type": "command", "command": "./scripts/lint.sh"}]
      }
    ]
  }
}
`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &Adapter{ConfigDir: dir}
	if a.Installed() {
		t.Fatal("installed before install")
	}
	changes, err := a.PlanInstall("/opt/hive")
	if err != nil || len(changes) != 1 {
		t.Fatalf("PlanInstall = %d changes, %v", len(changes), err)
	}
	if data, _ := os.ReadFile(path); string(data) != original {
		t.Fatal("PlanInstall changed the file")
	}
	if _, err := a.Install("/opt/hive"); err != nil {
		t.Fatal(err)
	}
	if !a.Installed() {
		t.Fatal("not installed")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"lint-checker"`) {
		t.Fatalf("unrelated hook changed: %s", data)
	}
	var got struct {
		Hive      hiveHooks `json:"hive"`
		LintCheck struct {
			PostToolUse []hookGroup `json:"PostToolUse"`
		} `json:"lint-checker"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Hive.SessionStart) != 1 || got.Hive.SessionStart[0].Command !=
		"/opt/hive hook antigravity SessionStart && echo {}" {
		t.Errorf("SessionStart hook = %+v", got.Hive.SessionStart)
	}
	if len(got.Hive.PreInvocation) != 1 || len(got.Hive.Stop) != 1 ||
		len(got.Hive.PreToolUse) != 1 || got.Hive.PreToolUse[0].Matcher != askTools ||
		got.Hive.PreToolUse[0].Hooks[0].Command != "/opt/hive hook antigravity PreToolUse && echo {}" ||
		len(got.Hive.PostToolUse) != 1 {
		t.Errorf("hooks = %+v", got.Hive)
	}
	if got.LintCheck.PostToolUse[0].Hooks[0].Command != "./scripts/lint.sh" {
		t.Error("existing hook was changed")
	}
	backup, err := os.ReadFile(path + ".bak-hive")
	if err != nil || string(backup) != original {
		t.Fatalf("backup = %q, %v", backup, err)
	}
	if msg, err := a.Install("/opt/hive"); err != nil || !strings.Contains(msg, "already installed") {
		t.Fatalf("repeat install = %q, %v", msg, err)
	}
	if _, err := a.Install("/new/hive"); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if !strings.Contains(string(data), "/new/hive hook antigravity Stop") || strings.Contains(string(data), "/opt/hive hook") {
		t.Fatalf("moved binary not updated: %s", data)
	}
	if _, err := a.Uninstall(); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !sameJSON(after, []byte(original)) || a.Installed() {
		t.Fatalf("uninstall changed user config: %s", after)
	}
	if msg, _ := a.Uninstall(); !strings.Contains(msg, "not installed") {
		t.Errorf("second uninstall = %q", msg)
	}
}

func TestInstallCreatesAndRemovesHookFile(t *testing.T) {
	a := &Adapter{ConfigDir: t.TempDir()}
	if _, err := a.Install("/bin/hive"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.hooksPath()); !os.IsNotExist(err) {
		t.Fatalf("hook file remains after uninstall: %v", err)
	}
}

func TestInstallLeavesForeignHiveHookAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")
	original := `{"hive":{"PreInvocation":[{"type":"command","command":"echo mine"}]}}`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &Adapter{ConfigDir: dir}
	if _, err := a.Install("/bin/hive"); err == nil {
		t.Error("overwrote a hive hook not written by hive")
	}
	if data, _ := os.ReadFile(path); string(data) != original {
		t.Error("foreign hook file was changed")
	}
	if msg, _ := a.Uninstall(); !strings.Contains(msg, "not installed") {
		t.Errorf("uninstall = %q", msg)
	}
}

func TestInstallRejectsInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Adapter{ConfigDir: dir}).Install("/bin/hive"); err == nil {
		t.Error("invalid hooks.json accepted")
	}
}
