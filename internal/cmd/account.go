package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/sadrishehu/hive/internal/account"
	"github.com/sadrishehu/hive/internal/adapters"
	"github.com/sadrishehu/hive/internal/store"
	"github.com/sadrishehu/hive/internal/tracker"
)

const accountTool = "claude"

func newAccountCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "account",
		Short: "Backup Claude accounts: which one is in use, and move a session to another",
		Long: "A backup account is an [[account]] table in config.toml: a name and a second Claude Code\n" +
			"folder (config_dir) with its own login. When a Claude session stops at the usage limit of its\n" +
			"account, hive stops it and reopens it with the next account that is not at its limit.\n" +
			"New and reopened sessions start with the first account that is not at its limit.\n" +
			"The account named default is the login Claude Code already has.",
	}
	cmd.AddCommand(newAccountLsCmd(), newAccountSwitchCmd(), newAccountResetCmd(), newAccountSetupCmd())
	return cmd
}

func newAccountLsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "ls",
		Short: "List the accounts, the one in use, and the ones at their limit",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, tr, _, err := openTracker()
			if err != nil {
				return err
			}
			defer st.Close()
			states, err := tr.AccountStates(accountTool)
			if err != nil {
				return err
			}
			for _, state := range states {
				fmt.Println(accountRowText(state, accountStateText(tr.Accounts, state.Name)))
			}
			if len(states) == 1 {
				fmt.Fprintln(os.Stderr, "no backup account: add an [[account]] table to config.toml")
			}
			return nil
		},
	}
}

func accountRowText(state tracker.AccountState, where string) string {
	use := ""
	switch {
	case state.Active:
		use = "in use"
	case state.LimitedUntil > 0:
		use = "at its limit until " + time.UnixMilli(state.LimitedUntil).Format("Mon 15:04")
	}
	return fmt.Sprintf("%-12s %-8s %-28s %s", state.Name, accountTool, use, where)
}

func accountStateText(accounts []account.Account, name string) string {
	defaultDir := account.DefaultConfigDir(os.Getenv)
	if name == account.Default {
		return homePath(defaultDir)
	}
	configured, _ := account.Find(accounts, accountTool, name)
	where := homePath(configured.Dir())
	if err := configured.CheckReady(defaultDir); err != nil {
		return where + " · not set up: run `hive account setup " + name + "`"
	}
	if _, err := os.Stat(filepath.Join(configured.Dir(), ".claude.json")); err != nil {
		return where + " · no login seen: run `" + loginCommand(configured) + "` and /login"
	}
	return where + " · ready"
}

func loginCommand(a account.Account) string {
	return account.ConfigDirEnv + "=" + homePath(a.Dir()) + " claude"
}

func newAccountSetupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "setup <name>",
		Short: "Make an account's Claude Code folder share the sessions and settings of the default one",
		Long: "Make the config_dir of an [[account]] and link the sessions, settings, hooks, skills and\n" +
			"plugins of the default Claude Code folder into it, so that a session can continue there\n" +
			"and behaves the same. The login stays separate: that is what makes it another account.\n" +
			"Something the folder already has of its own is left as it is. Safe to run again.",
		Args: oneArg("account", "<name>", "it is the name of an [[account]] table in config.toml"),
		RunE: func(cmd *cobra.Command, args []string) error {
			configured, ok := account.Find(adapters.Current().Accounts, accountTool, args[0])
			if !ok {
				return fmt.Errorf("no account %q in config.toml; add an [[account]] table with tool, name and config_dir", args[0])
			}
			result, err := configured.Setup(account.DefaultConfigDir(os.Getenv))
			printSetupResult(configured, result)
			return err
		},
	}
}

func printSetupResult(configured account.Account, result account.SetupResult) {
	if len(result.Linked) > 0 {
		fmt.Printf("linked into %s: %s\n", homePath(configured.Dir()), strings.Join(result.Linked, ", "))
	}
	if len(result.KeptOwn) > 0 {
		fmt.Printf("left as they are (the folder has its own): %s\n", strings.Join(result.KeptOwn, ", "))
	}
	fmt.Printf("next: run `%s`, then /login with the other account, then leave\n", loginCommand(configured))
}

func newAccountSwitchCmd() *cobra.Command {
	var to, limited string
	cmd := &cobra.Command{
		Use:   "switch <id>",
		Short: "Stop a Claude session and reopen it with another account",
		Long: "Stop a Claude session and reopen it in a new tmux window with another account, with a\n" +
			"message to continue. --to names the account. --limited records that an account is at its\n" +
			"limit and, without --to, takes the first one that is not; the hook uses it.",
		Args: oneArg("session", "<id>", "hive ls lists them"),
		RunE: withSession(func(cmd *cobra.Command, tr *tracker.Tracker, s store.Session, _ []string) error {
			next, err := switchAccount(tr, s, to, limited)
			if err != nil {
				if limited != "" {
					logf("account switch %s from %s: %v", s.ID, limited, err)
				}
				return err
			}
			all, _ := tr.Store.All()
			fmt.Fprintf(os.Stderr, "%s now runs with account %s\n", shortID(shortIDs(all), s.ID), next)
			return nil
		}),
	}
	cmd.Flags().StringVar(&to, "to", "", "the account to switch to")
	cmd.Flags().StringVar(&limited, "limited", "", "an account that just reached its usage limit")
	return cmd
}

func switchAccount(tr *tracker.Tracker, s store.Session, to, limited string) (string, error) {
	switch {
	case to == "" && limited == "":
		return "", errors.New("say where to: --to <account>, or --limited <account> for the next one not at its limit; hive account ls lists them")
	case to == "":
		next, _, err := tr.SwitchLimitedAccount(s, limited)
		return next, err
	case limited != "":
		if err := tr.MarkAccountLimited(s.Tool, limited); err != nil {
			return "", err
		}
	}
	_, err := tr.SwitchAccount(s, to)
	return to, err
}

func newAccountResetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "reset <name>",
		Short: "Forget that an account is at its limit",
		Args:  oneArg("account", "<name>", "hive account ls lists them"),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, tr, _, err := openTracker()
			if err != nil {
				return err
			}
			defer st.Close()
			if _, ok := account.Find(tr.Accounts, accountTool, args[0]); !ok && args[0] != account.Default {
				return fmt.Errorf("no account %q; hive account ls lists them", args[0])
			}
			return st.ClearAccountLimit(accountTool, args[0])
		},
	}
}

func startAccountSwitch(sessionID, limited string) {
	exe, err := os.Executable()
	if err != nil {
		logf("account switch %s: %v", sessionID, err)
		return
	}
	c := exec.Command(exe, "account", "switch", sessionID, "--limited", limited)
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	c.Env = os.Environ()
	if err := c.Start(); err != nil {
		logf("account switch %s: %v", sessionID, err)
		return
	}
	c.Process.Release()
}
