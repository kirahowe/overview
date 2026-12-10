// Package config settles overview's settings once, as a process starts:
// each comes from its flag, then from the config file, then from a default.
// The result is a value the caller passes down. Nothing here reads the
// environment, which every process shares and any of them can change.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultSocket names overview's tmux server, so it never shares one
	// with other tmux use.
	DefaultSocket = "overview"
	// DefaultTheme is the theme used when nothing chooses another.
	DefaultTheme = "one-dark"
	// DefaultClaude is the claude binary, found on PATH.
	DefaultClaude = "claude"
	// DefaultIssues is the issues binary, found on PATH. Without one the
	// cockpit and the task picker list no issues.
	DefaultIssues = "issues"
)

// Values is what one source says about each setting, "" where it says
// nothing.
type Values struct {
	Home   string // the Claude Code config directory, a name or a path
	Theme  string // a theme name or path
	Socket string // the name of overview's tmux socket
	Claude string // the claude binary
	Issues string // the issues binary; "" once resolved means none
	// OrchestratorDir is where the orchestrator runs, "" for the
	// default, which the fleet package settles.
	OrchestratorDir string
}

// Config is the settings a process runs with. Home stays "" when nothing
// names one, and the fleet package settles what that means.
type Config struct {
	Dir  string // overview's own directory: the config file, themes, tmux.conf
	User string // the user's home directory
	Values
}

// keys maps each config file key to its setting.
var keys = map[string]func(*Values) *string{
	"home":   func(v *Values) *string { return &v.Home },
	"theme":  func(v *Values) *string { return &v.Theme },
	"socket": func(v *Values) *string { return &v.Socket },
	"claude": func(v *Values) *string { return &v.Claude },
	"issues": func(v *Values) *string { return &v.Issues },

	"orchestrator_dir": func(v *Values) *string { return &v.OrchestratorDir },
}

// Settings reads "key = value" lines. Blank lines and lines starting with #
// are comments; a value may itself start with #, so comments never trail a
// value.
func Settings(src string) (map[string]string, error) {
	kv := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(src))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if !ok || key == "" || value == "" {
			return nil, fmt.Errorf("line %d: want key = value, got %q", n, line)
		}
		kv[key] = value
	}
	return kv, sc.Err()
}

// Parse reads a config file. An unknown key is an error, so a typo does
// not silently leave a setting at its default.
func Parse(src string) (Values, error) {
	kv, err := Settings(src)
	if err != nil {
		return Values{}, err
	}
	var v Values
	for k, value := range kv {
		field, ok := keys[k]
		if !ok {
			return Values{}, fmt.Errorf("unknown key %q", k)
		}
		*field(&v) = value
	}
	return v, nil
}

// Resolve settles each setting: the flag, then the file, then the default.
// A theme, claude or issues that is a path, rather than a name, is made absolute,
// so it means the same to every process overview starts: ~/ is user, the
// user's home directory, and a relative path is from cwd for a flag and
// from dir for the file. The orchestrator directory is always a path, so it
// is made absolute the same way even without a slash in it.
func Resolve(dir string, flags, file Values, user, cwd string) (Config, error) {
	pick := func(flag, file, def string) string {
		switch {
		case flag != "":
			return flag
		case file != "":
			return file
		}
		return def
	}
	base := func(flag string) string {
		if flag != "" {
			return cwd
		}
		return dir
	}
	path := func(flag, file, def string) string {
		return absolute(pick(flag, file, def), user, base(flag))
	}
	orchDir := pick(flags.OrchestratorDir, file.OrchestratorDir, "")
	if orchDir != "" && !strings.HasPrefix(orchDir, "~/") && !filepath.IsAbs(orchDir) {
		orchDir = filepath.Join(base(flags.OrchestratorDir), orchDir)
	}
	c := Config{Dir: dir, User: user, Values: Values{
		Home:   pick(flags.Home, file.Home, ""),
		Theme:  path(flags.Theme, file.Theme, DefaultTheme),
		Socket: pick(flags.Socket, file.Socket, DefaultSocket),
		Claude: path(flags.Claude, file.Claude, DefaultClaude),
		Issues: path(flags.Issues, file.Issues, DefaultIssues),

		OrchestratorDir: absolute(orchDir, user, dir),
	}}
	// tmux -L takes a name; a path would put the socket somewhere else.
	if strings.ContainsRune(c.Socket, '/') {
		return Config{}, fmt.Errorf("socket %q: want a name, not a path", c.Socket)
	}
	return c, nil
}

// FindClaude gives c the full path of a claude named without one, as look,
// exec.LookPath outside tests, finds it on PATH. The processes overview
// starts in tmux then run that claude, whatever the tmux server's PATH.
// One look cannot find is left as it is, to fail where it is run.
func (c Config) FindClaude(look func(string) (string, error)) Config {
	if strings.ContainsRune(c.Claude, '/') {
		return c
	}
	if p, err := look(c.Claude); err == nil {
		c.Claude = absolute(p, c.User, c.Dir)
	}
	return c
}

// FindIssues gives c the full path of the issues binary, as look finds it.
// Not finding the default, issues on PATH, is not an error: Issues becomes
// "" and the feature is off. Not finding one the user named, by a flag or
// in the config file, is.
func (c Config) FindIssues(look func(string) (string, error)) (Config, error) {
	p, err := look(c.Issues)
	switch {
	case err != nil && c.Issues == DefaultIssues:
		c.Issues = ""
		return c, nil
	case err != nil:
		return Config{}, fmt.Errorf("issues %q: %w", c.Issues, err)
	}
	c.Issues = absolute(p, c.User, c.Dir)
	return c, nil
}

// absolute makes v absolute when it is a path, one with a slash in it: a
// leading ~/ is user, and a relative path is from base. A name, or a path
// already absolute, is left as it is.
func absolute(v, user, base string) string {
	switch {
	case strings.HasPrefix(v, "~/"):
		return filepath.Join(user, v[2:])
	case strings.ContainsRune(v, '/') && !filepath.IsAbs(v):
		return filepath.Join(base, v)
	}
	return v
}

// DefaultDir is overview's directory for the user whose home is userHome.
func DefaultDir(userHome string) string { return filepath.Join(userHome, ".config", "overview") }

// Load reads the config file in dir, or in the default directory of user,
// the user's home directory, when dir is "", and resolves it against the
// flags, which were given in cwd. A missing file says nothing.
func Load(dir string, flags Values, user, cwd string) (Config, error) {
	if dir == "" {
		dir = DefaultDir(user)
	}
	// Absolute, so it means the same to the processes this one starts.
	dir = absolute(dir, user, cwd)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(cwd, dir)
	}
	path := filepath.Join(dir, "config")
	var file Values
	switch src, err := os.ReadFile(path); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return Config{}, err
	default:
		if file, err = Parse(string(src)); err != nil {
			return Config{}, fmt.Errorf("%s: %w", path, err)
		}
	}
	return Resolve(dir, flags, file, user, cwd)
}
