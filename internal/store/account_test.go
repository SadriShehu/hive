package store

import (
	"path/filepath"
	"testing"
)

func TestAccountLimitsEndAndCanBeCleared(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "hive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.LimitAccount("claude", "default", 5_000, 1_000); err != nil {
		t.Fatal(err)
	}
	if err := st.LimitAccount("claude", "backup", 9_000, 1_000); err != nil {
		t.Fatal(err)
	}
	limited, err := st.LimitedAccounts("claude", 6_000)
	if err != nil || len(limited) != 1 || limited["backup"] != 9_000 {
		t.Fatalf("at 6000: limited = %v, err = %v, want only backup until 9000", limited, err)
	}
	if err := st.ClearAccountLimit("claude", "backup"); err != nil {
		t.Fatal(err)
	}
	if limited, _ := st.LimitedAccounts("claude", 6_000); len(limited) != 0 {
		t.Fatalf("after clear: limited = %v, want none", limited)
	}
	if other, _ := st.LimitedAccounts("codex", 0); len(other) != 0 {
		t.Fatalf("codex: limited = %v, want none", other)
	}
}

func TestQuotaKeyKeepsTheDefaultAccountUnderTheToolName(t *testing.T) {
	for account, want := range map[string]string{"": "claude", "default": "claude", "backup": "claude@backup"} {
		if got := QuotaKey("claude", account); got != want {
			t.Errorf("QuotaKey(claude, %q) = %q, want %q", account, got, want)
		}
	}
}
