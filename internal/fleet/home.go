// Package fleet reads and records the state of the Claude Code sessions that
// belong to one config directory.
package fleet

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Home is one Claude Code config directory, such as ~/.claude-work, and the
// claude that runs against it. Everything overview reads or writes sits under
// a single Home, so sessions from another config directory never show up
// beside it.
type Home struct {
	Dir    string // the config directory, absolute
	Claude string // the claude binary to run
	User   string // the user's home directory
}

// ResolveHome finds the config directory that spec names, as --home or the
// config file's home line gives it. A bare name such as "work" means
// ~/.claude-work, and ~ is user, the user's home directory. Nothing named
// means Claude Code's own default, ~/.claude.
func ResolveHome(spec, user string) (string, error) {
	dir := spec
	if dir == "" {
		dir = "~/.claude"
	}
	switch {
	case dir == "~" || strings.HasPrefix(dir, "~/"):
		dir = filepath.Join(user, dir[1:])
	case !strings.ContainsRune(dir, filepath.Separator) && !strings.HasPrefix(dir, "."):
		dir = filepath.Join(user, ".claude-"+dir)
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		if spec == "" {
			return "", fmt.Errorf("config directory %s does not exist: pass --home <name|path>, or put a home = <name|path> line in overview's config file", dir)
		}
		return "", fmt.Errorf("config directory %s does not exist", dir)
	}
	return dir, nil
}

// OtherHomes lists the named config directories, ~/.claude-<name>, under
// user, the user's home directory. Someone who has them and left the home
// unset may be looking at the wrong fleet.
func OtherHomes(user string) []string {
	matches, _ := filepath.Glob(filepath.Join(user, ".claude-*"))
	var dirs []string
	for _, m := range matches {
		if info, err := os.Stat(m); err == nil && info.IsDir() {
			dirs = append(dirs, m)
		}
	}
	return dirs
}

// Name is the short name shown in the header: "work" for ~/.claude-work.
func (h Home) Name() string {
	return strings.TrimPrefix(filepath.Base(h.Dir), ".claude-")
}

func (h Home) dataDir() string      { return filepath.Join(h.Dir, "overview") }
func (h Home) sessionsDir() string  { return filepath.Join(h.dataDir(), "sessions") }
func (h Home) projectsFile() string { return filepath.Join(h.dataDir(), "projects") }

// ReviewsDir holds the review of each session that has one, a log named
// after the session.
func (h Home) ReviewsDir() string { return filepath.Join(h.dataDir(), "reviews") }

// ShortDir shortens a directory for display: relative to ~/code/projects when
// under it, otherwise relative to user, the home directory. With no user
// it is dir as it is.
func ShortDir(dir, user string) string {
	if user == "" {
		return dir
	}
	for _, base := range []string{filepath.Join(user, "code", "projects"), user} {
		if rel, err := filepath.Rel(base, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			if base == user {
				return "~/" + rel
			}
			return rel
		}
	}
	return dir
}
