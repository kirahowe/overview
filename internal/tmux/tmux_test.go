package tmux

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"overview/internal/tmuxtest"
)

// A session is in the panels mode when the client last used on it is:
// another left in the mode in a terminal elsewhere does not count.
func TestPanelsSessionsFollowsTheLatestClient(t *testing.T) {
	out := "%0\tttys1\tov\n" +
		"client\tov\troot\t200\n" +
		"client\tov\toverview-panels\t100\n" +
		"client\tother\toverview-panels\t50\n" +
		"client\tthird\troot\t70\n" +
		"client\tbroken\n"
	got := panelsSessions(out)
	want := map[string]bool{"ov": false, "other": true, "third": false}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestParsePanes(t *testing.T) {
	out := "%0\t/dev/ttys004\toverview-work\t@0\t60\t40\t200\t1\toverview\t\t\t\t\"--theme\" \"x\"\t\t1\t0\t1\t1\ttop\t\t\t50\t1\t/w\n" +
		"%3\t/dev/ttys009\toverview-other\t@2\t80\t24\t80\t\tnode\t/w/app\tbg1\t1\t\tsid-1\t\t61\t0\t0\toff\t1\t1\t24\t0\t/w/app/odd\tdir\n" +
		"garbage\n" +
		"%4\t/dev/ttys010\ts\t@3\twide\t24\t80\t\tzsh\t\t\t\t\t\t\t0\t0\t0\ttop\t\t\t24\t1\t/\n" +
		"%6\t/dev/ttys010\ts\t@3\t1\t24\t80\t\tzsh\t\t\t\t\t\t\tleft\t0\t0\ttop\t\t\t24\t1\t/\n" +
		"%8\t/dev/ttys010\ts\t@3\t1\t24\t80\t\tzsh\t\t\t\t\t\t\t0\t0\t0\ttop\t\t\ttall\t1\t/\n" +
		"%5\t/dev/ttys011\ts\t@3\t1\t24\t\n" +
		// A line one field short, as the listing was before it said which
		// window its session shows.
		"%9\t/dev/ttys012\ts\t@3\t1\t24\t80\t\tzsh\t\t\t\t\t\t\t0\t0\t0\ttop\t\t\t24\t/\n" +
		// An empty pane, which runs nothing and so has no tty.
		"%7\t\ts\t@3\t60\t24\t80\t\t''\t\t\t\t\t\t\t0\t0\t0\ttop\t\t\t24\t1\t\n" +
		"\n"
	got := ParsePanes(out)
	want := []Pane{
		{ID: "%0", TTY: "ttys004", Session: "overview-work", Window: "@0", W: 60, H: 40, WinW: 200, WinH: 50, List: true, Command: "overview",
			View: `"--theme" "x"`, Zoomed: true, Y: 1, Active: true, Framed: true, Current: true, Path: "/w"},
		{ID: "%3", TTY: "ttys009", Session: "overview-other", Window: "@2", W: 80, H: 24, WinW: 80, WinH: 24,
			Command: "node", Project: "/w/app", Attach: "bg1", Holder: true, Review: "sid-1", X: 61, Dead: true, Agents: true, Path: "/w/app/odd\tdir"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestPropParsePanesReadsWhatTmuxWrites(t *testing.T) {
	name := rapid.StringMatching(`[a-z][a-z0-9_-]{0,12}`)
	rapid.Check(t, func(t *rapid.T) {
		panes := rapid.SliceOf(rapid.Custom(func(t *rapid.T) Pane {
			return Pane{
				ID:      fmt.Sprintf("%%%d", rapid.IntRange(0, 999).Draw(t, "id")),
				TTY:     fmt.Sprintf("ttys%03d", rapid.IntRange(0, 999).Draw(t, "tty")),
				Session: name.Draw(t, "session"),
				Window:  fmt.Sprintf("@%d", rapid.IntRange(0, 99).Draw(t, "win")),
				W:       rapid.IntRange(1, 500).Draw(t, "w"),
				H:       rapid.IntRange(1, 200).Draw(t, "h"),
				WinW:    rapid.IntRange(1, 500).Draw(t, "winw"),
				WinH:    rapid.IntRange(1, 200).Draw(t, "winh"),
				List:    rapid.Bool().Draw(t, "list"),
				Command: rapid.SampledFrom([]string{"", "zsh", "node", "claude", "-zsh"}).Draw(t, "cmd"),
				Project: rapid.SampledFrom([]string{"", "/w/app", "/w/a b"}).Draw(t, "project"),
				Attach:  rapid.SampledFrom([]string{"", "bg1"}).Draw(t, "attach"),
				Holder:  rapid.Bool().Draw(t, "holder"),
				View:    rapid.SampledFrom([]string{"", `"--theme" "a b"`}).Draw(t, "view"),
				Review:  rapid.SampledFrom([]string{"", "5f2c-1d"}).Draw(t, "review"),
				Zoomed:  rapid.Bool().Draw(t, "zoomed"),
				X:       rapid.IntRange(0, 500).Draw(t, "x"),
				Y:       rapid.IntRange(0, 200).Draw(t, "y"),
				Active:  rapid.Bool().Draw(t, "active"),
				Framed:  rapid.Bool().Draw(t, "framed"),
				Dead:    rapid.Bool().Draw(t, "dead"),
				Agents:  rapid.Bool().Draw(t, "agents"),
				Current: rapid.Bool().Draw(t, "current"),
				Path:    rapid.SampledFrom([]string{"", "/", "/w/app", "/w/a b", "/w/tab\there"}).Draw(t, "path"),
			}
		})).Draw(t, "panes")
		var b strings.Builder
		for _, p := range panes {
			flag := func(on bool) string {
				if on {
					return "1"
				}
				return ""
			}
			status := "off"
			if p.Framed {
				status = "top"
			}
			fmt.Fprintf(&b, "%s\t/dev/%s\t%s\t%s\t%d\t%d\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%d\t%s\t%s\t%s\t%s\t%d\t%s\t%s\n",
				p.ID, p.TTY, p.Session, p.Window, p.W, p.H, p.WinW, flag(p.List), p.Command, p.Project, p.Attach, flag(p.Holder), p.View, p.Review, flag(p.Zoomed),
				p.X, p.Y, flag(p.Active), status, flag(p.Dead), flag(p.Agents), p.WinH, flag(p.Current), p.Path)
		}
		if got := ParsePanes(b.String()); fmt.Sprint(got) != fmt.Sprint(panes) {
			t.Fatalf("got %+v\nwant %+v", got, panes)
		}
	})
}

// testServer is a real tmux server on a private socket, killed and its
// socket removed when the test ends.
func testServer(t *testing.T) Server {
	t.Helper()
	return At(tmuxtest.New(t, "").Path, "/dev/null")
}

func TestAgainstRealTmux(t *testing.T) {
	s := testServer(t)
	if panes, err := s.Panes(); err != nil || len(panes) != 0 {
		t.Fatalf("no server yet: panes %v err %v", panes, err)
	}
	list, err := s.Spawn("ov", "", []string{"X=1"}, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkList(list.ID); err != nil {
		t.Fatal(err)
	}
	a, err := s.Spawn("ov", "/", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	// b gets a split of its own, and the list moves in beside both.
	split, err := s.run("split-window", "-d", "-v", "-P", "-F", "#{pane_id}", "-t", b.ID, "sleep 300")
	if err != nil {
		t.Fatal(err)
	}
	split = strings.TrimSpace(split)
	if err := s.Move(list.ID, b.ID, "30", Carried{}); err != nil {
		t.Fatal(err)
	}
	panes, err := s.Panes()
	if err != nil {
		t.Fatal(err)
	}
	where := map[string]Pane{}
	for _, p := range panes {
		where[p.ID] = p
	}
	if !where[list.ID].List || where[a.ID].List {
		t.Fatalf("list mark: %+v", panes)
	}
	if where[b.ID].Window != where[list.ID].Window || where[split].Window != where[b.ID].Window || where[list.ID].W != 30 {
		t.Fatalf("the list should sit 30 wide beside b and its split: %+v", panes)
	}
	for _, p := range panes {
		if p.Session != "ov" {
			t.Fatalf("%s is still in %s", p.ID, p.Session)
		}
	}
	// Named as ps names it: ttys004 on macOS, pts/4 on Linux.
	if where[a.ID].TTY != a.TTY || a.TTY == "" || strings.HasPrefix(a.TTY, "/dev/") {
		t.Fatalf("tty %q, listed as %q", a.TTY, where[a.ID].TTY)
	}
	layout, err := s.Layout(where[b.ID].Window)
	if err != nil || !strings.Contains(layout, "[") {
		t.Fatalf("layout %q, err %v", layout, err)
	}
	if err := s.SetLayout(where[b.ID].Window, layout); err != nil {
		t.Fatal(err)
	}
	// Moving on to a closes nothing that is left in b's window.
	if err := s.Move(list.ID, a.ID, "30", Carried{}); err != nil {
		t.Fatal(err)
	}
	if panes, _ = s.Panes(); len(panes) != 4 {
		t.Fatalf("panes after the second move: %+v", panes)
	}
	view, err := s.Open("ov", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Select(view.ID); err != nil {
		t.Fatal(err)
	}
	if out, _ := s.run("display-message", "-p", "-t", "=ov:", "#{pane_id}"); strings.TrimSpace(out) != view.ID {
		t.Fatalf("the opened window is not current: %q", out)
	}
}

// Move puts the list in a full-height column on the left of the target's
// window, shows that window and focuses the list. The window the list
// leaves closes when it is empty, and otherwise keeps its panes, splits
// included, for when the list comes back.
func TestMoveTakesTheListAcrossWindows(t *testing.T) {
	s := testServer(t)
	run := func(args ...string) string {
		t.Helper()
		out, err := s.run(args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	list := run("new-session", "-d", "-s", "ov", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep 300")
	first := run("display-message", "-p", "-t", list, "#{window_id}")
	a, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	split := run("split-window", "-d", "-v", "-t", a.ID, "-P", "-F", "#{pane_id}", "sleep 300")
	deep := run("split-window", "-d", "-h", "-t", split, "-P", "-F", "#{pane_id}", "sleep 300")
	b, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	where := func() map[string]string {
		out := run("list-panes", "-s", "-t", "=ov", "-F", "#{pane_id} #{window_id} #{pane_left} #{pane_top} #{pane_width} #{pane_height} #{window_height} #{pane_active} #{window_active}")
		m := map[string]string{}
		for _, line := range strings.Split(out, "\n") {
			id, rest, _ := strings.Cut(line, " ")
			m[id] = rest
		}
		return m
	}
	// at checks the list sits left, full height and 40 wide, focused, in
	// the window shown, beside pane with.
	at := func(with string) {
		t.Helper()
		w := where()
		lf, wf := strings.Fields(w[list]), strings.Fields(w[with])
		if lf[0] != wf[0] || lf[1] != "0" || lf[2] != "0" || lf[3] != "40" || lf[4] != lf[5] || lf[6] != "1" || lf[7] != "1" {
			t.Fatalf("list %v beside %s %v", lf, with, wf)
		}
	}
	if err := s.Move(list, deep, "40", Carried{}); err != nil {
		t.Fatal(err)
	}
	at(a.ID)
	if wins := run("list-windows", "-a", "-F", "#{window_id}"); slices.Contains(strings.Fields(wins), first) {
		t.Fatalf("the empty window %s is still there: %s", first, wins)
	}
	win := strings.Fields(where()[a.ID])[0]
	if err := s.Move(list, b.ID, "40", Carried{}); err != nil {
		t.Fatal(err)
	}
	at(b.ID)
	for _, id := range []string{a.ID, split, deep} {
		if got := strings.Fields(where()[id])[0]; got != win {
			t.Fatalf("%s left its window for %s", id, got)
		}
	}
	if err := s.Move(list, split, "40", Carried{}); err != nil {
		t.Fatal(err)
	}
	at(deep)
	if n := len(where()); n != 5 {
		t.Fatalf("%d panes, want 5", n)
	}
}

// SocketPath finds the path -L would use without leaving a server behind,
// and the server At that path is the one -L name reaches.
func TestSocketPathIsTheNamedSocket(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	name := fmt.Sprintf("ovtest-path-%d", os.Getpid())
	path, err := SocketPath(name)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != name || !filepath.IsAbs(path) {
		t.Fatalf("path %q for %s", path, name)
	}
	s := At(path, "/dev/null")
	t.Cleanup(func() {
		s.run("kill-server") //nolint:errcheck
		// tmux leaves the socket file behind. The name is this test's own.
		if filepath.Base(path) == name {
			os.Remove(path)
		}
	})
	if panes, err := s.Panes(); err != nil || panes != nil {
		t.Fatalf("asking for the path left a server: %v, %v", panes, err)
	}
	p, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := SocketPath(name); err != nil || again != path {
		t.Fatalf("with a server running: %q, %v; want %q", again, err, path)
	}
	out, err := exec.Command("tmux", "-u", "-L", name, "list-panes", "-a", "-F", "#{pane_id}").Output()
	if err != nil || strings.TrimSpace(string(out)) != p.ID {
		t.Fatalf("tmux -L %s sees %q, %v; want %s", name, out, err, p.ID)
	}
}

func TestPaneOf(t *testing.T) {
	out := "%0\t4100\n%3\t41\n\n%7\t410\ngarbage\t41\n"
	for pid, want := range map[int]string{4100: "%0", 41: "%3", 410: "%7", 4: ""} {
		if got, ok := PaneOf(out, pid); got != want || ok != (want != "") {
			t.Errorf("PaneOf(%d) = %q, %v; want %q", pid, got, ok, want)
		}
	}
}

// A command given as an argument list is the pane's own process, with no
// shell between, which is what lets the view find its pane by its pid.
func TestSelfIsThePaneTmuxStartedTheCommandIn(t *testing.T) {
	s := testServer(t)
	p, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Spawn("ov", "", nil, "sleep", "301"); err != nil {
		t.Fatal(err)
	}
	out, err := s.run("display-message", "-p", "-t", p.ID, "#{pane_pid}")
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		t.Fatal(err)
	}
	// The pane's process is forked before it execs sleep.
	tmuxtest.Wait(t, "pane "+p.ID+"'s own process to be sleep", func() (bool, string) {
		comm, err := exec.Command("ps", "-o", "comm=", "-p", strconv.Itoa(pid)).Output()
		return err == nil && filepath.Base(strings.TrimSpace(string(comm))) == "sleep", fmt.Sprintf("%q, %v", comm, err)
	})
	if id, ok, err := s.Self(pid); err != nil || !ok || id != p.ID {
		t.Fatalf("Self(%d) = %q, %v, %v; want %s", pid, id, ok, err, p.ID)
	}
	if _, ok, err := s.Self(os.Getpid()); err != nil || ok {
		t.Fatalf("the test process is in pane: %v, %v", ok, err)
	}
	// respawn-pane runs an argument list the same way.
	if err := s.Respawn(p.ID, nil, "sleep", "302"); err != nil {
		t.Fatal(err)
	}
	// tmux reports its own name as the command until the new process has
	// exec'd, so wait for it.
	tmuxtest.Wait(t, "the respawned pane to run sleep under a new pid", func() (bool, string) {
		out, _ := s.run("display-message", "-p", "-t", p.ID, "#{pane_pid} #{pane_current_command}")
		f := strings.Fields(out)
		return len(f) == 2 && f[1] == "sleep" && f[0] != strconv.Itoa(pid), out
	})
}

// A command of one word, such as a claude with no arguments, is run as it
// is too, though tmux would give a lone argument to the shell: a path with
// a space and an = in it, which a shell would split and env would take for
// an assignment, runs.
func TestALoneCommandHasNoShellBetween(t *testing.T) {
	s := testServer(t)
	dir := filepath.Join(t.TempDir(), "a=b dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := filepath.Join(dir, "x=my claude")
	if err := os.WriteFile(cmd, []byte("#!/bin/sh\nexec sleep 300\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := s.Spawn("ov", "", nil, cmd)
	if err != nil {
		t.Fatal(err)
	}
	q, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	check := func(id string) {
		t.Helper()
		// the script takes a moment to exec sleep
		tmuxtest.Wait(t, "pane "+id+" to run sleep", func() (bool, string) {
			out, _ := s.run("display-message", "-p", "-t", id, "#{pane_dead} #{pane_current_command}")
			return strings.TrimSpace(out) == "0 sleep", out
		})
	}
	check(p.ID)
	if err := s.Respawn(q.ID, nil, cmd); err != nil {
		t.Fatal(err)
	}
	check(q.ID)
}

// byID lists the server's panes by ID.
func byID(t *testing.T, s Server) map[string]Pane {
	t.Helper()
	panes, err := s.Panes()
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]Pane{}
	for _, p := range panes {
		m[p.ID] = p
	}
	return m
}

// The fields the view derives terminals and attaches from parse from what
// a real tmux writes: a window option shows on every pane of its window and
// on no other, a pane option only on its pane, and the command and path are
// the foreground process's.
func TestPaneFieldsFromRealTmux(t *testing.T) {
	s := testServer(t)
	dir := t.TempDir()
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	a, err := s.Spawn("ov", dir, nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	if a.Session != "ov" || !strings.HasPrefix(a.Window, "@") {
		t.Fatalf("spawned %+v", a)
	}
	split := strings.TrimSpace(must(t)(s.run("split-window", "-d", "-c", dir, "-P", "-F", "#{pane_id}", "-t", a.ID, "sleep 301")))
	b, err := s.Spawn("ov", "/", nil) // tmux's default shell
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetWindowOption(a.ID, ProjectOption, "/w/a b"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPaneOption(b.ID, AttachOption, "bg1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPaneOption(split, HolderOption, "1"); err != nil {
		t.Fatal(err)
	}
	// The command and path are the foreground process's, which are not
	// the sleeps' and the shell's until they have exec'd.
	var panes map[string]Pane
	tmuxtest.Wait(t, "the panes to report their commands and paths", func() (bool, string) {
		panes = byID(t, s)
		for _, id := range []string{a.ID, split} {
			if p := panes[id]; p.Command != "sleep" || p.Path != dir {
				return false, fmt.Sprintf("%s: %+v", id, p)
			}
		}
		shell := panes[b.ID]
		return shell.Command != "" && shell.Command != "sleep" && shell.Path == "/", fmt.Sprintf("the shell: %+v", shell)
	})
	for _, id := range []string{a.ID, split} {
		p := panes[id]
		if p.Project != "/w/a b" || p.Attach != "" || p.Holder != (id == split) || p.Window != a.Window {
			t.Fatalf("%s: %+v", id, p)
		}
	}
	shell := panes[b.ID]
	if shell.Project != "" || shell.Attach != "bg1" || shell.Holder {
		t.Fatalf("the shell: %+v", shell)
	}
	if err := s.KillWindow(a.Window); err != nil {
		t.Fatal(err)
	}
	panes = byID(t, s)
	if _, ok := panes[a.ID]; ok || len(panes) != 1 {
		t.Fatalf("after kill-window: %+v", panes)
	}
	if err := s.KillWindow(a.Window); err == nil {
		t.Fatal("killing a window that is gone did not fail")
	}
}

// SelectBeside from the list on the left picks, of the panes to its right,
// the one used last, so enter on a terminal lands where the user was.
func TestSelectBesidePicksTheLastUsedPane(t *testing.T) {
	s := testServer(t)
	run := func(args ...string) string {
		t.Helper()
		return strings.TrimSpace(must(t)(s.run(args...)))
	}
	list := run("new-session", "-d", "-s", "ov", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep 300")
	top := run("split-window", "-h", "-t", list, "-P", "-F", "#{pane_id}", "sleep 300")
	bottom := run("split-window", "-v", "-t", top, "-P", "-F", "#{pane_id}", "sleep 300")
	active := func() string { return run("display-message", "-p", "-t", "=ov:", "#{pane_id}") }
	for _, last := range []string{top, bottom, top} {
		if err := s.Select(last); err != nil {
			t.Fatal(err)
		}
		if err := s.Select(list); err != nil {
			t.Fatal(err)
		}
		if err := s.SelectBeside(list); err != nil {
			t.Fatal(err)
		}
		if got := active(); got != last {
			t.Fatalf("after using %s, select-pane -R chose %s", last, got)
		}
	}
}

func must(t *testing.T) func(string, error) string {
	return func(out string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
}

// A size in percent makes the list that share of its new window's width.
func TestMoveTakesAPercentOfTheWindow(t *testing.T) {
	s := testServer(t)
	list := strings.TrimSpace(must(t)(s.run("new-session", "-d", "-s", "ov", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep", "300")))
	target, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Move(list, target.ID, "30%", Carried{}); err != nil {
		t.Fatal(err)
	}
	p := byID(t, s)[list]
	if p.Window != target.Window || p.W < 59 || p.W > 60 {
		t.Fatalf("the list is %d wide in %s, want 30%% of 200 beside %s", p.W, p.Window, target.ID)
	}
}

// A window that narrows takes its lost columns from the leftmost pane, the
// list, so a window that was wider when last shown squeezes the list moved
// into it. SetWidth gives the list its width back.
func TestANarrowingWindowSqueezesTheList(t *testing.T) {
	s := testServer(t)
	list := strings.TrimSpace(must(t)(s.run("new-session", "-d", "-s", "ov", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep", "300")))
	target, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Move(list, target.ID, "60", Carried{}); err != nil {
		t.Fatal(err)
	}
	must(t)(s.run("resize-window", "-t", target.Window, "-x", "150"))
	if p := byID(t, s)[list]; p.WinW != 150 || p.W >= 60 {
		t.Fatalf("the list is %d wide in a window %d wide, want it squeezed in 150", p.W, p.WinW)
	}
	if err := s.SetWidth(list, 60); err != nil {
		t.Fatal(err)
	}
	if p := byID(t, s)[list]; p.W != 60 {
		t.Fatalf("the list is %d wide after SetWidth 60", p.W)
	}
}

// respawn-pane keeps a pane's options, which is how the view's pane keeps
// its marks across a restart.
func TestUnsetGlobalEnvKeepsItFromNewPanes(t *testing.T) {
	s := testServer(t)
	if _, err := s.Spawn("ov", "", nil, "sleep", "300"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.run("set-environment", "-g", "OV_TEST_VAR", "x"); err != nil {
		t.Fatal(err)
	}
	if err := s.UnsetGlobalEnv("OV_TEST_VAR"); err != nil {
		t.Fatal(err)
	}
	if out, err := s.run("show-environment", "-g", "OV_TEST_VAR"); err == nil {
		t.Fatalf("still set: %q", out)
	}
}

func TestRespawnKeepsPaneOptions(t *testing.T) {
	s := testServer(t)
	p, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkList(p.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPaneOption(p.ID, ViewOption, `"--theme" "x"`); err != nil {
		t.Fatal(err)
	}
	if err := s.Respawn(p.ID, nil, "sleep", "301"); err != nil {
		t.Fatal(err)
	}
	if got := byID(t, s)[p.ID]; !got.List || got.View != `"--theme" "x"` {
		t.Fatalf("after respawn: %+v", got)
	}
}

// A pane is focused when it is the active pane of the current window and
// a client is attached to its session.
func TestFocused(t *testing.T) {
	sock := tmuxtest.New(t, "")
	s := At(sock.Path, "/dev/null")
	list := sock.Must("new-session", "-d", "-s", "ov", "-x", "80", "-y", "24", "-P", "-F", "#{pane_id}", "sleep", "300")
	other := sock.Must("split-window", "-h", "-t", list, "-P", "-F", "#{pane_id}", "sleep", "300")
	want := func(pane string, focused bool) {
		t.Helper()
		if got, err := s.Focused(pane); err != nil || got != focused {
			t.Fatalf("Focused(%s) = %v, %v; want %v", pane, got, err, focused)
		}
	}
	sock.Must("select-pane", "-t", list)
	want(list, false) // no client
	term := tmuxtest.New(t, "")
	term.Must("new-session", "-d", "-x", "80", "-y", "24", "env", "-u", "TMUX", "tmux", "-S", sock.Path, "attach-session", "-t", "=ov")
	tmuxtest.Wait(t, "the client to attach", func() (bool, string) {
		out, _ := sock.Run("list-clients")
		return out != "", out
	})
	want(list, true)
	want(other, false)
	sock.Must("select-pane", "-t", other)
	want(list, false)
	want(other, true)
	sock.Must("new-window", "-t", "=ov:", "sleep", "300")
	want(other, false) // its window is no longer the current one
}

// The listing says which window each session shows: every pane of that
// window and of no other, whatever window was made or selected last.
func TestTheListingSaysWhichWindowIsShown(t *testing.T) {
	sock := tmuxtest.New(t, "")
	s := At(sock.Path, "/dev/null")
	first := sock.Must("new-session", "-d", "-s", "ov", "-x", "80", "-y", "24", "-P", "-F", "#{pane_id}", "sleep", "300")
	split := sock.Must("split-window", "-d", "-t", first, "-P", "-F", "#{pane_id}", "sleep", "300")
	other, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, err := s.Spawn("ov2", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	shown := func(step string, want ...string) {
		t.Helper()
		var got []string
		for id, p := range byID(t, s) {
			if p.Current {
				got = append(got, id)
			}
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: the panes shown are %v, want %v", step, got, want)
		}
	}
	// A window made in the background is not shown, and each session
	// shows a window of its own.
	shown("at first", first, split, elsewhere.ID)
	sock.Must("select-window", "-t", other.ID)
	shown("with the other window selected", other.ID, elsewhere.ID)
	sock.Must("select-window", "-t", first)
	shown("back in the first", first, split, elsewhere.ID)
}

// A review opens in a split above its session's pane, and the paste of a
// message reaches the pane whole, however long, with Enter after it.
func TestSplitCaptureAndPaste(t *testing.T) {
	s := testServer(t)
	target, err := s.Spawn("ov", "/", nil, "cat")
	if err != nil {
		t.Fatal(err)
	}
	split, err := s.Split(target.ID, "/", "40%", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPaneOption(split.ID, ReviewOption, "sid-1"); err != nil {
		t.Fatal(err)
	}
	panes, err := s.Panes()
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, p := range panes {
		if p.ID == split.ID {
			found = p.Review == "sid-1" && p.Window == target.Window
		}
	}
	if !found {
		t.Fatalf("the split should be marked and beside its target: %+v", panes)
	}
	top := func(id string) string {
		out, _ := s.run("display-message", "-p", "-t", id, "#{pane_top}")
		return strings.TrimSpace(out)
	}
	if top(split.ID) != "0" || top(target.ID) == "0" {
		t.Fatalf("the split should sit above its target: tops %s and %s", top(split.ID), top(target.ID))
	}
	if err := s.Resize(split.ID, "5"); err != nil {
		t.Fatal(err)
	}
	if err := s.Zoom(split.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Zoom(split.ID); err != nil {
		t.Fatal(err)
	}
	// Live leaves copy mode, where a paste would go in unbracketed.
	if _, err := s.run("copy-mode", "-t", target.ID); err != nil {
		t.Fatal(err)
	}
	tmuxtest.Wait(t, "the pane to report cat", func() (bool, string) {
		command, _, err := s.Live(target.ID)
		return err == nil && command == "cat", fmt.Sprintf("command %q err %v", command, err)
	})
	if out, _ := s.run("display-message", "-p", "-t", target.ID, "#{pane_in_mode}"); strings.TrimSpace(out) != "0" {
		t.Fatalf("still in copy mode: %q", out)
	}
	// More than tmux takes as a command's arguments.
	long := strings.Repeat("x", 40000)
	text := "first line\nsecond line " + long[:10] + "\n" + long
	if err := s.Paste(target.ID, "ovt-msg", text); err != nil {
		t.Fatal(err)
	}
	if out, _ := s.run("list-buffers"); strings.Contains(out, "ovt-msg") {
		t.Fatalf("the buffer should go with the paste: %q", out)
	}
	tmuxtest.Wait(t, "the paste to arrive whole", func() (bool, string) {
		// The whole history, since how much of the long line the terminal
		// echoes, and so how far it scrolls, differs between macOS and
		// Linux.
		out, err := s.run("capture-pane", "-p", "-J", "-S", "-", "-t", target.ID)
		if err != nil {
			t.Fatal(err)
		}
		// cat echoes the typed line, then writes it back after Enter.
		return strings.Count(out, "second line xxxxxxxxxx") == 2, out[max(0, len(out)-400):]
	})
}

// Zoom makes a pane fill its window, and the listing says so for every
// pane of that window until a second Zoom puts the window back.
func TestZoomShowsInTheListing(t *testing.T) {
	s := testServer(t)
	list, err := s.Spawn("ov", "/", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	beside, err := s.Split(list.ID, "/", "50%", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	zoomed := func() map[string]bool {
		panes, err := s.Panes()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, p := range panes {
			out[p.ID] = p.Zoomed
		}
		return out
	}
	if z := zoomed(); z[list.ID] || z[beside.ID] {
		t.Fatalf("zoomed before Zoom: %v", z)
	}
	if err := s.Zoom(list.ID); err != nil {
		t.Fatal(err)
	}
	if z := zoomed(); !z[list.ID] || !z[beside.ID] {
		t.Fatalf("after Zoom: %v", z)
	}
	if err := s.Zoom(list.ID); err != nil {
		t.Fatal(err)
	}
	if z := zoomed(); z[list.ID] || z[beside.ID] {
		t.Fatalf("after a second Zoom: %v", z)
	}
}

// SetZoom says what the window should be, not which way to toggle it:
// asking twice for either leaves it so, and a pane alone in its window
// stays unzoomed.
func TestSetZoomIsIdempotent(t *testing.T) {
	s := testServer(t)
	list, err := s.Spawn("ov", "/", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	zoomed := func(id string) bool {
		panes, err := s.Panes()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range panes {
			if p.ID == id {
				return p.Zoomed
			}
		}
		t.Fatalf("no pane %s in %+v", id, panes)
		return false
	}
	if err := s.SetZoom(list.ID, true); err != nil {
		t.Fatal(err)
	}
	if zoomed(list.ID) {
		t.Fatal("a pane alone in its window was zoomed")
	}
	if _, err := s.Split(list.ID, "/", "50%", nil, "sleep", "300"); err != nil {
		t.Fatal(err)
	}
	for i, on := range []bool{true, true, false, false, true, false} {
		if err := s.SetZoom(list.ID, on); err != nil {
			t.Fatal(err)
		}
		if got := zoomed(list.ID); got != on {
			t.Fatalf("step %d: SetZoom(%v) left the window zoomed %v", i, on, got)
		}
	}
}

// framed starts a server with a session "ov" of two panes side by side,
// the list on the left and one beside it, both running cat so that what is
// typed in the focused one shows on its screen. A client of a second
// server is attached at 60 by 12 cells, and its screen is what the test
// reads: the colours and text tmux draws.
type framed struct {
	t            *testing.T
	s            Server
	client       tmuxtest.Socket
	list, beside string
	col          int // the column of the border between the two
}

func newFramed(t *testing.T) framed {
	t.Helper()
	sock := tmuxtest.New(t, "")
	s := At(sock.Path, "/dev/null")
	list := strings.TrimSpace(must(t)(s.run("new-session", "-d", "-s", "ov", "-x", "60", "-y", "12", "-P", "-F", "#{pane_id}", "cat")))
	beside := strings.TrimSpace(must(t)(s.run("split-window", "-h", "-d", "-t", list, "-P", "-F", "#{pane_id}", "cat")))
	if err := s.MarkList(list); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame("ov", Colours{Accent: "#ff0000", Border: "#111111", Muted: "#777777", Block: "#222222", OnBlock: "#eeeeee", OnAccent: "#000001"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPaneOptions([]PaneSet{{list, TitleOption, "one"}, {beside, TitleOption, "two"}, {beside, NoteOption, "#[fg=#00ff00] note"}}); err != nil {
		t.Fatal(err)
	}
	col, err := strconv.Atoi(strings.TrimSpace(must(t)(s.run("display-message", "-p", "-t", list, "#{pane_width}"))))
	if err != nil {
		t.Fatal(err)
	}
	must(t)(s.run("set-option", "-g", "status", "off"))
	client := tmuxtest.New(t, "")
	client.Must("new-session", "-d", "-x", "60", "-y", "12", "tmux", "-S", sock.Path, "-f", "/dev/null", "attach", "-t", "ov")
	client.Must("set-option", "-g", "status", "off")
	return framed{t, s, client, list, beside, col}
}

// active is the id of the active pane.
func (f framed) active() string {
	f.t.Helper()
	return strings.TrimSpace(must(f.t)(f.s.run("display-message", "-p", "-t", "ov:", "#{pane_id}")))
}

// table is the key table of the attached client.
func (f framed) table() string {
	f.t.Helper()
	return strings.TrimSpace(must(f.t)(f.s.run("list-clients", "-F", "#{client_key_table}")))
}

// until polls for cond, which the client takes a moment to meet.
func (f framed) until(what string, cond func() bool) {
	f.t.Helper()
	tmuxtest.Wait(f.t, what, func() (bool, string) { return cond(), "" })
}

// rows is the client's screen, once it shows want in the border's top
// cell.
func (f framed) rows(step, want string) [][]drawn {
	f.t.Helper()
	var rows [][]drawn
	tmuxtest.Wait(f.t, step+": the border's top to be "+want, func() (bool, string) {
		rows = cells(f.client.Must("capture-pane", "-e", "-p"))
		return len(rows) > 1 && len(rows[0]) > f.col && rows[0][f.col].fg == want, fmt.Sprint(rows)
	})
	return rows
}

// top is the text of the client's top row.
func (f framed) top() string {
	f.t.Helper()
	return strings.SplitN(f.client.Must("capture-pane", "-p"), "\n", 2)[0]
}

// send types keys at the client, as a user at its terminal would.
func (f framed) send(keys ...string) {
	f.t.Helper()
	f.client.Must(append([]string{"send-keys"}, keys...)...)
}

// The active pane's whole border is drawn in the accent colour, and the
// rule along the top of the other pane stays in the border colour. The
// pane that is active is tmux's to say, so moving the focus either way
// moves the highlight. A second server's pane is the client, so the test
// reads the colours tmux draws.
func TestFrameLightsTheActivePane(t *testing.T) {
	f := newFramed(t)
	const accent, border = "255;0;0", "17;17;17"
	check := func(step, listRule, besideRule string) {
		t.Helper()
		rows := f.rows(step, accent)
		for y := 1; y < len(rows) && len(rows[y]) > f.col; y++ {
			if c := rows[y][f.col]; c.r != "│" || c.fg != accent {
				t.Fatalf("%s: row %d of the border is %q in %s, want %s", step, y, c.r, c.fg, accent)
			}
		}
		if c := rows[0][f.col-1]; c.r != "─" || c.fg != listRule {
			t.Fatalf("%s: the end of the list's rule is %q in %s, want %s", step, c.r, c.fg, listRule)
		}
		if last := rows[0][len(rows[0])-1]; last.r != "─" || last.fg != besideRule {
			t.Fatalf("%s: the end of the rule beside is %q in %s, want %s", step, last.r, last.fg, besideRule)
		}
	}
	must(t)(f.s.run("select-pane", "-t", f.list))
	check("the list active", accent, border)
	must(t)(f.s.run("select-pane", "-t", f.beside))
	check("the pane beside active", border, accent)
}

// A pane's name is set on a block of colour, so its rule reads as a
// heading: the accent for the active pane and the block's colour for the
// other, each with its own text colour. The note after the name keeps the
// colour it asks for, on no block, and the rule goes on after it.
func TestFrameSetsTheNameOnABlock(t *testing.T) {
	f := newFramed(t)
	const accent, onAccent, block, onBlock, note = "255;0;0", "0;0;1", "34;34;34", "238;238;238", "0;255;0"
	// run is the cells of row from the first that shows text on.
	run := func(row []drawn, text string) []drawn {
		t.Helper()
		var line strings.Builder
		for _, c := range row {
			line.WriteString(c.r)
		}
		at := strings.Index(line.String(), text)
		if at < 0 {
			t.Fatalf("no %q in %q", text, line.String())
		}
		return row[len([]rune(line.String()[:at])):][:len([]rune(text))]
	}
	check := func(step string, cs []drawn, fg, bg string) {
		t.Helper()
		for _, c := range cs {
			if c.fg != fg || c.bg != bg {
				t.Fatalf("%s: %q is %s on %q, want %s on %q", step, c.r, c.fg, c.bg, fg, bg)
			}
		}
	}
	must(t)(f.s.run("select-pane", "-t", f.list))
	rows := f.rows("the list active", accent)
	check("the active pane's name", run(rows[0], " one "), onAccent, accent)
	check("the other pane's name", run(rows[0], " two "), onBlock, block)
	check("the other pane's note", run(rows[0], "note"), note, "")
	if got := f.top(); !strings.Contains(got, "── one ──") || !strings.Contains(got, "── two  note ──") {
		t.Fatalf("the rules read %q", got)
	}
	must(t)(f.s.run("select-pane", "-t", f.beside))
	rows = f.rows("the pane beside active", accent)
	check("the name of the pane left", run(rows[0], " one "), onBlock, block)
	check("the name of the pane now active", run(rows[0], " two "), onAccent, accent)
}

// The panels mode is a key table: in it h and l move the focus and stay in
// the mode, enter and esc leave it, and ctrl+[ goes to the list. Each key
// is typed at the client, so it takes the path a user's does. While a
// client is in the mode, the active pane's rule says that enter acts
// there, and no other rule does, and the listing of the panes says so.
func TestPanelsModeMovesFocus(t *testing.T) {
	f := newFramed(t)
	if err := f.s.BindPanels(); err != nil {
		t.Fatal(err)
	}
	must(t)(f.s.run("select-pane", "-t", f.list))
	if f.table() != "root" || strings.Contains(f.top(), "enter to act") {
		t.Fatalf("before the mode: table %q, top %q", f.table(), f.top())
	}
	enter := func() {
		t.Helper()
		if err := f.s.EnterPanels(); err != nil {
			t.Fatal(err)
		}
		f.until("the client did not enter the mode", func() bool { return f.table() == PanelsTable })
	}
	// at says which pane the marker is in, by its column, -1 for none.
	at := func() int { return strings.Index(f.top(), "enter to act") }
	// moved waits for the focus to reach pane id with the mode still on.
	moved := func(step, id string) {
		t.Helper()
		f.until(step+": the focus did not reach "+id, func() bool { return f.active() == id })
		if f.table() != PanelsTable {
			t.Fatalf("%s: the key table is %q, not the mode's", step, f.table())
		}
	}

	enter()
	f.until("the marker does not show on the list's rule", func() bool { return at() >= 0 && at() < f.col })
	panes, err := f.s.Panes()
	if err != nil || len(panes) != 2 || !panes[0].Panels || !panes[1].Panels {
		t.Fatalf("the listing should say a client is in the mode: %+v, %v", panes, err)
	}
	f.send("l")
	moved("l", f.beside)
	f.until("the marker does not move to the rule beside", func() bool { return at() > f.col })
	f.send("h")
	moved("h", f.list)

	// enter leaves the mode, and the next keys reach the pane.
	f.send("Enter")
	f.until("enter did not leave the mode", func() bool { return f.table() == "root" })
	f.until("the marker stayed after the mode", func() bool { return at() < 0 })
	f.send("a")
	f.until("a key did not reach the pane after enter", func() bool {
		return strings.Contains(must(t)(f.s.run("capture-pane", "-p", "-t", f.list)), "a")
	})
	if panes, err := f.s.Panes(); err != nil || panes[0].Panels {
		t.Fatalf("the listing should say no client is in the mode: %+v, %v", panes, err)
	}

	// esc leaves it too.
	enter()
	f.send("Escape")
	f.until("esc did not leave the mode", func() bool { return f.table() == "root" })

	// ctrl+[ is bound to the list. A terminal without extended keys sends
	// it as esc, so the key is not typed at the client here.
	keys := must(t)(f.s.run("list-keys", "-T", PanelsTable))
	if !strings.Contains(keys, "C-[") || !strings.Contains(keys, "{top-left}") {
		t.Fatalf("ctrl+[ is not bound to the list:\n%s", keys)
	}
	must(t)(f.s.run("select-pane", "-t", f.beside))
	enter()
	must(t)(f.s.run("send-keys", "-K", "-c", strings.TrimSpace(must(t)(f.s.run("list-clients", "-F", "#{client_name}"))), "C-["))
	f.until("ctrl+[ did not go to the list and leave the mode", func() bool { return f.active() == f.list && f.table() == "root" })
}

// drawn is one cell of a captured screen: its character and its
// foreground and background, each as the r;g;b of an SGR sequence, ""
// for the default.
type drawn struct{ r, fg, bg string }

// cells splits what capture-pane -e prints into rows of cells, following
// the foreground colours tmux sets.
func cells(out string) [][]drawn {
	var rows [][]drawn
	for _, line := range strings.Split(out, "\n") {
		var row []drawn
		fg, bg := "", ""
		for rs := []rune(line); len(rs) > 0; {
			if rs[0] != '\x1b' || len(rs) < 2 || rs[1] != '[' {
				row = append(row, drawn{string(rs[0]), fg, bg})
				rs = rs[1:]
				continue
			}
			end := 2
			for end < len(rs) && (rs[end] < 0x40 || rs[end] > 0x7e) {
				end++
			}
			if end < len(rs) && rs[end] == 'm' {
				params := strings.Split(string(rs[2:end]), ";")
				for i := 0; i < len(params); i++ {
					switch {
					case params[i] == "" || params[i] == "0":
						fg, bg = "", ""
					case params[i] == "39":
						fg = ""
					case params[i] == "49":
						bg = ""
					case params[i] == "48" && i+4 < len(params) && params[i+1] == "2":
						bg = strings.Join(params[i+2:i+5], ";")
						i += 4
					case params[i] == "48" && i+2 < len(params):
						bg = "5;" + params[i+2]
						i += 2
					case params[i] == "38" && i+4 < len(params) && params[i+1] == "2":
						fg = strings.Join(params[i+2:i+5], ";")
						i += 4
					case params[i] == "38" && i+2 < len(params):
						fg = "5;" + params[i+2]
						i += 2
					}
				}
			}
			rs = rs[min(end+1, len(rs)):]
		}
		rows = append(rows, row)
	}
	return rows
}

// A zoomed list draws its own frame, so the window's rules go with the
// zoom and come back when it ends. The listing says which it is.
func TestSetZoomTakesTheRulesAway(t *testing.T) {
	s := testServer(t)
	list, err := s.Spawn("ov", "/", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Split(list.ID, "/", "50%", nil, "sleep", "300"); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame("ov", Colours{Accent: "#ff0000", Border: "#111111"}); err != nil {
		t.Fatal(err)
	}
	framed := func() bool {
		panes, err := s.Panes()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range panes {
			if p.ID == list.ID {
				return p.Framed
			}
		}
		t.Fatal("no list")
		return false
	}
	if !framed() {
		t.Fatal("Frame left the window without rules")
	}
	if err := s.SetZoom(list.ID, true); err != nil || framed() {
		t.Fatalf("zoomed: err %v, framed %v", err, framed())
	}
	if err := s.SetZoom(list.ID, false); err != nil || !framed() {
		t.Fatalf("unzoomed: err %v, framed %v", err, framed())
	}
	if err := s.SetFrame(list.ID, false); err != nil || framed() {
		t.Fatalf("SetFrame off: err %v, framed %v", err, framed())
	}
}

// The latest client is the one with the latest activity, the last listed
// of those tied for it, and none at all is 0.
func TestLatestClient(t *testing.T) {
	for _, c := range []struct {
		out  string
		want int
	}{
		{"", 0},
		{"200\t11\n100\t12\n", 11},
		{"100\t11\n200\t12\n", 12},
		{"100\t11\n100\t12\n", 12},
		{"300\tx\nbroken\n50\t0\n100\t13\n", 13},
	} {
		if got := latestClient(c.out); got != c.want {
			t.Errorf("latestClient(%q) = %d, want %d", c.out, got, c.want)
		}
	}
}

// CopyAll copies with every way it is given, and fails only when all of
// them do, saying why each did.
func TestCopyAll(t *testing.T) {
	var got []string
	keep := func(name string) func(string) error {
		return func(text string) error { got = append(got, name+" "+text); return nil }
	}
	fail := func(why string) func(string) error { return func(string) error { return errors.New(why) } }
	if err := CopyAll(keep("pbcopy"), keep("tmux"))("abc"); err != nil || !slices.Equal(got, []string{"pbcopy abc", "tmux abc"}) {
		t.Fatalf("err %v, copied %v", err, got)
	}
	if err := CopyAll(fail("no pbcopy"), keep("tmux"))("abc"); err != nil {
		t.Fatalf("tmux copied, yet: %v", err)
	}
	if err := CopyAll(keep("pbcopy"), fail("no server"))("abc"); err != nil {
		t.Fatalf("the clipboard took it, yet: %v", err)
	}
	err := CopyAll(fail("no pbcopy"), fail("no server"))("abc")
	if err == nil || !strings.Contains(err.Error(), "no pbcopy") || !strings.Contains(err.Error(), "no server") {
		t.Fatalf("both failed, and the error is %v", err)
	}
}

// Copy leaves the text in a tmux buffer, and LatestClient finds the client
// attached in a terminal of its own, and no client before it attaches.
func TestCopyAndLatestClientInRealTmux(t *testing.T) {
	sock := tmuxtest.New(t, "")
	s := At(sock.Path, "/dev/null")
	sock.Must("new-session", "-d", "-s", "ov", "-x", "80", "-y", "24", "sleep", "300")
	if pid, err := s.LatestClient(); err != nil || pid != 0 {
		t.Fatalf("no client yet, and LatestClient gave %d, %v", pid, err)
	}
	if err := s.Copy("claude attach bg-1"); err != nil {
		t.Fatal(err)
	}
	if got := sock.Must("show-buffer"); got != "claude attach bg-1" {
		t.Fatalf("the buffer holds %q", got)
	}
	term := tmuxtest.New(t, "")
	term.Must("new-session", "-d", "-x", "80", "-y", "24", "env", "-u", "TMUX", "tmux", "-S", sock.Path, "attach-session", "-t", "=ov")
	tmuxtest.Wait(t, "the client to attach", func() (bool, string) {
		out, _ := sock.Run("list-clients")
		return out != "", out
	})
	want, err := strconv.Atoi(strings.TrimSpace(sock.Must("list-clients", "-F", "#{client_pid}")))
	if err != nil {
		t.Fatal(err)
	}
	if pid, err := s.LatestClient(); err != nil || pid != want {
		t.Fatalf("LatestClient gave %d, %v, want %d", pid, err, want)
	}
}

// HoldExits keeps an exited pane only while the list would be left alone
// without it, and then at the width it had. Every other one closes, and
// with it a window it was alone in.
func TestHoldExitsKeepsOnlyThePaneBesideAListAlone(t *testing.T) {
	s := testServer(t)
	run := must(t)
	list := strings.TrimSpace(run(s.run("new-session", "-d", "-s", "ov", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep 300")))
	if err := s.MarkList(list); err != nil {
		t.Fatal(err)
	}
	if err := s.HoldExits(list); err != nil {
		t.Fatal(err)
	}
	spawn := func() Pane {
		t.Helper()
		p, err := s.Spawn("ov", "", nil, "sh", "-c", "read x")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	beside, split, alone := spawn(), spawn(), spawn()
	run(s.run("split-window", "-d", "-t", split.ID, "sleep 300"))
	if err := s.Move(list, beside.ID, "40", Carried{}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []Pane{beside, split, alone} {
		run(s.run("send-keys", "-t", p.ID, "Enter"))
	}
	tmuxtest.Wait(t, "the exited panes to close, but the one beside the list", func() (bool, string) {
		ps := byID(t, s)
		_, kept := ps[beside.ID]
		_, splitOpen := ps[split.ID]
		_, aloneOpen := ps[alone.ID]
		return kept && ps[beside.ID].Dead && !splitOpen && !aloneOpen, fmt.Sprint(ps)
	})
	ps := byID(t, s)
	if ps[list].W != 40 || ps[list].Dead {
		t.Fatalf("the list is %+v", ps[list])
	}
	if wins := strings.Fields(run(s.run("list-windows", "-a", "-F", "#{window_id}"))); slices.Contains(wins, alone.Window) {
		t.Fatalf("the window %s that closed is still there: %v", alone.Window, wins)
	}
	if got := strings.TrimSpace(run(s.run("display-message", "-p", "-t", list, "#{remain-on-exit}"))); got != "off" {
		t.Fatalf("the list's own pane has remain-on-exit %q", got)
	}
}

// The agents' pane is a pane of its own under the list, so tmux's own keys
// move the focus into it and back. It goes where the list goes, into the
// foot of the list's column at the height it had, and the keyboard stays
// in whichever of the two had it. The list's width is the column's, so
// resizing the list resizes both.
func TestTheAgentsPaneGoesWithTheList(t *testing.T) {
	s := testServer(t)
	run := must(t)
	list := strings.TrimSpace(run(s.run("new-session", "-d", "-s", "ov", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep 300")))
	if err := s.MarkList(list); err != nil {
		t.Fatal(err)
	}
	if err := s.Frame("ov", Colours{}); err != nil {
		t.Fatal(err)
	}
	agents, err := s.Under(list, 6, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	active := func() string {
		t.Helper()
		return strings.TrimSpace(run(s.run("display-message", "-p", "-t", "ov:", "#{pane_id}")))
	}
	// under checks that the agents' pane is the foot of the list's column
	// in the window of pane with, 6 lines tall.
	under := func(step, with string, width int) {
		t.Helper()
		ps := byID(t, s)
		l, a, w := ps[list], ps[agents.ID], ps[with]
		winH, err := strconv.Atoi(strings.TrimSpace(run(s.run("display-message", "-p", "-t", list, "#{window_height}"))))
		if err != nil {
			t.Fatal(err)
		}
		if !a.Agents || l.Agents || l.Window != w.Window || a.Window != w.Window {
			t.Fatalf("%s: list %+v, agents %+v, beside %+v", step, l, a, w)
		}
		if l.X != 0 || a.X != 0 || l.W != width || a.W != width || a.H != 6 || a.Y != l.Y+l.H+1 || a.Y+a.H != winH {
			t.Fatalf("%s: the column is list %+v over agents %+v in a window %d high", step, l, a, winH)
		}
	}
	if got := active(); got != list {
		t.Fatalf("starting the agents' pane moved the keyboard to %s", got)
	}

	// tmux's own keys reach it: down from the list, and up again.
	run(s.run("select-pane", "-D", "-t", list))
	if got := active(); got != agents.ID {
		t.Fatalf("down from the list is %s, not the agents' pane", got)
	}
	run(s.run("select-pane", "-U", "-t", agents.ID))
	if got := active(); got != list {
		t.Fatalf("up from the agents' pane is %s, not the list", got)
	}

	a, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	run(s.run("split-window", "-d", "-v", "-t", b.ID, "sleep 300"))
	first := byID(t, s)[list].Window

	// The keyboard in the list stays in the list.
	if err := s.Move(list, a.ID, "40", Carried{Pane: agents.ID, Lines: 6}); err != nil {
		t.Fatal(err)
	}
	under("moved beside a", a.ID, 40)
	if got := active(); got != list {
		t.Fatalf("the keyboard went to %s, not the list", got)
	}
	if wins := strings.Fields(run(s.run("list-windows", "-a", "-F", "#{window_id}"))); slices.Contains(wins, first) {
		t.Fatalf("the window %s the two left is still there: %v", first, wins)
	}
	// From the agents' pane, right is the session beside the column.
	run(s.run("select-pane", "-t", agents.ID))
	run(s.run("select-pane", "-R"))
	if got := active(); got != a.ID {
		t.Fatalf("right of the agents' pane is %s, not %s", got, a.ID)
	}

	// The keyboard in the agents' pane stays there.
	if err := s.Move(list, b.ID, "40", Carried{Pane: agents.ID, Lines: 6, Focus: true}); err != nil {
		t.Fatal(err)
	}
	under("moved beside b and its split", b.ID, 40)
	if got := active(); got != agents.ID {
		t.Fatalf("the keyboard went to %s, not the agents' pane", got)
	}

	// The list is still the top-left pane, where ctrl+[ goes.
	run(s.run("select-pane", "-t", "{top-left}"))
	if got := active(); got != list {
		t.Fatalf("the top-left pane is %s, not the list", got)
	}
	if err := s.SetWidth(list, 55); err != nil {
		t.Fatal(err)
	}
	under("the list resized", b.ID, 55)
	if err := s.Resize(agents.ID, "9"); err != nil {
		t.Fatal(err)
	}
	if got := byID(t, s)[agents.ID].H; got != 9 {
		t.Fatalf("the agents' pane is %d lines tall, want 9", got)
	}
}

// The agents' pane is no company for the list: a pane that exits beside
// the two of them is kept, so the column keeps its width, and one that
// exits with another pane beside it closes. The agents' pane itself
// closes when its program ends.
func TestHoldExitsDoesNotCountTheAgentsPane(t *testing.T) {
	s := testServer(t)
	run := must(t)
	list := strings.TrimSpace(run(s.run("new-session", "-d", "-s", "ov", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep 300")))
	if err := s.MarkList(list); err != nil {
		t.Fatal(err)
	}
	if err := s.HoldExits(list); err != nil {
		t.Fatal(err)
	}
	agents, err := s.Under(list, 6, "sh", "-c", "read x")
	if err != nil {
		t.Fatal(err)
	}
	beside, err := s.Spawn("ov", "", nil, "sh", "-c", "read x")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Move(list, beside.ID, "40", Carried{Pane: agents.ID, Lines: 6}); err != nil {
		t.Fatal(err)
	}
	split := strings.TrimSpace(run(s.run("split-window", "-d", "-P", "-F", "#{pane_id}", "-t", beside.ID, "sh -c 'read x'")))
	run(s.run("send-keys", "-t", split, "Enter"))
	tmuxtest.Wait(t, "the split to close, with the pane beside it still running", func() (bool, string) {
		ps := byID(t, s)
		_, open := ps[split]
		return !open, fmt.Sprint(ps)
	})
	run(s.run("send-keys", "-t", beside.ID, "Enter"))
	tmuxtest.Wait(t, "the pane beside the list and the agents to exit and stay", func() (bool, string) {
		ps := byID(t, s)
		return ps[beside.ID].Dead, fmt.Sprint(ps)
	})
	if ps := byID(t, s); ps[list].W != 40 || ps[agents.ID].W != 40 || ps[agents.ID].Dead {
		t.Fatalf("the column is list %+v over agents %+v", ps[list], ps[agents.ID])
	}
	run(s.run("send-keys", "-t", agents.ID, "Enter"))
	tmuxtest.Wait(t, "the agents' pane to close with its program", func() (bool, string) {
		ps := byID(t, s)
		_, open := ps[agents.ID]
		return !open, fmt.Sprint(ps)
	})
}

// column is the list's column in a real tmux, with a terminal looking at
// it: the list over the agents' pane, and two sessions' panes, a and b, in
// windows of their own. Each of the four runs probe.
type column struct {
	t         *testing.T
	s         Server
	sock      tmuxtest.Socket
	term      tmuxtest.Socket // the server whose pane is the terminal
	dir       string
	list      string
	agents    Pane
	a, b      Pane
	lastWidth int
}

func newColumn(t *testing.T) *column {
	t.Helper()
	c := &column{t: t, sock: tmuxtest.New(t, ""), dir: t.TempDir()}
	c.s = At(c.sock.Path, "/dev/null")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c.list = c.sock.Must("new-session", "-d", "-s", "ov", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", exe, "probe", c.log("list"))
	c.sock.Must("set-option", "-g", "focus-events", "on")
	// A terminal looks at the session, or tmux has no keyboard to report
	// and no terminal to take its windows' sizes from.
	c.term = tmuxtest.New(t, "")
	c.term.Must("new-session", "-d", "-x", "200", "-y", "50", "env", "-u", "TMUX", "tmux", "-S", c.sock.Path, "attach-session", "-t", "=ov")
	tmuxtest.Wait(t, "the client to attach", func() (bool, string) {
		out, _ := c.sock.Run("list-clients")
		return out != "", out
	})
	if err := c.s.MarkList(c.list); err != nil {
		t.Fatal(err)
	}
	if err := c.s.Frame("ov", Colours{}); err != nil {
		t.Fatal(err)
	}
	if c.agents, err = c.s.Under(c.list, 6, exe, "probe", c.log("agents")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct {
		name string
		pane *Pane
	}{{"a", &c.a}, {"b", &c.b}} {
		if *p.pane, err = c.s.Spawn("ov", "", nil, exe, "probe", c.log(p.name)); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func (c *column) log(name string) string { return filepath.Join(c.dir, name) }

// settle makes the column a column wider than it was last made, a width
// no move here gives it, and waits for both of its programs to say so:
// whatever tmux told them before that, they have written down by then.
// It returns how much each of the four programs had been told.
func (c *column) settle() map[string]int {
	c.t.Helper()
	c.lastWidth++
	w := c.lastWidth
	if err := c.s.SetWidth(c.list, w); err != nil {
		c.t.Fatal(err)
	}
	ps := byID(c.t, c.s)
	list, agents := fmt.Sprintf("size-%dx%d", w, ps[c.list].H), fmt.Sprintf("size-%dx%d", w, ps[c.agents.ID].H)
	tmuxtest.Wait(c.t, fmt.Sprintf("the column to hear it is %d wide", w), func() (bool, string) {
		l, g := told(c.t, c.log("list")), told(c.t, c.log("agents"))
		return slices.Contains(l, list) && slices.Contains(g, agents), fmt.Sprint(l, g, list, agents)
	})
	at := map[string]int{}
	for _, n := range []string{"list", "agents", "a", "b"} {
		at[n] = len(told(c.t, c.log(n)))
	}
	return at
}

// since checks what the program name has been told after at.
func (c *column) since(step string, at map[string]int, name string, want ...string) {
	c.t.Helper()
	if got := told(c.t, c.log(name))[at[name]:]; !slices.Equal(got, want) {
		c.t.Errorf("%s: %s was told %v, want %v", step, name, got, want)
	}
}

// quiet checks that the program name has heard nothing of the keyboard
// after at.
func (c *column) quiet(step string, at map[string]int, name string) {
	c.t.Helper()
	got := told(c.t, c.log(name))[at[name]:]
	if slices.ContainsFunc(got, func(line string) bool { return strings.HasPrefix(line, "focus") }) {
		c.t.Errorf("%s: %s was told %v", step, name, got)
	}
}

// move takes the column beside to, at the width it was last settled at.
// For a quarter of a second after tmux has passed a resize on to a pane,
// it holds any more back, and then passes on only where they ended.
// settle has just resized both panes, so a move straight after it would
// hide a size that came and went. Nothing shows when the hold is over, so
// each move waits it out.
func (c *column) move(to Pane, focus bool) {
	c.t.Helper()
	time.Sleep(400 * time.Millisecond)
	if err := c.s.Move(c.list, to.ID, strconv.Itoa(c.lastWidth), Carried{Pane: c.agents.ID, Lines: 6, Focus: focus}); err != nil {
		c.t.Fatal(err)
	}
}

// A move tells the list's program and the agents' pane's only what is so
// once it is over. Between windows of one size neither hears of a resize,
// though the column is put together again in the new window. The pane
// with the keyboard is told it went and came back, and no other pane is
// told anything about the keyboard: not the other of the two, and not a
// session's pane in the window they leave or the one they come to.
func TestAMoveReportsNoSizeThePanesDoNotKeep(t *testing.T) {
	c := newColumn(t)
	c.lastWidth = 40
	c.move(c.a, false)
	at := c.settle()
	h := byID(t, c.s)[c.list].H
	size := func(lines int) string { return fmt.Sprintf("size-%dx%d", c.lastWidth, lines) }

	// With the keyboard in the list.
	c.move(c.b, false)
	if ps := byID(t, c.s); ps[c.list].Window != c.b.Window || ps[c.agents.ID].Window != c.b.Window || ps[c.list].H != h || ps[c.agents.ID].H != 6 {
		t.Fatalf("the column is list %+v over agents %+v, want it beside %s, the list %d high", ps[c.list], ps[c.agents.ID], c.b.ID, h)
	}
	then := c.settle()
	c.since("keyboard in the list", at, "list", "focus-out", "focus-in", size(h))
	c.since("keyboard in the list", at, "agents", size(6))
	c.quiet("keyboard in the list", at, "a")
	c.quiet("keyboard in the list", at, "b")

	// With the keyboard in the agents' pane.
	if err := c.s.Select(c.agents.ID); err != nil {
		t.Fatal(err)
	}
	at = c.settle()
	c.since("the keyboard goes to the agents' pane", then, "list", "focus-out", size(h))
	c.since("the keyboard goes to the agents' pane", then, "agents", "focus-in", size(6))
	c.move(c.a, true)
	c.settle()
	c.since("keyboard in the agents' pane", at, "list", size(h))
	c.since("keyboard in the agents' pane", at, "agents", "focus-out", "focus-in", size(6))
	c.quiet("keyboard in the agents' pane", at, "a")
	c.quiet("keyboard in the agents' pane", at, "b")
}

// shows is the window the session shows, and the pane with the keyboard
// there.
func (c *column) shows() (window, active string) {
	c.t.Helper()
	f := strings.Fields(c.sock.Must("display-message", "-p", "-t", "=ov:", "#{window_id} #{pane_id}"))
	if len(f) != 2 {
		c.t.Fatalf("the session shows %v", f)
	}
	return f[0], f[1]
}

// Follow takes the column into a window the client went to by itself, and
// changes nothing else: that window stays the one shown, and its pane keeps
// the keyboard without hearing that it went and came back, so nothing typed
// meanwhile goes astray. The column's two programs hear nothing of the
// keyboard either, and of no size they do not keep. The window the column
// left keeps its pane.
func TestFollowLeavesTheKeyboardWhereItIs(t *testing.T) {
	c := newColumn(t)
	c.lastWidth = 40
	c.move(c.a, false)
	c.settle()
	h := byID(t, c.s)[c.list].H

	// A key of tmux's own takes the client to b's window, with the column
	// left behind in a's.
	c.sock.Must("select-window", "-t", c.b.ID)
	tmuxtest.Wait(t, "b to hear the keyboard has come", func() (bool, string) {
		got := told(t, c.log("b"))
		return slices.Contains(got, "focus-in"), fmt.Sprint(got)
	})
	at := c.settle()
	time.Sleep(400 * time.Millisecond) // the hold on resizes, as in move
	if err := c.s.Follow(c.list, c.b.ID, strconv.Itoa(c.lastWidth), Carried{Pane: c.agents.ID, Lines: 6}); err != nil {
		t.Fatal(err)
	}
	ps := byID(t, c.s)
	if ps[c.list].Window != c.b.Window || ps[c.agents.ID].Window != c.b.Window || ps[c.a.ID].Window != c.a.Window {
		t.Fatalf("the column is list %+v over agents %+v, want it beside %s, with %s left in its window", ps[c.list], ps[c.agents.ID], c.b.ID, c.a.ID)
	}
	if l, g := ps[c.list], ps[c.agents.ID]; l.X != 0 || l.Y > 1 || l.W != c.lastWidth || l.H != h || g.X != 0 || g.W != c.lastWidth || g.H != 6 || g.Y != l.Y+l.H+1 {
		t.Fatalf("the column is list %+v over agents %+v, want it %d wide down the left, the list %d high", l, g, c.lastWidth, h)
	}
	if len(ps) != 4 {
		t.Fatalf("an empty pane was left behind: %+v", ps)
	}
	if w, active := c.shows(); w != c.b.Window || active != c.b.ID {
		t.Fatalf("the session shows %s with the keyboard in %s, want %s and %s", w, active, c.b.Window, c.b.ID)
	}
	c.settle()
	c.since("followed", at, "list", fmt.Sprintf("size-%dx%d", c.lastWidth, h))
	c.since("followed", at, "agents", fmt.Sprintf("size-%dx6", c.lastWidth))
	c.quiet("followed", at, "a")
	c.quiet("followed", at, "b")

	// A client that has gone on meanwhile is not brought back: the column
	// goes where it was sent and the session shows what it showed.
	c.sock.Must("select-window", "-t", c.a.ID)
	if err := c.s.Follow(c.list, c.b.ID, strconv.Itoa(c.lastWidth), Carried{Pane: c.agents.ID, Lines: 6}); err != nil {
		t.Fatal(err)
	}
	if w, active := c.shows(); w != c.a.Window || active != c.a.ID {
		t.Fatalf("the session shows %s with the keyboard in %s, want %s and %s", w, active, c.a.Window, c.a.ID)
	}
}

// With no pane to carry, Follow joins the list into its place without
// taking the keyboard or selecting the window.
func TestFollowWithNothingToCarry(t *testing.T) {
	s := testServer(t)
	run := must(t)
	list := strings.TrimSpace(run(s.run("new-session", "-d", "-s", "ov", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep 300")))
	a, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	split := strings.TrimSpace(run(s.run("split-window", "-v", "-t", a.ID, "-P", "-F", "#{pane_id}", "sleep 300")))
	b, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	run(s.run("select-window", "-t", a.ID))
	if err := s.Follow(list, a.ID, "40", Carried{}); err != nil {
		t.Fatal(err)
	}
	ps := byID(t, s)
	if l := ps[list]; l.Window != a.Window || l.X != 0 || l.W != 40 || l.H != l.WinH || !l.Current || l.Active {
		t.Fatalf("the list is %+v, want it 40 wide down the left of %s, without the keyboard", l, a.Window)
	}
	if !ps[split].Active || ps[a.ID].Active {
		t.Fatalf("the keyboard left the split it was in: %+v", ps)
	}
	// Into a window that is not shown, it stays not shown.
	if err := s.Follow(list, b.ID, "40", Carried{}); err != nil {
		t.Fatal(err)
	}
	if ps := byID(t, s); ps[list].Window != b.Window || ps[list].Current || !ps[b.ID].Active || !ps[a.ID].Current {
		t.Fatalf("the list is %+v beside %+v, and %s is %+v", ps[list], ps[b.ID], a.ID, ps[a.ID])
	}
}

// windowSize is the size of pane's window, "200x49".
func windowSize(t *testing.T, s Server, pane string) string {
	t.Helper()
	return strings.TrimSpace(must(t)(s.run("display-message", "-p", "-t", pane, "#{window_width}x#{window_height}")))
}

// When the terminal changes size, tmux resizes the window it shows and
// leaves the others until they are shown. FitWindow gives one of those
// its size at once, and leaves no hold on it. A window whose size is held
// by hand is left alone. With two clients of different sizes, a window
// gets the size of the window shown, which follows the client that typed
// last.
func TestFitWindowGivesAWindowTheSizeItIsDue(t *testing.T) {
	sock := tmuxtest.New(t, "")
	s := At(sock.Path, "/dev/null")
	shown := sock.Must("new-session", "-d", "-s", "ov", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep", "300")
	other := sock.Must("new-window", "-d", "-t", "=ov:", "-P", "-F", "#{pane_id}", "sleep", "300")
	term := tmuxtest.New(t, "")
	term.Must("new-session", "-d", "-x", "200", "-y", "50", "env", "-u", "TMUX", "tmux", "-S", sock.Path, "attach-session", "-t", "=ov")
	clients := func(n int) {
		t.Helper()
		tmuxtest.Wait(t, fmt.Sprintf("%d clients attached", n), func() (bool, string) {
			out, _ := sock.Run("list-clients", "-F", "#{client_tty}")
			return len(strings.Fields(out)) == n, out
		})
	}
	clients(1)
	// resized makes the terminal w by h and waits for the window shown to
	// follow, which the other does not.
	resized := func(w, h int) {
		t.Helper()
		was := windowSize(t, s, shown)
		term.Must("resize-window", "-x", strconv.Itoa(w), "-y", strconv.Itoa(h))
		tmuxtest.Wait(t, "the window shown to follow the terminal", func() (bool, string) {
			now := windowSize(t, s, shown)
			return now != was && strings.HasPrefix(now, strconv.Itoa(w)+"x"), now
		})
		if windowSize(t, s, other) == windowSize(t, s, shown) {
			t.Fatalf("the window not shown followed the terminal to %s by itself", windowSize(t, s, shown))
		}
	}
	held := func() string {
		t.Helper()
		return strings.TrimSpace(must(t)(s.run("show-options", "-w", "-t", other, "window-size")))
	}

	resized(180, 44)
	if err := s.FitWindow(other); err != nil {
		t.Fatal(err)
	}
	if got, want := windowSize(t, s, other), windowSize(t, s, shown); got != want || held() != "" {
		t.Fatalf("the window is %s with %q set on it, want %s and no hold", got, held(), want)
	}

	// Held by hand.
	resized(170, 40)
	was := windowSize(t, s, other)
	must(t)(s.run("set-option", "-w", "-t", other, "window-size", "manual"))
	if err := s.FitWindow(other); err != nil {
		t.Fatal(err)
	}
	if got := windowSize(t, s, other); got != was || held() != "window-size manual" {
		t.Fatalf("a window held at %s is %s, with %q set on it", was, got, held())
	}
	must(t)(s.run("set-option", "-w", "-u", "-t", other, "window-size"))

	// Two clients, the second smaller and typing in the window shown,
	// which follows it. The other keeps the first client's size.
	term.Must("new-session", "-d", "-s", "far", "-x", "150", "-y", "36", "env", "-u", "TMUX", "tmux", "-S", sock.Path, "attach-session", "-t", "=ov")
	clients(2)
	term.Must("send-keys", "-t", "=far:", "x")
	tmuxtest.Wait(t, "the window shown to follow the second client", func() (bool, string) {
		now := windowSize(t, s, shown)
		return strings.HasPrefix(now, "150x"), now
	})
	if err := s.FitWindow(other); err != nil {
		t.Fatal(err)
	}
	if got, want := windowSize(t, s, other), windowSize(t, s, shown); got != want || held() != "" {
		t.Fatalf("with two clients the window is %s with %q set on it, want %s and no hold", got, held(), want)
	}
}

// A window that was not shown when the terminal changed size is resized
// once the list's column is in it, and the column takes its share of the
// change. Fitted first, the window has its size before the column comes,
// and neither pane of the column hears of a resize.
func TestAMoveIntoAFittedWindowReportsNoSize(t *testing.T) {
	c := newColumn(t)
	c.lastWidth = 40
	c.move(c.a, false)
	c.settle()
	// The terminal shrinks with a's window shown, the column in it. The
	// column is squeezed, and is put back as the view puts it back.
	shown := windowSize(t, c.s, c.list)
	c.term.Must("resize-window", "-x", "180", "-y", "44")
	tmuxtest.Wait(t, "the window shown to follow the terminal", func() (bool, string) {
		now := windowSize(t, c.s, c.list)
		return now != shown && strings.HasPrefix(now, "180x"), now
	})
	if err := c.s.Resize(c.agents.ID, "6"); err != nil {
		t.Fatal(err)
	}
	at := c.settle()
	h := byID(t, c.s)[c.list].H
	if stale, due := windowSize(t, c.s, c.b.ID), windowSize(t, c.s, c.list); stale == due {
		t.Fatalf("the window not shown followed the terminal to %s by itself", due)
	}

	if err := c.s.FitWindow(c.b.ID); err != nil {
		t.Fatal(err)
	}
	c.move(c.b, false)
	if ps := byID(t, c.s); ps[c.list].Window != c.b.Window || ps[c.list].W != c.lastWidth || ps[c.list].H != h || ps[c.agents.ID].H != 6 {
		t.Fatalf("the column is list %+v over agents %+v, want it beside %s, %d wide and the list %d high", ps[c.list], ps[c.agents.ID], c.b.ID, c.lastWidth, h)
	}
	c.settle()
	c.since("into a fitted window", at, "list", "focus-out", "focus-in", fmt.Sprintf("size-%dx%d", c.lastWidth, h))
	c.since("into a fitted window", at, "agents", fmt.Sprintf("size-%dx6", c.lastWidth))
}

// With two clients of different sizes attached, as when one is on
// another machine over ssh and the other was left open here, each window
// keeps the size of the client that last showed it. The list moving into
// one that the other client showed last would be resized with it, and
// draw again. Fitted first, the window has the size of the one shown, and
// neither pane of the column hears of a resize.
func TestAMoveWithTwoClientsReportsNoSize(t *testing.T) {
	c := newColumn(t)
	c.lastWidth = 40
	c.move(c.b, false)
	c.move(c.a, false)
	c.settle()
	// A second, smaller client attaches and types, and the window shown
	// follows it. b's window was last shown to the first.
	shown := windowSize(t, c.s, c.list)
	c.term.Must("new-session", "-d", "-s", "far", "-x", "170", "-y", "44", "env", "-u", "TMUX", "tmux", "-S", c.sock.Path, "attach-session", "-t", "=ov")
	tmuxtest.Wait(t, "the second client to attach", func() (bool, string) {
		out, _ := c.sock.Run("list-clients", "-F", "#{client_tty}")
		return len(strings.Fields(out)) == 2, out
	})
	c.term.Must("send-keys", "-t", "=far:", "x")
	tmuxtest.Wait(t, "the window shown to follow the second client", func() (bool, string) {
		now := windowSize(t, c.s, c.list)
		return now != shown && strings.HasPrefix(now, "170x"), now
	})
	if err := c.s.Resize(c.agents.ID, "6"); err != nil {
		t.Fatal(err)
	}
	at := c.settle()
	h := byID(t, c.s)[c.list].H
	if stale, due := windowSize(t, c.s, c.b.ID), windowSize(t, c.s, c.list); stale == due {
		t.Fatalf("b's window, not shown, is %s already", due)
	}

	if err := c.s.FitWindow(c.b.ID); err != nil {
		t.Fatal(err)
	}
	c.move(c.b, false)
	if ps := byID(t, c.s); ps[c.list].Window != c.b.Window || ps[c.list].W != c.lastWidth || ps[c.list].H != h || ps[c.agents.ID].H != 6 {
		t.Fatalf("the column is list %+v over agents %+v, want it beside %s, %d wide and the list %d high", ps[c.list], ps[c.agents.ID], c.b.ID, c.lastWidth, h)
	}
	c.settle()
	c.since("with two clients", at, "list", "focus-out", "focus-in", fmt.Sprintf("size-%dx%d", c.lastWidth, h))
	c.since("with two clients", at, "agents", fmt.Sprintf("size-%dx6", c.lastWidth))
}

// A move that fails halfway leaves none of its empty panes behind:
// whether it is the swap that fails, with both of them made, or the
// second of them that has no room, with the first made.
func TestAMoveThatFailsLeavesNoEmptyPane(t *testing.T) {
	s := testServer(t)
	run := must(t)
	list := strings.TrimSpace(run(s.run("new-session", "-d", "-s", "ov", "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "sleep 300")))
	agents, err := s.Under(list, 6, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	target, err := s.Spawn("ov", "", nil, "sleep", "300")
	if err != nil {
		t.Fatal(err)
	}
	all := func() string {
		return strings.Join(strings.Fields(run(s.run("list-panes", "-a", "-F", "#{pane_id}:#{window_id}:#{pane_width}x#{pane_height}"))), " ")
	}
	before := all()
	// The pane to carry is not there, so the swap fails.
	if err := s.Move(list, target.ID, "40", Carried{Pane: "%999", Lines: 6}); err == nil {
		t.Fatal("a move that carries a pane that is not there succeeded")
	}
	if after := all(); after != before {
		t.Fatalf("the swap failed: the panes were %s, and are %s", before, after)
	}
	// A window two lines high has room for the column and none to split it.
	run(s.run("resize-window", "-t", target.Window, "-y", "2"))
	before = all()
	if err := s.Move(list, target.ID, "40", Carried{Pane: agents.ID, Lines: 6}); err == nil {
		t.Fatal("a move into a window with no room for the carried pane succeeded")
	}
	if after := all(); after != before {
		t.Fatalf("the second split failed: the panes were %s, and are %s", before, after)
	}
	// Follow makes the same two panes, and leaves none either.
	if err := s.Follow(list, target.ID, "40", Carried{Pane: agents.ID, Lines: 6}); err == nil {
		t.Fatal("following into a window with no room for the carried pane succeeded")
	}
	if after := all(); after != before {
		t.Fatalf("following, the second split failed: the panes were %s, and are %s", before, after)
	}
	run(s.run("resize-window", "-t", target.Window, "-y", "50"))
	before = all()
	if err := s.Follow(list, target.ID, "40", Carried{Pane: "%999", Lines: 6}); err == nil {
		t.Fatal("following with a pane that is not there succeeded")
	}
	if after := all(); after != before {
		t.Fatalf("following, the swap failed: the panes were %s, and are %s", before, after)
	}
}

// With no pane to carry, the list is joined into its place in one tmux
// command. With one, the column is made of two empty panes, the second
// split off whichever the first made, and the two change places with
// them in one more command, which shows the window and closes the empty
// panes. The pane with the keyboard is the one made active. The window
// is shown through the client of target's session typed in last, and
// selected when no client shows that session.
func TestMoveRunsTheSwapsAsOneCommand(t *testing.T) {
	var got []string
	clients := ""
	s := Server{run: func(args ...string) (string, error) {
		switch args[0] {
		case "list-clients":
			return clients, nil
		case "split-window":
			got = append(got, strings.Join(args, " "))
			return "%8\n%9\n", nil
		}
		got = append(got, strings.Join(args, " "))
		return "", nil
	}}
	cells := "split-window -h -b -f -l 40 -t %5 -P -F #{pane_id}  ; split-window -d -v -l 6 -P -F #{pane_id} "
	swaps := "swap-pane -d -s %2 -t %9 ; swap-pane -d -s %0 -t %8 ; "
	for _, c := range []struct {
		clients string
		with    Carried
		want    []string
	}{
		{"", Carried{}, []string{"join-pane -d -h -b -f -l 40 -s %0 -t %5 ; select-pane -t %0 ; select-window -t %0"}},
		{"", Carried{Pane: "%2", Lines: 6}, []string{cells,
			swaps + "select-pane -t %0 ; select-window -t %0 ; kill-pane -t %8 ; kill-pane -t %9"}},
		{"", Carried{Pane: "%2", Lines: 6, Focus: true}, []string{cells,
			swaps + "select-pane -t %2 ; select-window -t %2 ; kill-pane -t %8 ; kill-pane -t %9"}},
		{"20\t/dev/ttys1\n30\t/dev/ttys2\n10\t/dev/ttys3", Carried{},
			[]string{"join-pane -d -h -b -f -l 40 -s %0 -t %5 ; select-pane -t %0 ; switch-client -c /dev/ttys2 -t %0"}},
		{"30\t/dev/ttys1\n20\t/dev/ttys2", Carried{Pane: "%2", Lines: 6, Focus: true}, []string{cells,
			swaps + "select-pane -t %2 ; switch-client -c /dev/ttys1 -t %2 ; kill-pane -t %8 ; kill-pane -t %9"}},
	} {
		got, clients = nil, c.clients
		if err := s.Move("%0", "%5", "40", c.with); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("Move with %+v and clients %q ran %q, %v, want %q", c.with, c.clients, got, err, c.want)
		}
	}
}

// Follow selects no pane and no window, and neither of its empty panes
// takes the focus. So each split is a command of its own, the second
// naming the pane the first made, and the swaps are one more, which closes
// the empty panes. Whether the carried pane had the keyboard changes
// nothing.
func TestFollowSelectsNothing(t *testing.T) {
	var got []string
	next := 8
	s := Server{run: func(args ...string) (string, error) {
		got = append(got, strings.Join(args, " "))
		if args[0] == "split-window" {
			next++
			return fmt.Sprintf("%%%d\n", next-1), nil
		}
		return "", nil
	}}
	cells := []string{"split-window -d -h -b -f -l 40 -t %5 -P -F #{pane_id} ", "split-window -d -v -l 6 -t %8 -P -F #{pane_id} ",
		"swap-pane -d -s %2 -t %9 ; swap-pane -d -s %0 -t %8 ; kill-pane -t %8 ; kill-pane -t %9"}
	for _, c := range []struct {
		with Carried
		want []string
	}{
		{Carried{}, []string{"join-pane -d -h -b -f -l 40 -s %0 -t %5"}},
		{Carried{Pane: "%2", Lines: 6}, cells},
		{Carried{Pane: "%2", Lines: 6, Focus: true}, cells},
	} {
		got, next = nil, 8
		if err := s.Follow("%0", "%5", "40", c.with); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("Follow with %+v ran %q, %v, want %q", c.with, got, err, c.want)
		}
	}
}
