package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sadrishehu/hive/internal/store"
	"github.com/sadrishehu/hive/internal/tracker"
)

func newKeysCmd() *cobra.Command {
	allowed := strings.Join(tracker.AllowedKeys(), " ")
	return &cobra.Command{
		Use:   "keys <id> <key>...",
		Short: "Press single keys in a session's pane, to answer a prompt",
		Long: "Press keys in a session's pane, one after the other, with no text and no Enter of its\n" +
			"own: what a permission prompt or a menu needs. `hive send` types a message instead.\n" +
			"The keys, as tmux names them: " + allowed + ".",
		Args: keyArgs,
		RunE: withSession(func(cmd *cobra.Command, tr *tracker.Tracker, s store.Session, args []string) error {
			if err := tr.Keys(s, args); err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, "pressed "+strings.Join(args, " "))
			return nil
		}),
	}
}

func keyArgs(cmd *cobra.Command, args []string) error {
	syntax := cmd.CommandPath() + " <id> <key>..."
	switch len(args) {
	case 0:
		return fmt.Errorf("%s needs a session: %s (hive ls lists them)", cmd.CommandPath(), syntax)
	case 1:
		return fmt.Errorf("%s needs a key: %s (%s)", cmd.CommandPath(), syntax, strings.Join(tracker.AllowedKeys(), " "))
	}
	return nil
}
