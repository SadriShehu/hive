package adapters

import (
	"os/exec"

	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/tmux"
)

// Available reports whether a tool is installed here: its program is on PATH,
// or its adapter says its app is installed.
func Available(a agent.Adapter) bool {
	if spec := a.Spec(); len(spec.New) > 0 {
		if _, err := exec.LookPath(spec.New[0]); err == nil {
			return true
		}
	}
	if p, ok := a.(agent.Presenter); ok {
		return p.Present()
	}
	return false
}

// NotConnected lists what hive found but isn't hooked into yet: tools it can
// start or hook here whose integration isn't installed, then tmux when its
// popup key isn't bound.
func NotConnected() []string {
	var missing []string
	for _, a := range All() {
		spec := a.Spec()
		if len(spec.New) == 0 {
			continue
		}
		if Available(a) && !a.Installed() {
			missing = append(missing, spec.Name)
		}
	}
	if tmux.Available() && tmux.PopupKey(tmux.ConfPath()) == "" {
		missing = append(missing, "tmux (prefix+a)")
	}
	return missing
}
