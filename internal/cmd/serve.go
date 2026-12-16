package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/sadrishehu/hive/internal/adapters"
	"github.com/sadrishehu/hive/internal/ops"
	"github.com/sadrishehu/hive/internal/paths"
	"github.com/sadrishehu/hive/internal/store"
	"github.com/sadrishehu/hive/internal/tmux"
	"github.com/sadrishehu/hive/internal/web"
)

const (
	serveSession   = "hive"
	serveWindow    = "hive-serve"
	serveStartWait = 5 * time.Second
	serveStopWait  = 7 * time.Second
	servePoll      = 100 * time.Millisecond
)

type serveFlags struct {
	addr        string
	allowRemote bool
	host        string
	login       string
	staticDir   string
}

func (f *serveFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.addr, "addr", web.DefaultAddr, "where to listen")
	cmd.Flags().BoolVar(&f.allowRemote, web.RemoteFlag, false, "listen on an address other machines can reach")
	cmd.Flags().StringVar(&f.host, "host", "", "the name a phone reaches it by, e.g. mac.tailnet.ts.net; kept for later starts")
	cmd.Flags().StringVar(&f.login, "login", "", "the Tailscale login allowed through that name; kept for later starts")
	cmd.Flags().StringVar(&f.staticDir, "static-dir", "", "read the web app's files from this folder, for development")
	cmd.Flags().MarkHidden("static-dir")
}

func (f *serveFlags) argv() []string {
	argv := []string{"serve", "--addr", f.addr}
	if f.allowRemote {
		argv = append(argv, "--"+web.RemoteFlag)
	}
	if f.host != "" {
		argv = append(argv, "--host", f.host)
	}
	if f.login != "" {
		argv = append(argv, "--login", f.login)
	}
	if f.staticDir != "" {
		argv = append(argv, "--static-dir", f.staticDir)
	}
	return argv
}

func newServeCmd() *cobra.Command {
	var flags serveFlags
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve hive to a browser on this machine, for a phone or tablet",
		Long: "Serve hive's tree, panes and teams to a browser. It listens on 127.0.0.1 only; a phone\n" +
			"reaches it through `tailscale serve`. It is optional: every other hive command works\n" +
			"without it. `hive serve` runs here until Ctrl+C; `hive serve start` runs it in a window\n" +
			"of the hive tmux session.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error { return runServe(cmd.Context(), flags) },
	}
	flags.register(cmd)
	cmd.AddCommand(newServeStartCmd(), newServeStopCmd(), newServeStatusCmd(),
		newServePairCmd(), newServeDevicesCmd(), newServeRevokeCmd())
	return cmd
}

func runServe(ctx context.Context, flags serveFlags) error {
	if !tmux.Available() {
		return errors.New("tmux isn't on PATH, and hive reaches every agent through tmux")
	}
	if err := web.ValidateAddr(flags.addr, flags.allowRemote); err != nil {
		return err
	}
	st, err := store.Open(paths.DBPath())
	if err != nil {
		return err
	}
	defer st.Close()
	cfg := adapters.Current()
	backend := ops.NewLive(st, cfg.Adapters, cfg.Models, cfg.Fusion, nil, cfg.Accounts)
	server, err := web.New(web.Config{Addr: flags.addr, AllowRemote: flags.allowRemote,
		Version: resolvedVersion(), DataDir: paths.DataDir(), Host: flags.host, Login: flags.login,
		StaticDir: flags.staticDir, Backend: backend, DBPath: paths.DBPath(), Logf: logInfo})
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.Run(ctx, func(state web.State) {
		if warning := remoteWarning(state.Addr); warning != "" {
			fmt.Fprintln(os.Stderr, warning)
		}
		fmt.Fprintf(os.Stderr, "hive serve %s at %s (pid %d) · Ctrl+C stops it\n", state.Version, state.URL(), state.PID)
	})
}

func remoteWarning(addr string) string {
	if web.ValidateAddr(addr, false) == nil {
		return ""
	}
	return fmt.Sprintf("warning: other machines can reach %s, over plain HTTP. A browser on another machine can't pair without an HTTPS\n"+
		"proxy in front, and with --login set every request straight from another machine is refused.", addr)
}

func newServeStartCmd() *cobra.Command {
	var flags serveFlags
	cmd := &cobra.Command{
		Use:   "start",
		Short: "Run hive serve in a window of the hive tmux session",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := web.ValidateAddr(flags.addr, flags.allowRemote); err != nil {
				return err
			}
			statePath := web.StatePath(paths.DataDir())
			if running, ok, _ := web.RunningState(statePath); ok {
				return fmt.Errorf("hive serve already runs at %s (pid %d); `hive serve stop` stops it", running.URL(), running.PID)
			}
			if err := openServeWindow(flags.argv()); err != nil {
				return err
			}
			state, err := awaitServe(statePath, serveStartWait)
			if err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "hive serve %s at %s (pid %d), in window %s of tmux session %s\n",
				state.Version, state.URL(), state.PID, serveWindow, serveSession)
			return nil
		},
	}
	flags.register(cmd)
	return cmd
}

func openServeWindow(argv []string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if !tmux.HasSession(serveSession) {
		home, _ := os.UserHomeDir()
		if _, err := tmux.Run("new-session", "-d", "-s", serveSession, "-c", home); err != nil && !tmux.HasSession(serveSession) {
			return err
		}
	}
	home, _ := os.UserHomeDir()
	_, err = tmux.NewWindow(tmux.Window{Session: serveSession, Name: serveWindow, Dir: home,
		Argv: append([]string{self}, argv...), Detached: true})
	return err
}

func awaitServe(statePath string, limit time.Duration) (web.State, error) {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if state, ok, _ := web.RunningState(statePath); ok {
			return state, nil
		}
		time.Sleep(servePoll)
	}
	return web.State{}, fmt.Errorf("hive serve didn't come up within %s; window %s of tmux session %s shows why",
		limit, serveWindow, serveSession)
}

func newServeStopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the running hive serve",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			statePath := web.StatePath(paths.DataDir())
			state, ok, err := web.RunningState(statePath)
			if err != nil {
				return err
			}
			if !ok {
				fmt.Fprintln(os.Stderr, "hive serve isn't running")
				return nil
			}
			if err := stopServe(statePath, state, serveStopWait); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "stopped hive serve (pid %d)\n", state.PID)
			return nil
		},
	}
}

func stopServe(statePath string, state web.State, limit time.Duration) error {
	if !web.IsServeProcess(state.PID) {
		return fmt.Errorf("pid %d from %s isn't a hive serve; remove that file if it is stale", state.PID, shortPath(statePath))
	}
	if err := syscall.Kill(state.PID, syscall.SIGTERM); err != nil {
		return err
	}
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if _, ok, _ := web.RunningState(statePath); !ok {
			return nil
		}
		time.Sleep(servePoll)
	}
	return fmt.Errorf("hive serve (pid %d) didn't stop within %s", state.PID, limit)
}

func newServeStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Say whether hive serve runs, and where",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			state, ok, err := web.RunningState(web.StatePath(paths.DataDir()))
			if err != nil {
				return err
			}
			fmt.Println(serveStatusLine(state, ok, resolvedVersion(), time.Now()))
			return nil
		},
	}
}

func serveStatusLine(state web.State, running bool, binaryVersion string, now time.Time) string {
	if !running {
		return "hive serve isn't running"
	}
	since := now.Sub(time.UnixMilli(state.StartedAt)).Round(time.Second)
	line := fmt.Sprintf("hive serve %s at %s (pid %d), up %s", state.Version, state.URL(), state.PID, since)
	if state.Version != binaryVersion {
		line += fmt.Sprintf(" · this hive is %s: `hive serve stop`, then start it again", binaryVersion)
	}
	return line
}

func checkServe(c *checkup) {
	state, running, err := web.RunningState(web.StatePath(paths.DataDir()))
	switch {
	case err != nil:
		c.warn("hive serve: "+err.Error(), "remove "+shortPath(web.StatePath(paths.DataDir()))+" if it is damaged")
	case !running:
		c.skip("hive serve isn't running (optional: `hive serve start` serves hive to a browser)")
	case state.Version != resolvedVersion():
		c.warn(fmt.Sprintf("hive serve %s at %s (pid %d) is older than this hive (%s)", state.Version, state.URL(), state.PID, resolvedVersion()),
			"`hive serve stop`, then `hive serve start`")
	default:
		c.ok(fmt.Sprintf("hive serve %s at %s (pid %d)", state.Version, state.URL(), state.PID))
	}
}

func serveAdmin() (web.Admin, error) {
	state, ok, err := web.RunningState(web.StatePath(paths.DataDir()))
	if err != nil {
		return web.Admin{}, err
	}
	if !ok {
		return web.Admin{}, errors.New("hive serve isn't running; `hive serve start` starts it")
	}
	return web.NewAdmin(state), nil
}

func newServePairCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "pair",
		Short: "Print a link that lets one browser in, once, within 5 minutes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			admin, err := serveAdmin()
			if err != nil {
				return err
			}
			offer, err := admin.Pair()
			if err != nil {
				return err
			}
			fmt.Println(pairText(offer, time.Now()))
			return nil
		},
	}
}

func pairText(offer web.PairOffer, now time.Time) string {
	left := time.UnixMilli(offer.ExpiresAt).Sub(now).Round(time.Minute)
	text := fmt.Sprintf("open  %s\ncode  %s\nIt works once, for %s.", offer.Link, offer.Code, left)
	if !offer.Public {
		text += "\nThis link works on this machine only. For a phone: `tailscale serve`, then start hive serve with --host <name>."
	}
	return text
}

func newServeDevicesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "devices",
		Short: "List the browsers that are paired",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			admin, err := serveAdmin()
			if err != nil {
				return err
			}
			devices, err := admin.Devices()
			if err != nil {
				return err
			}
			if len(devices) == 0 {
				fmt.Println("no device is paired; `hive serve pair` prints a link")
				return nil
			}
			for _, d := range devices {
				fmt.Printf("%s  %s  paired %s\n", d.ID, time.UnixMilli(d.PairedAt).Format("2006-01-02 15:04"), d.Name)
			}
			return nil
		},
	}
}

func newServeRevokeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "revoke <device>",
		Short: "Take a paired browser's access away",
		Args:  oneArg("device", "<device>", "hive serve devices lists them"),
		RunE: func(cmd *cobra.Command, args []string) error {
			admin, err := serveAdmin()
			if err != nil {
				return err
			}
			device, err := admin.Revoke(args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "revoked %s (%s)\n", device.ID, device.Name)
			return nil
		},
	}
}
