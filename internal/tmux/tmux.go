// Package tmux drives overview's own tmux server, which holds the view and
// every session started from it. Each method is one tmux command.
package tmux

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ListOption marks the pane the view runs in, so a relaunch can tell
// whether the view is still there.
const ListOption = "@overview-list"

// ProjectOption is the window option that names the project a window was
// started for, its root directory. Every pane in the window reads it.
const ProjectOption = "@overview-project"

// AttachOption is the pane option set on a pane that runs claude attach,
// holding the background session's ID. It is a pane option, not a window
// one, so a split beside the attach is not taken for it.
const AttachOption = "@overview-attach"

// HolderOption marks the pane the view draws a session's details into. A
// pane option, so the listing says which pane it is.
const HolderOption = "@overview-holder"

// ReviewOption is the pane option on a review of a session's changes,
// holding the session's ID.
const ReviewOption = "@overview-review"

// ViewOption is the pane option on the view's pane that says what it runs:
// its settings and the binary, so a relaunch can tell a view that is out
// of date.
const ViewOption = "@overview-view"

// TitleOption is the pane option holding the name set into the rule along
// a pane's top, and NoteOption the one holding what follows the name
// there, tmux styles and all. Frame says how they are drawn.
const (
	TitleOption = "@overview-title"
	NoteOption  = "@overview-note"
)

// AgentsOption marks the pane under the list that shows the agents. The
// view draws it and takes its keys, through the program that runs there.
const AgentsOption = "@overview-agents"

// PanelsTable is the key table of the panels mode: while a client is in
// it, its keys move the focus between panes and do not reach the program
// in the focused pane. BindPanels sets it up.
const PanelsTable = "overview-panels"

// paneFormat is how Panes asks for each pane: one tab-separated line each.
// The path comes last, so a tab in it cannot shift the other fields.
const paneFormat = "#{pane_id}\t#{pane_tty}\t#{session_name}\t#{window_id}\t#{pane_width}\t#{pane_height}\t#{window_width}\t#{" + ListOption + "}" +
	"\t#{pane_current_command}\t#{" + ProjectOption + "}\t#{" + AttachOption + "}\t#{" + HolderOption + "}\t#{" + ViewOption + "}" +
	"\t#{" + ReviewOption + "}\t#{window_zoomed_flag}\t#{pane_left}\t#{pane_top}\t#{pane_active}" +
	"\t#{pane-border-status}\t#{pane_dead}\t#{" + AgentsOption + "}\t#{window_height}\t#{window_active}\t#{pane_current_path}"

// clientFormat is how Panes asks for each client: its session, key table
// and when it was last used, after a word that no pane line starts with.
const clientFormat = "client\t#{client_session}\t#{client_key_table}\t#{client_activity}"

// paneFields is how many fields a line of paneFormat has, the path's last.
const paneFields = 24

// Pane is one tmux pane.
type Pane struct {
	ID      string // "%3", kept while the pane lives, wherever it moves
	TTY     string // as ps names it: "ttys012" on macOS, "pts/3" on Linux
	Session string
	Window  string // "@2"
	W, H    int
	WinW    int    // the width of the pane's window
	WinH    int    // and its height
	List    bool   // the view runs here
	Command string // what runs in the foreground: "zsh", "node"
	Path    string // the foreground process's directory
	Project string // the window's ProjectOption, "" when unset
	Attach  string // the pane's AttachOption, "" when unset
	Holder  bool   // the pane's HolderOption is set
	View    string // the pane's ViewOption, "" when unset
	Review  string // the pane's ReviewOption, "" when unset
	Zoomed  bool   // one pane of the window fills it, as Zoom does
	X, Y    int    // where the pane is in its window, its top-left cell
	Active  bool   // the pane is its window's active one
	Framed  bool   // the window draws a rule along the top of each pane
	Panels  bool   // a client of the pane's session is in the panels mode
	Dead    bool   // its program has exited, and HoldExits keeps it open
	Agents  bool   // the pane under the list that shows the agents
	Current bool   // its window is the one its session shows
}

// Server is overview's tmux server. run runs one tmux command and returns
// its output, and feed does the same with stdin as the command's input.
// With an error, the output is what tmux had printed before it failed.
type Server struct {
	run    func(args ...string) (string, error)
	feed   func(stdin string, args ...string) (string, error)
	socket string
}

// Socket is the path of the socket the server listens on.
func (s Server) Socket() string { return s.socket }

// At returns the server listening on the socket at path. conf is read only
// by the call that starts the server; "" leaves tmux to its defaults.
func At(path, conf string) Server {
	base := []string{"-S", path}
	if conf != "" {
		base = append(base, "-f", conf)
	}
	return Server{socket: path, run: runner(base), feed: feeder(base)}
}

// Named returns the server on the socket that tmux -L name would use, found
// once and then addressed by its path.
func Named(name, conf string) (Server, error) {
	path, err := SocketPath(name)
	if err != nil {
		return Server{}, err
	}
	return At(path, conf), nil
}

// SocketPath asks tmux where the socket that -L name uses lives. With no
// server running, start-server makes one only for the length of the call,
// since a server with no sessions exits, and -f /dev/null keeps that one
// from reading any settings.
func SocketPath(name string) (string, error) {
	out, err := runner([]string{"-L", name, "-f", "/dev/null"})("start-server", ";", "display-message", "-p", "#{socket_path}")
	if err != nil {
		return "", err
	}
	path := strings.TrimSpace(out)
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("tmux gave %q as the path of socket %s", out, name)
	}
	return path, nil
}

func runner(base []string) func(args ...string) (string, error) {
	feed := feeder(base)
	return func(args ...string) (string, error) { return feed("", args...) }
}

// UTF8 is the flag that puts a tmux client in UTF-8 mode, whatever the
// locale says. Out of it, as with no LANG set on a fresh Linux machine,
// tmux prints a tab in a format as _, which breaks every parse here, and
// an attached client draws the view's rules as _ too.
const UTF8 = "-u"

func feeder(base []string) func(stdin string, args ...string) (string, error) {
	return func(stdin string, args ...string) (string, error) {
		cmd := exec.Command("tmux", append(append([]string{UTF8}, base...), args...)...)
		cmd.Stdin = strings.NewReader(stdin)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return string(out), fmt.Errorf("tmux %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
		}
		return string(out), nil
	}
}

// ParsePanes reads list-panes output in paneFormat. Malformed lines are
// skipped, and so is a pane with no tty: an empty pane, which runs
// nothing, as Move makes for the length of a move.
func ParsePanes(out string) []Pane {
	var panes []Pane
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", paneFields)
		if len(f) != paneFields || !strings.HasPrefix(f[0], "%") || f[1] == "" {
			continue
		}
		w, err1 := strconv.Atoi(f[4])
		h, err2 := strconv.Atoi(f[5])
		ww, err3 := strconv.Atoi(f[6])
		x, err4 := strconv.Atoi(f[15])
		y, err5 := strconv.Atoi(f[16])
		wh, err6 := strconv.Atoi(f[21])
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil || err6 != nil {
			continue
		}
		panes = append(panes, Pane{
			ID: f[0], TTY: strings.TrimPrefix(f[1], "/dev/"), Session: f[2], Window: f[3],
			W: w, H: h, WinW: ww, WinH: wh, List: f[7] == "1",
			Command: f[8], Project: f[9], Attach: f[10], Holder: f[11] == "1", View: f[12], Review: f[13], Zoomed: f[14] == "1",
			X: x, Y: y, Active: f[17] == "1", Framed: f[18] == "top", Dead: f[19] == "1", Agents: f[20] == "1", Current: f[22] == "1", Path: f[23],
		})
	}
	return panes
}

// PaneOf finds the pane whose process is pid in list-panes output in
// pidFormat. A process that tmux started directly, from an argument list
// rather than a shell command, is its pane's process.
func PaneOf(out string, pid int) (string, bool) {
	want := strconv.Itoa(pid)
	for _, line := range strings.Split(out, "\n") {
		id, p, ok := strings.Cut(line, "\t")
		if ok && p == want && strings.HasPrefix(id, "%") {
			return id, true
		}
	}
	return "", false
}

// pidFormat is how Self asks for each pane's process.
const pidFormat = "#{pane_id}\t#{pane_pid}"

// Self is the pane that pid, the caller's own process, runs as. ok is false
// when it runs in no pane on this server.
func (s Server) Self(pid int) (id string, ok bool, err error) {
	out, err := s.run("list-panes", "-a", "-F", pidFormat)
	if err != nil {
		return "", false, err
	}
	id, ok = PaneOf(out, pid)
	return id, ok, nil
}

// Panes lists every pane on the server. No server means no panes.
func (s Server) Panes() ([]Pane, error) {
	out, err := s.run("list-panes", "-a", "-F", paneFormat, ";", "list-clients", "-F", clientFormat)
	if err != nil {
		if noServer(err) {
			return nil, nil
		}
		return nil, err
	}
	panes := ParsePanes(out)
	in := panelsSessions(out)
	for i := range panes {
		panes[i].Panels = in[panes[i].Session]
	}
	return panes, nil
}

// panelsSessions reads the client lines of Panes' output, and names the
// sessions whose most recently used client is in the panels mode. That
// is the client the user is at: another left in the mode in a terminal
// elsewhere does not count.
func panelsSessions(out string) map[string]bool {
	type last struct {
		at    int64
		table string
	}
	latest := map[string]last{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 || f[0] != "client" {
			continue
		}
		at, _ := strconv.ParseInt(f[3], 10, 64)
		if l, ok := latest[f[1]]; !ok || at >= l.at {
			latest[f[1]] = last{at, f[2]}
		}
	}
	in := map[string]bool{}
	for session, l := range latest {
		in[session] = l.table == PanelsTable
	}
	return in
}

func noServer(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "no server running") || strings.Contains(msg, "error connecting")
}

// Spawn runs command in a new window of session, which it creates when
// missing, and leaves the window in the background. dir may be "". With no
// command the window runs tmux's default shell. The pane returned knows its
// ID, tty, session and window.
func (s Server) Spawn(session, dir string, env []string, command ...string) (Pane, error) {
	var args []string
	if _, err := s.run("has-session", "-t", "="+session); err == nil {
		args = []string{"new-window", "-d", "-t", "=" + session + ":"}
	} else {
		args = []string{"new-session", "-d", "-s", session}
	}
	return s.create(args, dir, env, command)
}

// Open runs command in a new window of session and makes it the session's
// current window.
func (s Server) Open(session string, env []string, command ...string) (Pane, error) {
	return s.create([]string{"new-window", "-t", "=" + session + ":"}, "", env, command)
}

func (s Server) create(args []string, dir string, env, command []string) (Pane, error) {
	if dir != "" {
		args = append(args, "-c", dir)
	}
	for _, e := range env {
		args = append(args, "-e", e)
	}
	args = append(args, "-P", "-F", "#{pane_id}\t#{pane_tty}\t#{session_name}\t#{window_id}")
	out, err := s.run(append(args, argv(command)...)...)
	if err != nil {
		return Pane{}, err
	}
	f := strings.Split(strings.TrimSpace(out), "\t")
	if len(f) != 4 || !strings.HasPrefix(f[0], "%") {
		return Pane{}, fmt.Errorf("tmux %s: unexpected output %q", args[0], out)
	}
	return Pane{ID: f[0], TTY: strings.TrimPrefix(f[1], "/dev/"), Session: f[2], Window: f[3], Path: dir}, nil
}

// Split runs command in a new pane above target, size tall ("40%" or a
// number of lines), in dir, and focuses it. The pane returned knows its
// ID, tty, session and window.
func (s Server) Split(target, dir, size string, env []string, command ...string) (Pane, error) {
	return s.create([]string{"split-window", "-v", "-b", "-l", size, "-t", target}, dir, env, command)
}

// Under runs command in a new pane under list, lines tall, marks it as
// the agents' pane and leaves the keyboard where it is. The pane closes
// when its program exits, as the list's does: see HoldExits. The pane
// returned knows its ID, tty, session and window, and that it is the
// agents'. One that cannot be marked is closed again.
func (s Server) Under(list string, lines int, command ...string) (Pane, error) {
	p, err := s.create([]string{"split-window", "-v", "-d", "-l", strconv.Itoa(lines), "-t", list}, "", nil, command)
	if err != nil {
		return Pane{}, err
	}
	p.Agents = true
	if _, err = s.run("set-option", "-p", "-t", p.ID, AgentsOption, "1", ";",
		"set-option", "-p", "-t", p.ID, "remain-on-exit", "off"); err != nil {
		// Unmarked, no listing would know it from a terminal, so it goes.
		return Pane{}, errors.Join(err, s.KillPane(p.ID))
	}
	return p, nil
}

// Resize makes pane size tall, as Split takes it.
func (s Server) Resize(pane, size string) error {
	_, err := s.run("resize-pane", "-t", pane, "-y", size)
	return err
}

// SetWidth makes pane cols columns wide, taking the columns from or giving
// them to the panes beside it.
func (s Server) SetWidth(pane string, cols int) error {
	_, err := s.run("resize-pane", "-t", pane, "-x", strconv.Itoa(cols))
	return err
}

// Zoom toggles whether pane fills its window. The listing's Zoomed says
// whether a window is zoomed now.
func (s Server) Zoom(pane string) error {
	_, err := s.run("resize-pane", "-Z", "-t", pane)
	return err
}

// SetZoom zooms pane's window to pane when on, and ends the window's zoom
// when not, whatever it was before. tmux reads the window's zoom and acts
// on it in one command, so no listing taken in between can make it toggle
// the wrong way. A pane alone in its window cannot be zoomed, and then the
// window stays as it was. The zoomed pane draws its own frame, so the
// window's rules go while it is zoomed, as SetFrame has it, and come back
// with the zoom's end.
func (s Server) SetZoom(pane string, on bool) error {
	then, otherwise := "", "resize-pane -Z -t "+pane
	if !on {
		then, otherwise = otherwise, ""
	}
	_, err := s.run(append([]string{"if-shell", "-F", "-t", pane, "#{window_zoomed_flag}", then, otherwise, ";"}, frameArgs(pane, !on)...)...)
	return err
}

// SetFrame turns the rules along the tops of the panes of pane's window
// on or off.
func (s Server) SetFrame(pane string, on bool) error {
	_, err := s.run(frameArgs(pane, on)...)
	return err
}

func frameArgs(pane string, on bool) []string {
	status := "off"
	if on {
		status = "top"
	}
	return []string{"set-option", "-w", "-t", pane, "pane-border-status", status}
}

// Colours are the colours Frame draws the rules in, as tmux takes them:
// "#rrggbb" or "colour123". Block is the block of colour a pane's name is
// set on while the pane is not the active one, and OnBlock the name's
// colour there. OnAccent is the name's colour on the accent, which is the
// active pane's block.
type Colours struct{ Accent, Border, Muted, Block, OnBlock, OnAccent string }

// FrameFormat is what Frame sets pane-border-format to. The pane's name,
// which is its TitleOption, or what runs in it while it has none, is set
// bold on a block of colour, so a rule reads as a heading among the lines
// around it: the accent for the active pane, and Colours.Block for the
// others. The pane's NoteOption follows it. While a client is in the
// panels mode, the active pane's rule then says that enter acts there.
// tmux draws the rest of the rule itself, in the border style.
const FrameFormat = "#{?pane_active,#[fg=#{@overview-on-accent} bg=#{@overview-accent} bold],#[fg=#{@overview-on-block} bg=#{@overview-block} bold]} " +
	"#{?#{" + TitleOption + "},#{" + TitleOption + "},#{pane_current_command}} #[default]" +
	"#{?#{" + NoteOption + "},#{" + NoteOption + "},}" +
	"#{?" + inPanels + ",#[fg=#{@overview-muted}] · enter to act,}" +
	"#{?#{||:#{" + NoteOption + "}," + inPanels + "}, ,}"

// inPanels is the format that says whether a pane is the active one of a
// client in the panels mode.
const inPanels = "#{&&:#{pane_active},#{==:#{client_key_table}," + PanelsTable + "}}"

// Frame gives every pane on the server a rule along its top, the pane's
// name set into it on a block of colour, and single lines between panes. tmux lights the
// active pane's whole border in the accent colour, and the others' in the
// border colour: the indicators are off, since they would light only half
// of the border between two panes. The colours are the session's, so views
// of two config directories on one server can each draw in their own
// theme.
func (s Server) Frame(session string, c Colours) error {
	var args []string
	for _, o := range [][2]string{{"@overview-accent", c.Accent}, {"@overview-border", c.Border}, {"@overview-muted", c.Muted},
		{"@overview-block", c.Block}, {"@overview-on-block", c.OnBlock}, {"@overview-on-accent", c.OnAccent}} {
		args = append(args, "set-option", "-t", "="+session+":", o[0], o[1], ";")
	}
	for _, o := range [][2]string{
		{"pane-border-status", "top"}, {"pane-border-lines", "single"}, {"pane-border-format", FrameFormat},
		{"pane-border-style", "fg=#{@overview-border}"}, {"pane-active-border-style", "fg=#{@overview-accent}"},
		{"pane-border-indicators", "off"},
	} {
		args = append(args, "set-option", "-g", "-w", o[0], o[1], ";")
	}
	_, err := s.run(args[:len(args)-1]...)
	return err
}

// BindPanels binds the keys of the panels mode, in the table PanelsTable.
// A client enters it with EnterPanels. In it, h j k l and the arrows move
// the focus to the pane that way and stay in the mode, since a key of a
// table that is not the root leaves it once it has run. enter and esc
// leave the mode, and the keys then reach the focused pane. ctrl+[ goes to
// the list, the top-left pane, and leaves it. A key the table does not
// bind leaves the mode and tmux looks it up in the root table, so the
// mouse and the prefix still work, and a key bound nowhere is dropped.
func (s Server) BindPanels() error {
	var args []string
	bind := func(key string, cmds ...string) {
		args = append(args, "bind-key", "-T", PanelsTable, key)
		for i, c := range cmds {
			if i > 0 {
				args = append(args, `\;`) // inside the binding, not between commands
			}
			args = append(args, strings.Fields(c)...)
		}
		args = append(args, ";")
	}
	for _, m := range [][2]string{{"h", "-L"}, {"j", "-D"}, {"k", "-U"}, {"l", "-R"}, {"Left", "-L"}, {"Down", "-D"}, {"Up", "-U"}, {"Right", "-R"}} {
		bind(m[0], "select-pane "+m[1], "switch-client -T "+PanelsTable)
	}
	bind("Enter", "switch-client -T root")
	bind("Escape", "switch-client -T root")
	bind("C-[", "select-pane -t {top-left}", "switch-client -T root")
	_, err := s.run(args[:len(args)-1]...)
	return err
}

// DiedHook is what HoldExits runs when a pane's program exits: it closes
// the pane, unless the pane shares its window with the list alone, which
// would then fill the window until the view moved it on. The agents' pane
// is part of the list's column, so it does not count as company: the
// format's first half writes an x for each pane of the window that is
// neither the list nor the agents', the dead one among them.
const DiedHook = `if-shell -F "#{||:#{!=:#{P:#{?#{||:#{` + ListOption + `},#{` + AgentsOption + `}},,x}},x},#{!:#{P:#{?#{` + ListOption + `},1,}}}}" kill-pane`

// HoldExits keeps a pane open, blank, once its program exits, and
// DiedHook closes it straight away unless it is the last pane beside the
// list. That one stays until the view has moved the list into another
// window, so the list keeps its width throughout. The list's own pane
// closes as before when the view ends.
func (s Server) HoldExits(list string) error {
	_, err := s.run("set-option", "-g", "-w", "remain-on-exit", "on", ";",
		"set-option", "-g", "-w", "remain-on-exit-format", "", ";",
		"set-option", "-p", "-t", list, "remain-on-exit", "off", ";",
		"set-hook", "-g", "pane-died", DiedHook)
	return err
}

// EnterPanels puts the client that typed last into the panels mode. With
// no client named, tmux takes the most recently active client of the
// caller's session. tmux redraws the rules for a key that changes the
// table, but not for this, so it redraws the client too.
func (s Server) EnterPanels() error {
	_, err := s.run("switch-client", "-T", PanelsTable, ";", "refresh-client")
	return err
}

// Copy puts text in a tmux buffer and on the clipboard of the terminal the
// user typed in last, which tmux reaches with an OSC 52 escape. That
// terminal may be on another machine, at the far end of an ssh.
func (s Server) Copy(text string) error {
	_, err := s.feed(text, "load-buffer", "-w", "-")
	return err
}

// CopyAll returns a copy that copies text with each of copies, of which
// there is at least one. Each may reach a clipboard the others do not,
// this machine's or that of a terminal on another, so it fails only when
// all of them do.
func CopyAll(copies ...func(text string) error) func(text string) error {
	return func(text string) error {
		var errs []error
		for _, c := range copies {
			if err := c(text); err != nil {
				errs = append(errs, err)
			}
		}
		if len(errs) < len(copies) {
			return nil
		}
		return errors.Join(errs...)
	}
}

// LatestClient is the process id of the client the user typed in last,
// and 0 when none is attached.
func (s Server) LatestClient() (int, error) {
	out, err := s.run("list-clients", "-F", "#{client_activity}\t#{client_pid}")
	if err != nil {
		return 0, err
	}
	return latestClient(out), nil
}

// latestClient reads LatestClient's list-clients output, a line of
// activity and pid for each client. Malformed lines are skipped.
func latestClient(out string) int {
	pid, _ := strconv.Atoi(latest(out, func(f string) bool {
		p, err := strconv.Atoi(f)
		return err == nil && p > 0
	}))
	return pid
}

// latest reads list-clients output, a line of activity and one other
// field for each client, and gives that field for the client used last:
// of clients used in the same second, the last listed. Lines that are
// malformed, or whose field is not valid, are skipped.
func latest(out string, valid func(string) bool) string {
	var at int64
	field := ""
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 2 {
			continue
		}
		a, err := strconv.ParseInt(f[0], 10, 64)
		if err != nil || !valid(f[1]) {
			continue
		}
		if field == "" || a >= at {
			at, field = a, f[1]
		}
	}
	return field
}

// typing is the name of the client the user typed in last of those that
// show pane's session, and "" when none does.
func (s Server) typing(pane string) string {
	out, err := s.run("list-clients", "-t", pane, "-F", "#{client_activity}\t#{client_name}")
	if err != nil {
		return ""
	}
	return latest(out, func(f string) bool { return f != "" })
}

// show is the command that makes pane's window the one its session shows,
// through client when there is one. tmux sizes a window as it is shown,
// to the client that last typed in that window, which for one not shown
// since another client was used is that other client. A client that
// switches to the window is its latest at once, so the window keeps the
// size of the one it replaces, which FitWindow gave it.
func show(pane, client string) []string {
	if client == "" {
		return []string{"select-window", "-t", pane}
	}
	return []string{"switch-client", "-c", client, "-t", pane}
}

// PaneSet is a pane option to set: its pane, name and value.
type PaneSet struct{ Pane, Name, Value string }

// SetPaneOptions sets several pane options in one tmux command, in order.
// tmux stops at the first that fails, as it does when a pane has gone.
func (s Server) SetPaneOptions(sets []PaneSet) error {
	if len(sets) == 0 {
		return nil
	}
	var args []string
	for _, ps := range sets {
		args = append(args, "set-option", "-p", "-t", ps.Pane, ps.Name, ps.Value, ";")
	}
	_, err := s.run(args[:len(args)-1]...)
	return err
}

// Live takes pane out of copy mode, where a paste would not be
// bracketed and Enter would not reach the program, and returns what runs
// there in the foreground and the text it shows, without colours. One
// tmux call does it all, so the screen is the one the program draws.
func (s Server) Live(pane string) (command, screen string, err error) {
	out, err := s.run("copy-mode", "-q", "-t", pane, ";",
		"display-message", "-p", "-t", pane, "#{pane_current_command}", ";",
		"capture-pane", "-p", "-t", pane)
	if err != nil {
		return "", "", err
	}
	command, screen, _ = strings.Cut(out, "\n")
	return command, screen, nil
}

// Paste types text into pane as one bracketed paste, then presses Enter.
// The text goes through stdin, since tmux limits how long a command's
// arguments may be, into a buffer named buffer that the paste deletes.
// tmux runs the three commands in order, so nothing typed in between
// lands inside the message.
func (s Server) Paste(pane, buffer, text string) error {
	_, err := s.feed(text, "load-buffer", "-b", buffer, "-", ";",
		"paste-buffer", "-p", "-d", "-b", buffer, "-t", pane, ";",
		"send-keys", "-t", pane, "Enter")
	return err
}

// Carried is the pane that goes with the list when it moves: the agents'
// pane under it, Lines tall. Pane is "" when there is none. Focus says the
// keyboard is in that pane, and stays there.
type Carried struct {
	Pane  string
	Lines int
	Focus bool
}

// Move puts pane list in target's window as a full-height column on the
// left, size wide, and makes that window current and list its active pane.
// The pane it carries goes too, into the foot of that column, and is the
// active pane instead when it has the keyboard. A window that they leave
// empty closes.
//
// With a pane to carry, the two change places with empty panes. Joined in
// one after the other, each would pass through a size it does not keep:
// the list fills the new column until the other pane is under it, and
// that pane fills the old column once the list has left. tmux tells a
// program about a size that came and went, so that it draws again, and
// both would draw for a pane as tall as the window, into one that is not.
// So the column is first made in target's window out of two empty panes,
// which run nothing, and each of the two is then swapped into the cell of
// the size it is to have. Between windows of one size neither hears of a
// resize. The pane with the keyboard is told it went and came back, since
// tmux says so of any active pane that changes window, and no other pane
// is told anything. tmux runs the swaps as one command, which also closes
// the empty panes, so no client draws a window with them in it.
//
// The window is shown through the client typed in last, as show says.
func (s Server) Move(list, target, size string, with Carried) error {
	client := s.typing(target)
	if with.Pane == "" {
		args := []string{"join-pane", "-d", "-h", "-b", "-f", "-l", size, "-s", list, "-t", target, ";",
			"select-pane", "-t", list, ";"}
		_, err := s.run(append(args, show(list, client)...)...)
		return err
	}
	// The second split names no pane: a command that follows one which
	// made a pane, and took the focus there, acts on that pane.
	out, err := s.run("split-window", "-h", "-b", "-f", "-l", size, "-t", target, "-P", "-F", "#{pane_id}", "", ";",
		"split-window", "-d", "-v", "-l", strconv.Itoa(with.Lines), "-P", "-F", "#{pane_id}", "")
	cells := slices.DeleteFunc(strings.Fields(out), func(id string) bool { return !strings.HasPrefix(id, "%") })
	if err == nil && len(cells) != 2 {
		err = fmt.Errorf("tmux split-window: unexpected output %q", out)
	}
	if err == nil {
		active := list
		if with.Focus {
			active = with.Pane
		}
		args := []string{"swap-pane", "-d", "-s", with.Pane, "-t", cells[1], ";",
			"swap-pane", "-d", "-s", list, "-t", cells[0], ";",
			"select-pane", "-t", active, ";"}
		args = append(args, show(active, client)...)
		_, err = s.run(append(args, ";", "kill-pane", "-t", cells[0], ";", "kill-pane", "-t", cells[1])...)
	}
	if err != nil {
		// tmux stops at the first command that fails, so an empty pane
		// may be left wherever it was by then.
		for _, id := range cells {
			s.KillPane(id) //nolint:errcheck
		}
	}
	return err
}

// Follow puts pane list in target's window as Move does, for a window that
// a client shows already, having gone there by a key of tmux's own. The
// list and the pane it carries take their column there and nothing else
// changes: the window's active pane keeps the keyboard, and no window is
// selected, so a client that has since gone on is not brought back.
//
// Neither empty pane takes the focus, which would take the keyboard from
// the program the user is typing in for the length of the move. A split
// that does not take the focus is not what the next command acts on, so
// the second split names the first's pane and is a command of its own.
// The window is on show, and its empty panes with it, for as long as the
// three commands take.
func (s Server) Follow(list, target, size string, with Carried) error {
	if with.Pane == "" {
		_, err := s.run("join-pane", "-d", "-h", "-b", "-f", "-l", size, "-s", list, "-t", target)
		return err
	}
	var cells []string
	split := func(args ...string) error {
		out, err := s.run(append(args, "-P", "-F", "#{pane_id}", "")...)
		id := strings.TrimSpace(out)
		if err == nil && !strings.HasPrefix(id, "%") {
			err = fmt.Errorf("tmux split-window: unexpected output %q", out)
		}
		if err == nil {
			cells = append(cells, id)
		}
		return err
	}
	err := split("split-window", "-d", "-h", "-b", "-f", "-l", size, "-t", target)
	if err == nil {
		err = split("split-window", "-d", "-v", "-l", strconv.Itoa(with.Lines), "-t", cells[0])
	}
	if err == nil {
		_, err = s.run("swap-pane", "-d", "-s", with.Pane, "-t", cells[1], ";",
			"swap-pane", "-d", "-s", list, "-t", cells[0], ";",
			"kill-pane", "-t", cells[0], ";", "kill-pane", "-t", cells[1])
	}
	if err != nil {
		// As in Move, an empty pane may be left wherever it was by then.
		for _, id := range cells {
			s.KillPane(id) //nolint:errcheck
		}
	}
	return err
}

// FitWindow gives pane's window the size of the window its session shows,
// now. tmux sizes a window only while a client shows it: it leaves each of
// the others at the size it had when last shown, and resizes it once it
// is shown again. A window that the list has moved into is then resized
// with the list's column in it, which takes its share of the change, and
// every program in the window draws again. That happens when the terminal
// changed size, and on every move while two clients of different sizes
// are attached, the one on another machine over ssh and the one left
// open here: each window keeps the size of the client that last showed
// it. Sized first, the window has nothing left to change when it is
// shown.
//
// The window shown has the size of the client that typed last, which is
// the one moving the list. resize-window holds the size by hand from then
// on, so the hold comes off again and the window goes on following the
// clients. A window whose size is held by hand is left as it is.
func (s Server) FitWindow(pane string) error {
	out, err := s.run("display-message", "-p", "-t", pane,
		"#{window-size} #{W:#{?window_active,#{window_width} #{window_height},}}")
	if err != nil {
		return err
	}
	f := strings.Fields(out)
	if len(f) != 3 {
		return fmt.Errorf("tmux display-message: unexpected output %q", out)
	}
	if f[0] == "manual" {
		return nil
	}
	_, err = s.run("resize-window", "-t", pane, "-x", f[1], "-y", f[2], ";",
		"set-option", "-w", "-u", "-t", pane, "window-size")
	return err
}

// Layout reads a window's layout, as select-layout takes it.
func (s Server) Layout(window string) (string, error) {
	out, err := s.run("display-message", "-p", "-t", window, "#{window_layout}")
	return strings.TrimSpace(out), err
}

// SetLayout gives a window a layout that Layout read.
func (s Server) SetLayout(window, layout string) error {
	_, err := s.run("select-layout", "-t", window, layout)
	return err
}

// Select focuses a pane.
func (s Server) Select(pane string) error {
	_, err := s.run("select-pane", "-t", pane)
	return err
}

// SelectBeside focuses the pane to the right of pane. Of several there,
// tmux picks the one used most recently.
func (s Server) SelectBeside(pane string) error {
	_, err := s.run("select-pane", "-R", "-t", pane)
	return err
}

// KillPane closes a pane and ends what runs in it.
func (s Server) KillPane(pane string) error {
	_, err := s.run("kill-pane", "-t", pane)
	return err
}

// KillWindow closes a window and ends everything that runs in it.
func (s Server) KillWindow(window string) error {
	_, err := s.run("kill-window", "-t", window)
	return err
}

// UnsetGlobalEnv removes name from the server's global environment, which
// the server copied from whatever process started it and every new pane
// inherits.
func (s Server) UnsetGlobalEnv(name string) error {
	_, err := s.run("set-environment", "-g", "-u", name)
	return err
}

// Detach detaches the client the calling pane is shown in.
func (s Server) Detach() error {
	_, err := s.run("detach-client")
	return err
}

// SetWindowOption sets an option on target's window. target may name the
// window or any pane in it.
func (s Server) SetWindowOption(target, name, value string) error {
	_, err := s.run("set-option", "-w", "-t", target, name, value)
	return err
}

// SetPaneOption sets a pane option.
func (s Server) SetPaneOption(pane, name, value string) error {
	_, err := s.run("set-option", "-p", "-t", pane, name, value)
	return err
}

// Respawn kills what runs in pane and runs command there instead. The pane
// keeps its place, size and options.
func (s Server) Respawn(pane string, env []string, command ...string) error {
	args := []string{"respawn-pane", "-k", "-t", pane}
	for _, e := range env {
		args = append(args, "-e", e)
	}
	_, err := s.run(append(args, argv(command)...)...)
	return err
}

// argv is command as tmux runs it with nothing parsing it: tmux hands a
// lone argument to the shell as a command line, so one goes to sh as $0
// of a script that only execs it, in place and unsplit. With no command,
// tmux runs its default shell.
func argv(command []string) []string {
	if len(command) == 1 {
		return []string{"/bin/sh", "-c", `exec "$0"`, command[0]}
	}
	return command
}

// Focused says whether pane has the keyboard: it is the active pane of its
// session's current window, and a client is attached to the session. A
// pane learns this from no focus event when it turns focus reporting on,
// so the view asks once as it starts.
func (s Server) Focused(pane string) (bool, error) {
	out, err := s.run("display-message", "-p", "-t", pane, "#{pane_active}#{window_active}#{?session_attached,1,0}")
	return strings.TrimSpace(out) == "111", err
}

// MarkList marks pane as the one the view runs in.
func (s Server) MarkList(pane string) error {
	_, err := s.run("set-option", "-p", "-t", pane, ListOption, "1")
	return err
}
