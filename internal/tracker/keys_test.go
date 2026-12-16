package tracker

import (
	"slices"
	"strings"
	"testing"

	"github.com/sadrishehu/hive/internal/store"
)

type pressed struct {
	pane string
	keys []string
}

func keysTracker(t *testing.T) (*Tracker, *[]pressed) {
	t.Helper()
	tr, _ := newWorld(t)
	var got []pressed
	tr.Press = func(pane string, keys []string) error {
		got = append(got, pressed{pane, slices.Clone(keys)})
		return nil
	}
	tr.HasPane = func(pane string) bool { return pane == "%1" }
	return tr, &got
}

func TestKeysPressesAllowedKeysInTheSessionsPane(t *testing.T) {
	tr, got := keysTracker(t)
	s := store.Session{ID: "claude:a", Tool: "claude", Kind: store.KindInteractive, Status: store.StatusAttention, PID: 100, Pane: "%1"}
	if err := tr.Keys(s, []string{"Down", "2", "Enter"}); err != nil {
		t.Fatal(err)
	}
	want := []pressed{{"%1", []string{"Down", "2", "Enter"}}}
	if len(*got) != 1 || (*got)[0].pane != want[0].pane || !slices.Equal((*got)[0].keys, want[0].keys) {
		t.Fatalf("pressed %v, want %v", *got, want)
	}
	if at, recorded, err := tr.Store.Input(inputKey(s)); err != nil || recorded {
		t.Fatalf("a key was recorded as a message at %d (err %v)", at, err)
	}
}

func TestKeysRefusesAKeyOutsideTheList(t *testing.T) {
	tr, got := keysTracker(t)
	s := store.Session{ID: "claude:a", Tool: "claude", Kind: store.KindInteractive, PID: 100, Pane: "%1"}
	for _, keys := range [][]string{{"C-d"}, {"Enter", "rm -rf /"}, {"q"}, {""}, nil} {
		err := tr.Keys(s, keys)
		if err == nil {
			t.Fatalf("Keys(%q) pressed", keys)
		}
	}
	if len(*got) != 0 {
		t.Fatalf("pressed %v", *got)
	}
	if err := tr.Keys(s, []string{"C-d"}); !strings.Contains(err.Error(), `"C-d"`) || !strings.Contains(err.Error(), "Escape") {
		t.Fatalf("the refusal doesn't name the key and the list: %v", err)
	}
}

func TestKeysRefusesASessionWithNoLivePane(t *testing.T) {
	tr, got := keysTracker(t)
	for _, c := range []struct {
		name string
		s    store.Session
		want string
	}{
		{"ended", store.Session{ID: "claude:a", Kind: store.KindInteractive, Status: store.StatusExited}, "isn't running"},
		{"its pane is gone", store.Session{ID: "claude:a", Kind: store.KindInteractive, Status: store.StatusIdle, PID: 100, Pane: "%9"}, "outside tmux"},
		{"headless", store.Session{ID: "claude:a", Kind: store.KindHeadless, Status: store.StatusWorking, PID: 100}, "headless"},
		{"subagent", store.Session{ID: "claude:a/b", Kind: store.KindInternal, Status: store.StatusWorking, Pane: "%1"}, "through its parent"},
	} {
		err := tr.Keys(c.s, []string{"Enter"})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error with %q", c.name, err, c.want)
		}
	}
	if len(*got) != 0 {
		t.Fatalf("pressed %v", *got)
	}
}
