// Package antigravity connects Google Antigravity (the CLI, the app and the
// IDE) to hive through its lifecycle hooks and conversation transcripts.
package antigravity

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/paths"
	"github.com/sadrishehu/hive/internal/store"
)

const name = "antigravity"

// Adapter is the Antigravity adapter. The zero value uses the user's
// Antigravity files; the fields point it elsewhere.
type Adapter struct {
	ConfigDir string   // global customization root holding hooks.json
	AppDirs   []string // app data folders with brain and conversations
}

// New returns the adapter for the user's Antigravity configuration.
func New() *Adapter { return &Adapter{} }

// Spec describes the Antigravity CLI (agy).
func (a *Adapter) Spec() agent.Spec {
	return agent.Spec{
		Name:    name,
		New:     []string{"agy", "--model", "{model}", "--prompt-interactive", "{prompt}"},
		Resume:  []string{"agy", "--conversation", "{id}", "--prompt-interactive", "{prompt}"},
		Process: []string{"agy"},
		HelperSubcommands: []string{
			"acp", "agent", "agents", "changelog", "conversations", "help", "install",
			"login", "logout", "mcp", "mic-serve", "models", "plugin", "plugins",
			"remote-control", "update", "usage",
		},
		Headless:  []string{"-p", "--print", "--prompt"},
		ParentEnv: "ANTIGRAVITY_CONVERSATION_ID",

		SessionFlags: []string{"--conversation", "-r"},

		// What `agy models` lists today; the live list comes from `agy models`.
		Models: []string{
			"gemini-4-neon-xhigh", "gemini-4-neon-high", "gemini-4-neon-medium", "gemini-4-neon-low",
			"gemini-4-carbon-high", "gemini-4-carbon-medium", "gemini-4-carbon-low",
			"gemini-helium-xhigh", "gemini-helium-high", "gemini-helium-medium", "gemini-helium-low",
			"gemini-4-hydrogen-xhigh", "gemini-4-hydrogen-high", "gemini-4-hydrogen-medium", "gemini-4-hydrogen-low",
			"gemini-pro-orchestrator-neon", "gemini-pro-orchestrator",
			"gemini-4-argon-high", "gemini-4-argon-medium",
			"gemini-3.8-flash-high", "gemini-3.8-flash-medium",
			"gemini-3.7-flash-high", "gemini-3.7-flash-medium",
			"gemini-3.6-flash-high", "gemini-3.6-flash-medium",
			"gemini-3.1-pro-high",
		},
	}
}

// geminiDir is the user's ~/.gemini folder.
func geminiDir() string {
	if d := os.Getenv("ANTIGRAVITY_GEMINI_DIR"); d != "" {
		return d
	}
	return filepath.Join(paths.Home(), ".gemini")
}

// configDir is the global customization root that holds hooks.json.
func (a *Adapter) configDir() string {
	if a.ConfigDir != "" {
		return a.ConfigDir
	}
	return filepath.Join(geminiDir(), "config")
}

func (a *Adapter) hooksPath() string {
	return filepath.Join(a.configDir(), "hooks.json")
}

// appDirs lists the app data folders of the CLI, the app and the IDE.
func (a *Adapter) appDirs() []string {
	if len(a.AppDirs) > 0 {
		return slices.Clone(a.AppDirs)
	}
	if d := os.Getenv("ANTIGRAVITY_APP_DATA_DIR"); d != "" {
		return []string{d}
	}
	base := geminiDir()
	return []string{
		filepath.Join(base, "antigravity-cli"),
		filepath.Join(base, "antigravity"),
		filepath.Join(base, "antigravity-ide"),
	}
}

// Present reports whether any Antigravity surface is installed here: the agy
// CLI on PATH, or the app, CLI or IDE app data folder.
func (a *Adapter) Present() bool {
	if _, err := exec.LookPath("agy"); err == nil {
		return true
	}
	for _, dir := range a.appDirs() {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}

// hookInput is the JSON Antigravity pipes to every hook command.
type hookInput struct {
	ConversationID       string   `json:"conversationId"`
	RootConversationID   string   `json:"rootConversationId"`
	ParentConversationID string   `json:"parentConversationId"`
	AgentName            string   `json:"agentName"`
	WorkspacePaths       []string `json:"workspacePaths"`
	TranscriptPath       string   `json:"transcriptPath"`
	ModelName            string   `json:"modelName"`
	LastUserInput        string   `json:"lastUserInput"`
	HookEventName        string   `json:"hookEventName"`
	Cwd                  string   `json:"cwd"`
	InvocationNum        int      `json:"invocationNum"`
	StepIdx              int      `json:"stepIdx"`
	ToolCall             struct {
		Name string `json:"name"`
	} `json:"toolCall"`
	Error string `json:"error"`
}

// ParseHook reads one Antigravity hook invocation. The event comes from the
// payload's hookEventName or from the event argument install passes.
func (a *Adapter) ParseHook(stdin []byte, args []string, _ func(string) string) ([]agent.Event, error) {
	var in hookInput
	if err := json.Unmarshal(stdin, &in); err != nil {
		return nil, errors.New("antigravity hook payload: " + err.Error())
	}
	if in.ConversationID == "" {
		var generic struct {
			Event     string `json:"event"`
			SessionID string `json:"session_id"`
		}
		if json.Unmarshal(stdin, &generic) == nil && (generic.Event != "" || generic.SessionID != "") {
			return agent.ParseJSON(name, stdin)
		}
		return nil, errors.New("antigravity hook payload has no conversationId")
	}
	event := in.HookEventName
	if event == "" && len(args) > 0 {
		event = args[0]
	}
	ev := agent.Event{
		Tool:       name,
		SessionID:  in.ConversationID,
		Transcript: in.TranscriptPath,
		Cwd:        firstNonEmpty(in.Cwd, firstOf(in.WorkspacePaths)),
		Title:      in.AgentName,
	}
	if parent := parentConversation(in); parent != "" {
		ev.ParentID = store.ID(name, parent)
		ev.Internal = true
	}
	switch strings.ToLower(event) {
	case "sessionstart":
		ev.Type = agent.Start
		ev.Prompt = strings.TrimSpace(in.LastUserInput)
	case "preinvocation":
		if in.InvocationNum == 0 && strings.TrimSpace(in.LastUserInput) != "" {
			ev.Type, ev.Prompt = agent.Prompt, strings.TrimSpace(in.LastUserInput)
		} else {
			ev.Type = agent.Busy
		}
	case "pretooluse":
		switch strings.ToLower(in.ToolCall.Name) {
		case "ask_question", "ask_permission":
			ev.Type = agent.Attention
		default:
			ev.Type = agent.Busy
		}
	case "posttooluse", "postinvocation":
		ev.Type = agent.Busy
	case "stop":
		ev.Type = agent.Idle
	case "sessionend", "end":
		ev.Type = agent.End
	default:
		ev.Type = agent.Update
	}
	return []agent.Event{ev}, nil
}

// parentConversation names the conversation a subagent belongs to, or "" for
// a top-level conversation.
func parentConversation(in hookInput) string {
	for _, parent := range []string{in.ParentConversationID, in.RootConversationID} {
		if parent != "" && parent != in.ConversationID {
			return parent
		}
	}
	return ""
}

func firstOf(values []string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
