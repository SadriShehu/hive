package account

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/sadrishehu/hive/internal/paths"
)

const (
	Default = "default"
	Env     = "HIVE_ACCOUNT"

	ConfigDirEnv       = "CLAUDE_CONFIG_DIR"
	NoAccountDialogEnv = "CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG"

	transcriptsFolder = "projects"
)

var supportedTools = []string{"claude"}

var sharedWithDefault = []string{
	transcriptsFolder, "file-history", "settings.json", "CLAUDE.md", "skills", "plugins",
	"hooks", "agents", "commands", "keybindings.json", "plans",
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

type Account struct {
	Tool      string `toml:"tool"`
	Name      string `toml:"name"`
	ConfigDir string `toml:"config_dir"`
}

func Supports(tool string) bool { return slices.Contains(supportedTools, tool) }

func NameOrDefault(name string) string {
	if name == "" {
		return Default
	}
	return name
}

func DefaultConfigDir(getenv func(string) string) string {
	if dir := getenv(ConfigDirEnv); dir != "" && getenv(Env) == "" {
		return dir
	}
	return filepath.Join(paths.Home(), ".claude")
}

func Validate(accounts []Account) error {
	seen := map[string]bool{}
	dirs := map[string]bool{filepath.Clean(DefaultConfigDir(os.Getenv)): true}
	for _, a := range accounts {
		key := a.Tool + "/" + a.Name
		switch {
		case !Supports(a.Tool):
			return fmt.Errorf("account %q: hive switches accounts only for claude, not for %q", a.Name, a.Tool)
		case !validName.MatchString(a.Name):
			return fmt.Errorf("account name %q must be lowercase letters, digits, - or _", a.Name)
		case a.Name == Default:
			return fmt.Errorf("account name %q is the tool's own login; use another name", Default)
		case seen[key]:
			return fmt.Errorf("account %q is defined twice for %s", a.Name, a.Tool)
		case a.ConfigDir == "":
			return fmt.Errorf("account %q needs a config_dir: the Claude Code folder that holds its login", a.Name)
		case dirs[a.Dir()]:
			return fmt.Errorf("account %q: config_dir %s is the folder of another account", a.Name, a.ConfigDir)
		}
		seen[key] = true
		dirs[a.Dir()] = true
	}
	return nil
}

func Find(accounts []Account, tool, name string) (Account, bool) {
	i := slices.IndexFunc(accounts, func(a Account) bool { return a.Tool == tool && a.Name == name })
	if i < 0 {
		return Account{}, false
	}
	return accounts[i], true
}

func NamesInOrder(accounts []Account, tool string) []string {
	names := []string{Default}
	for _, a := range accounts {
		if a.Tool == tool {
			names = append(names, a.Name)
		}
	}
	return names
}

func (a Account) Dir() string {
	dir := paths.Expand(a.ConfigDir)
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return filepath.Clean(dir)
}

func (a Account) Environ() map[string]string {
	return map[string]string{ConfigDirEnv: a.Dir(), Env: a.Name}
}

func (a Account) CheckReady(defaultDir string) error {
	ours, err := os.Stat(filepath.Join(a.Dir(), transcriptsFolder))
	if err != nil {
		return fmt.Errorf("account %s is not set up: run `hive account setup %s`", a.Name, a.Name)
	}
	theirs, err := os.Stat(filepath.Join(defaultDir, transcriptsFolder))
	if err != nil || !os.SameFile(ours, theirs) {
		return fmt.Errorf("account %s: %s does not share the sessions of %s, so a session can't continue there: run `hive account setup %s`",
			a.Name, filepath.Join(a.Dir(), transcriptsFolder), defaultDir, a.Name)
	}
	return nil
}

type SetupResult struct {
	Linked   []string
	KeptOwn  []string
	NotFound []string
}

func (a Account) Setup(defaultDir string) (SetupResult, error) {
	var result SetupResult
	if err := os.MkdirAll(filepath.Join(defaultDir, transcriptsFolder), 0o755); err != nil {
		return result, err
	}
	if err := os.MkdirAll(a.Dir(), 0o700); err != nil {
		return result, err
	}
	for _, entry := range sharedWithDefault {
		source, target := filepath.Join(defaultDir, entry), filepath.Join(a.Dir(), entry)
		sourceInfo, err := os.Stat(source)
		if err != nil {
			result.NotFound = append(result.NotFound, entry)
			continue
		}
		if targetInfo, err := os.Stat(target); err == nil {
			if !os.SameFile(sourceInfo, targetInfo) {
				result.KeptOwn = append(result.KeptOwn, entry)
			}
			continue
		}
		if _, err := os.Lstat(target); err == nil {
			if err := os.Remove(target); err != nil {
				return result, err
			}
		}
		if err := os.Symlink(source, target); err != nil {
			return result, err
		}
		result.Linked = append(result.Linked, entry)
	}
	if slices.Contains(result.KeptOwn, transcriptsFolder) {
		return result, errors.New(filepath.Join(a.Dir(), transcriptsFolder) +
			" already holds sessions of its own; move them away, then run the setup again")
	}
	return result, nil
}
