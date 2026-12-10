package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"overview/internal/fleet"
)

// writePast writes conversation id's transcript under m's home: a prompt
// in dir and then title, last written at.
func writePast(t *testing.T, m model, id, dir, title string, at time.Time) {
	t.Helper()
	path := filepath.Join(m.home.Dir, "projects", "-p", id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"type":"user","entrypoint":"cli","timestamp":"2026-12-01T10:00:00Z","cwd":%q,"message":{"role":"user","content":"go"}}`+"\n"+
		`{"type":"ai-title","aiTitle":%q}`+"\n", dir, title)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func pastIDs(rs []taskRow) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.past.SessionID)
	}
	return out
}

// resumeModel is a staged model with one session, s1, running, and three
// past conversations: s1's own, old in app/sub, and older in lib. app is
// a repo, so its root is app.
func resumeModel(t *testing.T, f *fakeMux) (m model, app, sub string) {
	t.Helper()
	m = stagedModel(t, f, row("s1", "red", "auth", 11))
	m.home.Claude = "claude"
	app = t.TempDir()
	sub, lib := filepath.Join(app, "sub"), t.TempDir()
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	m.deps.exists = func(p string) bool { return p == filepath.Join(app, ".jj") }
	at := time.Now().Add(-time.Hour)
	writePast(t, m, "s1", app, "auth", at)
	writePast(t, m, "old", sub, "fix the parser", at.Add(-time.Hour))
	writePast(t, m, "older", lib, "write the docs", at.Add(-2*time.Hour))
	return m, app, sub
}

func TestRListsPastConversationsButNotRunningOnes(t *testing.T) {
	f := newFakeMux()
	m, _, _ := resumeModel(t, f)
	m = pressSettled(t, m, "R")
	if !m.taskPick.open || !m.taskPick.resume || !f.zoomed("%0") {
		t.Fatalf("open %v resume %v zoomed %v", m.taskPick.open, m.taskPick.resume, f.zoomed("%0"))
	}
	if got := pastIDs(m.taskList().rows); !slices.Equal(got, []string{"old", "older"}) {
		t.Fatalf("offered %v", got)
	}
	text := ansi.Strip(m.View())
	if !strings.Contains(text, "fix the parser") || !strings.Contains(text, "write the docs") || strings.Contains(text, "auth\n") {
		t.Fatalf("the picker:\n%s", text)
	}
	if foot := ansi.Strip(m.footer()); !strings.Contains(foot, "resume a session") || !strings.Contains(foot, "enter resume") {
		t.Fatalf("footer %q", foot)
	}
	m = pressSettled(t, m, typed("docs")...)
	if got := pastIDs(m.taskList().rows); !slices.Equal(got, []string{"older"}) {
		t.Fatalf("after typing, offered %v", got)
	}
	m = pressSettled(t, m, "esc")
	if m.taskPick.open || f.zoomed("%0") || len(f.spawned) != 0 {
		t.Fatalf("after esc: open %v zoomed %v spawned %v", m.taskPick.open, f.zoomed("%0"), f.spawned)
	}
}

func TestEnterResumesInItsDirectoryAndIsAdopted(t *testing.T) {
	f := newFakeMux()
	m, app, sub := resumeModel(t, f)
	m = pressSettled(t, m, "R", "enter")
	if len(f.spawned) != 1 || m.taskPick.open {
		t.Fatalf("spawned %+v, open %v", f.spawned, m.taskPick.open)
	}
	call := f.spawned[0]
	if call.dir != sub || call.session != "ov" || !slices.Equal(call.command, []string{"claude", "--resume", "old"}) ||
		!slices.Equal(call.env, m.home.ClaudeEnv()) {
		t.Fatalf("spawned %+v", call)
	}
	opened := m.opened
	if got := f.panes[f.find(opened.ID)].Project; got != app {
		t.Fatalf("the window's project is %q, want %s", got, app)
	}
	if !f.staged(opened.ID) || f.zoomed("%0") {
		t.Fatalf("list in %s, zoomed %v, want beside %s", f.stage(), f.zoomed("%0"), opened.ID)
	}
	// Once claude lists it, the cursor moves onto it.
	r := in(sub, row("old", "fixer", "fix the parser", 19))
	m, cmd := step(m, m.rowsMsg([]fleet.Row{m.in.Rows[0], r}, map[int]string{11: "ttys011", 19: opened.TTY}, nil, nil))
	m = settle(t, m, cmd)
	if m.sel != "old" || m.opened.ID != "" {
		t.Fatalf("sel %s, opened %v", m.sel, m.opened)
	}
}

// A conversation that started running after the picker read it is not
// resumed again: enter goes to it.
func TestEnterOnAConversationThatStartedGoesToIt(t *testing.T) {
	f := newFakeMux()
	m, _, sub := resumeModel(t, f)
	m = pressSettled(t, m, "R")
	r := in(sub, row("old", "fixer", "fix the parser", 12))
	f.add("ov", "ttys012")
	m, cmd := step(m, m.rowsMsg([]fleet.Row{m.in.Rows[0], r}, map[int]string{11: "ttys011", 12: "ttys012"}, nil, nil))
	m = settle(t, m, cmd)
	m = pressSettled(t, m, "enter")
	if len(f.spawned) != 0 || m.sel != "old" || m.taskPick.open || !strings.Contains(m.note, "running already") {
		t.Fatalf("spawned %v, sel %s, open %v, note %q", f.spawned, m.sel, m.taskPick.open, m.note)
	}
}

func TestResumeRows(t *testing.T) {
	pasts := []fleet.Past{
		{SessionID: "a", Cwd: "/code/app", Title: "auth: login"},
		{SessionID: "b", Cwd: "/code/lib", LastPrompt: "write the docs"},
		{SessionID: "c", Cwd: "/code/app/sub", Title: "Parser"},
	}
	for _, c := range []struct {
		query string
		want  []string
	}{
		{"", []string{"a", "b", "c"}},
		{"app", []string{"a", "c"}},
		{"PARSER", []string{"c"}},
		{"docs lib", []string{"b"}},
		{"login lib", nil},
	} {
		if got := pastIDs(resumeRows(pasts, c.query, func(d string) string { return d })); !slices.Equal(got, c.want) {
			t.Errorf("%q: %v, want %v", c.query, got, c.want)
		}
	}
	if l := resumeListOf(pasts, false, "", nil); l.note != "reading…" || l.rows != nil {
		t.Errorf("before the read: %+v", l)
	}
	if l := resumeListOf(nil, true, "", nil); l.note != "No past conversations to resume." {
		t.Errorf("with none: %+v", l)
	}
	if l := resumeListOf(pasts, true, "zzz", func(d string) string { return d }); l.note != "Nothing matches." {
		t.Errorf("with no match: %+v", l)
	}
}
