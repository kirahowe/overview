// Command overview shows the Claude Code sessions running under one config
// directory.
package main

import (
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"overview/internal/config"
	"overview/internal/diffview"
	"overview/internal/fleet"
	"overview/internal/review"
	"overview/internal/tmux"
	"overview/internal/tui"
)

// version is the release, which a release build sets with
// -ldflags "-X main.version=<version>".
var version = "dev"

const usage = `overview: watch the Claude Code sessions of one config directory

  overview [flags]            open the live view in overview's tmux, starting
                              it if need be
  overview sessions [flags]   print the sessions once and exit
  overview hook               record a Claude Code hook event (reads stdin)
  overview view --socket-path <path> --session <name> --cwd <dir> [flags]
                              the list itself, which overview starts in its
                              tmux with every setting as a flag (internal)
  overview stage              the pane the view draws details into (internal)
  overview themes [name]      list the themes, or print one as a file to edit
  overview version            print overview's version
  overview review notes|reply|addressed --store <file> ...
                              read and answer the notes of a review (for
                              the agent; see overview review help)
  overview review view --store <file> --dir <dir> [flags]
                              the review itself, which the view starts in
                              a pane above a session (internal)

Flags:
  --home <name|path>   Claude Code config directory; "work" means
                       ~/.claude-work. Defaults to the config file's home
                       line, then ~/.claude.
  --theme <name|path>  colours for the live view. Defaults to the config
                       file's theme line, then one-dark.
  --claude <path>      the claude to run. Defaults to the config file's
                       claude line, then claude on PATH.
  --issues <path>      the issues CLI, which adds each project's issues to
                       the view. Defaults to the config file's issues line,
                       then issues on PATH; without one the view is as before.
  --socket <name>      the name of overview's tmux socket. Defaults to the
                       config file's socket line, then overview.
  --config <dir>       overview's own directory, holding the config file,
                       themes and tmux.conf (default ~/.config/overview)

The config file is <config dir>/config, with key = value lines for home,
theme, socket, claude and issues. A flag wins over the file.
`

func main() {
	c, err := parseCLI(os.Args[1:])
	if isHelp(err) {
		fmt.Fprint(os.Stderr, usage)
		return
	} else if err != nil {
		fmt.Fprintf(os.Stderr, "overview: %v\n\n%s", err, usage)
		os.Exit(2)
	}
	cmd, rest, flags := c.cmd, c.rest, c.flags
	switch cmd {
	case "hook":
		fleet.Hook(os.Stdin)
		return
	case "version":
		fmt.Println("overview", version)
		return
	case "stage":
		tui.Stage()
		return
	case "agents":
		// The agents' pane's program, started by the view with the socket
		// it listens on.
		if len(rest) != 1 {
			fail(errors.New("agents is started by the view, with the socket it listens on"))
		}
		if err := tui.Relay(rest[0]); err != nil {
			fail(err)
		}
		return
	case "review":
		if err := reviewCmd(rest); err != nil {
			fail(err)
		}
		return
	}
	socketPath, session, viewCwd := &c.socketPath, &c.session, &c.cwd
	configDir := &c.configDir

	// The one place the user's home directory and the working directory
	// are looked up.
	user, err := os.UserHomeDir()
	if err != nil {
		fail(err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	var cfg config.Config
	if cmd == "view" {
		// The view reads no file: its command line has every setting,
		// resolved by the launch that started it.
		cfg = config.Config{Dir: *configDir, User: user, Values: flags}
	} else if cfg, err = config.Load(*configDir, flags, user, cwd); err != nil {
		fail(err)
	} else if cfg, err = cfg.FindClaude(exec.LookPath).FindIssues(exec.LookPath); err != nil {
		fail(err)
	}
	if cmd == "themes" {
		if err := themes(cfg, rest); err != nil {
			fail(err)
		}
		return
	}

	home, err := resolveHome(cfg)
	if err != nil {
		fail(err)
	}
	switch cmd {
	case "":
		// The view gets every setting as a flag, resolved, so it runs with
		// exactly what this launch settled on.
		view := []string{"--config", cfg.Dir, "--home", home.Dir, "--theme", cfg.Theme,
			"--claude", cfg.Claude, "--issues", cfg.Issues}
		if _, err = tui.LoadTheme(cfg.Theme, cfg.Dir); err == nil {
			err = tui.Launch(home, cfg.Socket, cfg.Dir, view, cwd)
		}
	case "view":
		var theme tui.Theme
		if theme, err = tui.LoadTheme(cfg.Theme, cfg.Dir); err == nil {
			err = tui.Run(tui.View{Home: home, Theme: theme,
				Socket: *socketPath, Session: *session, User: user, Cwd: *viewCwd, ThemeArg: cfg.Theme, ConfigDir: cfg.Dir, Issues: cfg.Issues})
		}
	case "sessions":
		err = printSessions(home, cfg.User)
	default:
		// parseCLI admits only the commands above.
		err = fmt.Errorf("unhandled command %q", cmd)
	}
	if err != nil {
		fail(err)
	}
}

// resolveHome finds the config directory cfg names and gives it the claude
// to run with.
func resolveHome(cfg config.Config) (fleet.Home, error) {
	dir, err := fleet.ResolveHome(cfg.Home, cfg.User)
	if err != nil {
		return fleet.Home{}, err
	}
	if others := fleet.OtherHomes(cfg.User); cfg.Home == "" && len(others) > 0 {
		fmt.Fprintf(os.Stderr, "overview: watching %s, since no home was given. To watch %s instead, pass --home or set home in the config file.\n",
			fleet.ShortDir(dir, cfg.User), strings.Join(shortDirs(others, cfg.User), " or "))
	}
	return fleet.Home{Dir: dir, Claude: cfg.Claude, User: cfg.User}, nil
}

func shortDirs(dirs []string, user string) []string {
	short := make([]string, len(dirs))
	for i, d := range dirs {
		short[i] = fleet.ShortDir(d, user)
	}
	return short
}

// themes lists the themes, marking the one in use, or prints the named one
// in full.
func themes(cfg config.Config, rest []string) error {
	dir := cfg.Dir
	if len(rest) > 0 {
		t, err := tui.LoadTheme(rest[0], dir)
		if err != nil {
			return err
		}
		fmt.Print(t.Format())
		return nil
	}
	current := cfg.Theme
	for _, t := range tui.Themes(dir) {
		mark, where := " ", "built in"
		if t.Name == current {
			mark = "*"
		}
		if t.Path != "" {
			where = t.Path
		}
		fmt.Printf("%s %-12s %s\n", mark, t.Name, where)
	}
	fmt.Printf("\nYour themes go in %s.\n", filepath.Join(dir, "themes"))
	return nil
}

func printSessions(home fleet.Home, user string) error {
	rows, err := home.Rows(fleet.NewTranscripts())
	if err != nil {
		return err
	}
	for _, r := range rows {
		fmt.Printf("%-8s %-22s %-28s %6s  %s\n", r.State, r.Name, fleet.ShortDir(r.Cwd, user), tui.Ago(r.Since), tui.Subject(r))
	}
	return nil
}

// reviewCmd runs overview review: the viewer, given every setting as a
// flag by the view that starts it, or one of the agent's commands.
func reviewCmd(args []string) error {
	if len(args) == 0 || args[0] != "view" {
		return review.Command(args, os.Stdin, os.Stdout, time.Now, rand.Reader)
	}
	fs := flag.NewFlagSet("overview review view", flag.ExitOnError)
	store := fs.String("store", "", "")
	dir := fs.String("dir", "", "")
	started := fs.Int64("started", 0, "")
	transcript := fs.String("transcript", "", "")
	socket := fs.String("socket-path", "", "")
	target := fs.String("target", "", "")
	title := fs.String("title", "", "")
	theme := fs.String("theme", config.DefaultTheme, "")
	configDir := fs.String("config", "", "")
	fs.Parse(args[1:])
	if *store == "" || *dir == "" {
		return errors.New("overview review view needs --store and --dir")
	}
	th, err := tui.LoadTheme(*theme, *configDir)
	if err != nil {
		return err
	}
	exe, err := fleet.Executable()
	if err != nil {
		return err
	}
	cfg := diffview.Config{Store: *store, Dir: *dir, Transcript: *transcript, Target: *target, Title: *title,
		Exe: exe, Theme: th, Profile: lipgloss.ColorProfile()}
	if *started > 0 {
		cfg.Started = time.Unix(*started, 0)
	}
	if *socket == "" {
		return diffview.Run(cfg, nil)
	}
	srv := tmux.At(*socket, "")
	if self, ok, err := srv.Self(os.Getpid()); err == nil && ok {
		cfg.Self = self
	}
	return diffview.Run(cfg, srv)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "overview:", err)
	os.Exit(1)
}
