package tracker

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/sadrishehu/hive/internal/store"
)

var allowedKeys = []string{
	"Enter", "Escape", "Up", "Down", "Left", "Right", "Tab", "BTab", "Space", "BSpace",
	"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "y", "n", "C-c",
}

func AllowedKeys() []string { return slices.Clone(allowedKeys) }

func (t *Tracker) CanKey(s store.Session) error {
	return KeyRefusal(s, s.Pane != "" && t.paneExists(s.Pane))
}

func KeyRefusal(s store.Session, hasPane bool) error {
	if s.Kind == store.KindInternal {
		return errors.New("a subagent takes keys only through its parent")
	}
	if hasPane {
		return nil
	}
	if !s.Live() {
		return errors.New("it isn't running, so there is no screen to press keys on")
	}
	if s.Kind == store.KindHeadless {
		return fmt.Errorf("it's a headless run (pid %d) and takes no keys", s.PID)
	}
	return fmt.Errorf("it runs outside tmux (pid %d), where hive can't press keys", s.PID)
}

func (t *Tracker) Keys(s store.Session, keys []string) error {
	if len(keys) == 0 {
		return errors.New("no key to press")
	}
	for _, key := range keys {
		if !slices.Contains(allowedKeys, key) {
			return fmt.Errorf("hive doesn't press %q; the keys are %s", key, strings.Join(allowedKeys, " "))
		}
	}
	if err := t.CanKey(s); err != nil {
		return err
	}
	return t.press(s.Pane, keys)
}

func InputRefusal(s store.Session) error {
	if !s.Live() {
		return nil
	}
	switch s.Kind {
	case store.KindInternal:
		return errors.New("a subagent takes input only through its parent")
	case store.KindHeadless:
		return fmt.Errorf("it's a headless run (pid %d) and can't take input; send once it finishes", s.PID)
	}
	return fmt.Errorf("it runs outside tmux (pid %d), where hive can't type", s.PID)
}

func StopRefusal(s store.Session) error {
	if s.PID <= 0 {
		return errors.New("it isn't running as a process of its own")
	}
	return nil
}
