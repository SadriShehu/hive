package adapters

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/sadrishehu/hive/internal/account"
	"github.com/sadrishehu/hive/internal/agent"
	"github.com/sadrishehu/hive/internal/fusion"
	"github.com/sadrishehu/hive/internal/proc"
	"github.com/sadrishehu/hive/internal/store"
	"github.com/sadrishehu/hive/internal/team"
	"github.com/sadrishehu/hive/internal/usage"
)

// Agent is one [[agent]] table of config.toml: a tool hive doesn't ship with,
// or changes to a built-in one. Fields left out keep the built-in values.
type Agent struct {
	Name         string   `toml:"name"`
	New          []string `toml:"new"`
	Resume       []string `toml:"resume"`
	Process      []string `toml:"process"`
	Headless     []string `toml:"headless"`
	TitleFlags   []string `toml:"title_flags"`
	SessionFlags []string `toml:"session_flags"`
	ParentEnv    string   `toml:"parent_env"`
	Models       []string `toml:"models"`
}

// Fusion is the [fusion] table of config.toml: what `auto` means when
// hive picks the model for a new agent.
type Fusion struct {
	Mode string `toml:"mode"`
	Tool string `toml:"tool"`
}

// Team is one [[team]] table of config.toml: a template `hive team new --from`
// starts a team from. A field left out is a default the command line can set.
type Team struct {
	Name      string       `toml:"name"`
	Goal      string       `toml:"goal"`
	Lead      string       `toml:"lead"`
	Cwd       string       `toml:"cwd"`
	Worktrees bool         `toml:"worktrees"`
	Members   []TeamMember `toml:"member"`
}

// TeamMember is one [[team.member]] row of a template.
type TeamMember struct {
	Role   string `toml:"role"`
	Tool   string `toml:"tool"`
	Model  string `toml:"model"`
	Prompt string `toml:"prompt"`
}

var toolName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

type Config struct {
	Adapters []agent.Adapter
	Models   usage.Catalog
	Alerts   Alerts
	Fusion   fusion.Settings
	Teams    []Team
	Accounts []account.Account
}

// Load returns the built-in adapters with the config file at path applied.
// A missing file is no config; a file with mistakes changes nothing, and Load
// says what is wrong with it.
func Load(path string) ([]agent.Adapter, error) {
	cfg, err := LoadConfig(path)
	return cfg.Adapters, err
}

// LoadConfig returns everything the config file at path sets, on top of the
// defaults. A file with mistakes changes nothing, and LoadConfig says what is
// wrong with it.
func LoadConfig(path string) (Config, error) {
	cfg := Config{Adapters: Builtin(), Models: usage.Builtin(), Alerts: defaultAlerts,
		Fusion: fusion.Settings{Mode: fusion.ModeProvider}}
	file, err := readConfig(path)
	if err != nil {
		return cfg, err
	}
	if mode, ok := fusion.ParseMode(file.Fusion.Mode); ok {
		cfg.Fusion.Mode = mode
	}
	cfg.Fusion.Tool = file.Fusion.Tool
	for _, c := range file.Agent {
		i := slices.IndexFunc(cfg.Adapters, func(a agent.Adapter) bool { return a.Spec().Name == c.Name })
		if i < 0 {
			cfg.Adapters = append(cfg.Adapters, custom{c.apply(agent.Spec{Name: c.Name})})
			continue
		}
		cfg.Adapters[i] = overridden{cfg.Adapters[i], c.apply(cfg.Adapters[i].Spec())}
	}
	cfg.Models = usage.NewCatalog(usage.Builtin(), file.Model)
	cfg.Alerts = file.Alerts
	cfg.Teams = file.Team
	cfg.Accounts = file.Account
	return cfg, nil
}

// Alerts is the [alerts] table of config.toml: how hive tells you that an
// agent needs you.
type Alerts struct {
	Tmux    bool     `toml:"tmux"`    // a message on every tmux client not looking at it; on unless set false
	Desktop bool     `toml:"desktop"` // a desktop notification too
	Command []string `toml:"command"` // a command to run, with {text}, {title}, {id} and {cwd} filled in
}

var defaultAlerts = Alerts{Tmux: true}

type configFile struct {
	Agent   []Agent           `toml:"agent"`
	Model   []usage.Model     `toml:"model"`
	Alerts  Alerts            `toml:"alerts"`
	Fusion  Fusion            `toml:"fusion"`
	Team    []Team            `toml:"team"`
	Account []account.Account `toml:"account"`
}

func readConfig(path string) (configFile, error) {
	cfg := configFile{Alerts: defaultAlerts} // what the file leaves out keeps its default
	md, err := toml.DecodeFile(path, &cfg)
	if errors.Is(err, fs.ErrNotExist) {
		return configFile{Alerts: defaultAlerts}, nil
	}
	if err != nil {
		return configFile{}, fmt.Errorf("%s: %w", path, err)
	}
	if keys := md.Undecoded(); len(keys) > 0 {
		return configFile{}, fmt.Errorf("%s: unknown setting %q", path, keys[0].String())
	}
	seen := map[string]bool{}
	for _, c := range cfg.Agent {
		switch {
		case !toolName.MatchString(c.Name):
			return configFile{}, fmt.Errorf("%s: agent name %q must be lowercase letters, digits, - or _", path, c.Name)
		case seen[c.Name]:
			return configFile{}, fmt.Errorf("%s: agent %q is defined twice", path, c.Name)
		}
		seen[c.Name] = true
	}
	if err := usage.Validate(cfg.Model); err != nil {
		return configFile{}, fmt.Errorf("%s: %w", path, err)
	}
	if _, ok := fusion.ParseMode(cfg.Fusion.Mode); cfg.Fusion.Mode != "" && !ok {
		return configFile{}, fmt.Errorf("%s: fusion mode %q must be %q or %q", path, cfg.Fusion.Mode, fusion.ModeProvider, fusion.ModeModel)
	}
	if cfg.Fusion.Tool != "" && !toolName.MatchString(cfg.Fusion.Tool) {
		return configFile{}, fmt.Errorf("%s: fusion tool %q must be lowercase letters, digits, - or _", path, cfg.Fusion.Tool)
	}
	if len(cfg.Alerts.Command) > 0 && cfg.Alerts.Command[0] == "" {
		return configFile{}, fmt.Errorf("%s: alert command needs a program", path)
	}
	if err := account.Validate(cfg.Account); err != nil {
		return configFile{}, fmt.Errorf("%s: %w", path, err)
	}
	if err := checkTeams(path, cfg.Team); err != nil {
		return configFile{}, err
	}
	return cfg, nil
}

// checkTeams says what is wrong with the [[team]] templates: a name or role
// that can't be one, one used twice, a member without a tool, or a lead that
// isn't a tool[:model] or none.
func checkTeams(path string, teams []Team) error {
	seen := map[string]bool{}
	for _, t := range teams {
		if err := team.ValidName(t.Name); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if seen[t.Name] {
			return fmt.Errorf("%s: team %q is defined twice", path, t.Name)
		}
		seen[t.Name] = true
		var specs []team.Spec
		for _, m := range t.Members {
			if err := team.ValidRole(m.Role); err != nil {
				return fmt.Errorf("%s: team %q: %w", path, t.Name, err)
			}
			if m.Tool == "" {
				return fmt.Errorf("%s: team %q member %q has no tool", path, t.Name, m.Role)
			}
			specs = append(specs, team.Spec{Role: m.Role})
		}
		switch t.Lead {
		case "", "none":
		case "self":
			return fmt.Errorf("%s: team %q lead can't be self; use a tool[:model] or none", path, t.Name)
		default:
			tool, _, _ := strings.Cut(t.Lead, ":")
			if !toolName.MatchString(tool) {
				return fmt.Errorf("%s: team %q lead %q must be a tool[:model] or none", path, t.Name, t.Lead)
			}
			specs = append(specs, team.Spec{Role: team.LeadRole})
		}
		if err := team.CheckRoles(specs); err != nil {
			return fmt.Errorf("%s: team %q: %w", path, t.Name, err)
		}
	}
	return nil
}

// apply returns spec with the fields c sets.
func (c Agent) apply(spec agent.Spec) agent.Spec {
	set := func(dst *[]string, src []string) {
		if len(src) > 0 {
			*dst = src
		}
	}
	set(&spec.New, c.New)
	set(&spec.Resume, c.Resume)
	set(&spec.Process, c.Process)
	set(&spec.Headless, c.Headless)
	set(&spec.TitleFlags, c.TitleFlags)
	set(&spec.SessionFlags, c.SessionFlags)
	set(&spec.Models, c.Models)
	if c.ParentEnv != "" {
		spec.ParentEnv = c.ParentEnv
	}
	if len(spec.Process) == 0 && len(spec.New) > 0 {
		spec.Process = []string{filepath.Base(spec.New[0])}
	}
	return spec
}

// custom is a tool defined only in config.toml. It reports in the generic
// hook format, through a `hive hook <name>` call its user sets up, so hive
// has nothing to install.
type custom struct{ spec agent.Spec }

func (c custom) Spec() agent.Spec { return c.spec }

func (c custom) ParseHook(stdin []byte, _ []string, _ func(string) string) ([]agent.Event, error) {
	return agent.ParseJSON(c.spec.Name, stdin)
}

func (c custom) Install(string) (string, error) {
	return fmt.Sprintf("nothing to install: have %s run `hive hook %[1]s` (see the README)", c.spec.Name), nil
}

func (c custom) Uninstall() (string, error) { return "nothing to remove", nil }
func (c custom) Installed() bool            { return true }

// overridden is a built-in adapter whose Spec config.toml changes. It passes
// the optional interfaces through, so imports, previews, resume checks and
// deleting for good work as before.
type overridden struct {
	agent.Adapter
	spec agent.Spec
}

func (o overridden) Spec() agent.Spec { return o.spec }

func (o overridden) Import(ctx context.Context, st *store.Store, found func(agent.ShellCommand)) (int, error) {
	if imp, ok := o.Adapter.(agent.Importer); ok {
		return imp.Import(ctx, st, found)
	}
	return 0, nil
}

func (o overridden) Tail(s store.Session, n int) ([]agent.Line, error) {
	if t, ok := o.Adapter.(agent.Tailer); ok {
		return t.Tail(s, n)
	}
	return nil, fmt.Errorf("hive can't read %s transcripts", o.spec.Name)
}

func (o overridden) CheckResume(s store.Session) error {
	if c, ok := o.Adapter.(agent.ResumeChecker); ok {
		return c.CheckResume(s)
	}
	return nil
}

func (o overridden) Present() bool {
	if p, ok := o.Adapter.(agent.Presenter); ok {
		return p.Present()
	}
	return false
}

func (o overridden) Prewarmed(chain []proc.Proc) bool {
	if w, ok := o.Adapter.(agent.Prewarmer); ok {
		return w.Prewarmed(chain)
	}
	return false
}

func (o overridden) Purge(ctx context.Context, s store.Session) error {
	if p, ok := o.Adapter.(agent.Purger); ok {
		return p.Purge(ctx, s)
	}
	return fmt.Errorf("hive can't delete %s sessions", o.spec.Name)
}

func (o overridden) ListModels(ctx context.Context) ([]string, error) {
	if l, ok := o.Adapter.(agent.ModelLister); ok {
		return l.ListModels(ctx)
	}
	return nil, nil
}

func (o overridden) ReadUsage(ctx context.Context, s store.Session, prev store.Usage, cursor string) (store.Usage, string, error) {
	if r, ok := o.Adapter.(agent.UsageReader); ok {
		return r.ReadUsage(ctx, s, prev, cursor)
	}
	return prev, cursor, agent.ErrNoUsage
}
