package antigravity

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"regexp"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	"github.com/sadrishehu/hive/internal/agent"
)

// hookName is the top-level hooks.json name hive owns. Antigravity merges
// named hooks, so hive's handlers sit beside the user's own.
const hookName = "hive"

// ours recognizes the hook command hive installs, wherever the binary lives.
var ours = regexp.MustCompile(`hive'?\s+hook\s+antigravity\b`)

// askTools are the tools that stop and wait for the user. Matching only them
// keeps PreToolUse off the path of every other tool call.
const askTools = "ask_question|ask_permission"

type commandHook struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

type hookGroup struct {
	Matcher string        `json:"matcher"`
	Hooks   []commandHook `json:"hooks"`
}

type hiveHooks struct {
	SessionStart  []commandHook `json:"SessionStart"`
	PreToolUse    []hookGroup   `json:"PreToolUse"`
	PreInvocation []commandHook `json:"PreInvocation"`
	PostToolUse   []hookGroup   `json:"PostToolUse"`
	Stop          []commandHook `json:"Stop"`
}

// command is one hook invocation: hive records the event without printing,
// then prints the empty JSON object Antigravity expects.
func command(hiveBin, event string) string {
	return agent.ShellQuote(hiveBin) + " hook antigravity " + event + " && echo {}"
}

func desiredHooks(hiveBin string) ([]byte, error) {
	hook := func(event string) commandHook {
		return commandHook{Type: "command", Command: command(hiveBin, event), Timeout: 10}
	}
	group := func(event string) hookGroup {
		return hookGroup{Matcher: askTools, Hooks: []commandHook{hook(event)}}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // keep the shell's && readable in hooks.json
	if err := enc.Encode(hiveHooks{
		SessionStart:  []commandHook{hook("SessionStart")},
		PreToolUse:    []hookGroup{group("PreToolUse")},
		PreInvocation: []commandHook{hook("PreInvocation")},
		PostToolUse:   []hookGroup{group("PostToolUse")},
		Stop:          []commandHook{hook("Stop")},
	}); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(buf.Bytes()), nil
}

// Installed reports whether hooks.json calls hive on session start.
func (a *Adapter) Installed() bool {
	data, err := os.ReadFile(a.hooksPath())
	if err != nil {
		return false
	}
	found := false
	gjson.GetBytes(data, hookName+".SessionStart").ForEach(func(_, h gjson.Result) bool {
		if ours.MatchString(h.Get("command").String()) {
			found = true
			return false
		}
		return true
	})
	return found
}

// Install adds hive's hooks to Antigravity's user-level hooks.json, keeping
// every other hook as it was.
func (a *Adapter) Install(hiveBin string) (string, error) {
	path := a.hooksPath()
	changes, existed, err := a.planInstall(hiveBin)
	if err != nil {
		return "", err
	}
	if len(changes) == 0 {
		return "already installed in " + path, nil
	}
	if err := agent.Apply(changes); err != nil {
		return "", err
	}
	if existed {
		return "updated hooks in " + path + " (new sessions report right away; running ones after a restart)", nil
	}
	return "installed hooks in " + path + " (new sessions report right away; running ones after a restart)", nil
}

// PlanInstall returns the change Install would make, without making it.
func (a *Adapter) PlanInstall(hiveBin string) ([]agent.Change, error) {
	changes, _, err := a.planInstall(hiveBin)
	return changes, err
}

func (a *Adapter) planInstall(hiveBin string) ([]agent.Change, bool, error) {
	path := a.hooksPath()
	data, err := readHooks(path)
	if err != nil {
		return nil, false, err
	}
	want, err := desiredHooks(hiveBin)
	if err != nil {
		return nil, false, err
	}
	existing := gjson.GetBytes(data, hookName)
	existed := existing.Exists()
	if existed {
		if !existing.IsObject() {
			return nil, false, fmt.Errorf("%s has a non-object %q hook; not touching it", path, hookName)
		}
		if len(existing.Map()) == 0 {
			existed = false
		} else if !hiveHooksOurs(existing) {
			return nil, false, fmt.Errorf("%s already has a %q hook not written by hive; not touching it", path, hookName)
		} else if sameJSON([]byte(existing.Raw), want) {
			return nil, true, nil
		}
	}
	out, err := sjson.SetRawBytes(data, hookName, want)
	if err != nil {
		return nil, false, err
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, out, "", "  "); err != nil {
		return nil, false, err
	}
	buf.WriteString("\n")
	old, exists, err := agent.Current(path)
	if err != nil {
		return nil, false, err
	}
	return []agent.Change{{Path: path, Old: old, New: buf.Bytes(), Mode: 0o600, Backup: exists}}, existed, nil
}

// Uninstall removes only the hook spec hive installed.
func (a *Adapter) Uninstall() (string, error) {
	path := a.hooksPath()
	changes, err := a.PlanUninstall()
	if err != nil {
		return "", err
	}
	if len(changes) == 0 {
		return "not installed in " + path, nil
	}
	if err := agent.Apply(changes); err != nil {
		return "", err
	}
	return "removed hive hooks from " + path, nil
}

// PlanUninstall returns the change Uninstall would make, without making it.
func (a *Adapter) PlanUninstall() ([]agent.Change, error) {
	path := a.hooksPath()
	data, err := readHooks(path)
	if err != nil {
		return nil, err
	}
	existing := gjson.GetBytes(data, hookName)
	if !existing.Exists() || !hiveHooksOurs(existing) {
		return nil, nil
	}
	out, err := sjson.DeleteBytes(data, hookName)
	if err != nil {
		return nil, err
	}
	old, exists, err := agent.Current(path)
	if err != nil {
		return nil, err
	}
	if len(gjson.ParseBytes(out).Map()) == 0 && !hasBackup(path) {
		return []agent.Change{{Path: path, Old: old, Remove: true}}, nil
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, out, "", "  "); err != nil {
		return nil, err
	}
	buf.WriteString("\n")
	return []agent.Change{{Path: path, Old: old, New: buf.Bytes(), Mode: 0o600, Backup: exists}}, nil
}

// hiveHooksOurs reports whether the named hook spec carries a hive command.
func hiveHooksOurs(spec gjson.Result) bool {
	if !spec.IsObject() {
		return false
	}
	found := false
	spec.ForEach(func(_, list gjson.Result) bool {
		if !list.IsArray() {
			return true
		}
		list.ForEach(func(_, entry gjson.Result) bool {
			if ours.MatchString(entry.Get("command").String()) {
				found = true
				return false
			}
			entry.Get("hooks").ForEach(func(_, h gjson.Result) bool {
				if ours.MatchString(h.Get("command").String()) {
					found = true
					return false
				}
				return true
			})
			return !found
		})
		return !found
	})
	return found
}

func sameJSON(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func hasBackup(path string) bool {
	_, err := os.Stat(path + ".bak-hive")
	return err == nil
}

func readHooks(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return []byte("{}"), nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return []byte("{}"), nil
	}
	if !gjson.ValidBytes(data) {
		return nil, fmt.Errorf("%s is not valid JSON; not touching it", path)
	}
	if !gjson.ParseBytes(data).IsObject() {
		return nil, fmt.Errorf("%s is not a JSON object; not touching it", path)
	}
	return data, nil
}
