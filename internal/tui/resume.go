package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"overview/internal/fleet"
	"overview/internal/world"
)

// The resume picker is R in the list. It is the task picker with past
// conversations for rows: the conversations of this home that no session
// runs now, newest first, as fleet.Pasts reads them. enter resumes the
// selected one by its id in a pane of overview's tmux, in the directory
// it ran in, the way c starts a session, so the stage shows it and the
// cursor goes to it once claude lists it.

// pastsMsg answers pastsCmd, with the project root of each
// conversation's directory.
type pastsMsg struct {
	pasts []fleet.Past
	roots roots
}

// pastsCmd reads the conversations that can be resumed with read, as
// fleet.Home.Pasts does, leaving out the sessions in running, and finds
// the roots of their directories with exists and resolve.
func pastsCmd(read func(func(string) bool, int) []fleet.Past, exists func(string) bool, resolve func(string) string, running map[string]bool) tea.Cmd {
	return func() tea.Msg {
		pasts := read(func(id string) bool { return running[id] }, fleet.PastLimit)
		dirs := make([]string, len(pasts))
		for i, p := range pasts {
			dirs[i] = p.Cwd
		}
		return pastsMsg{pasts, findRoots(exists, resolve, dirs...)}
	}
}

// runningIDs are the sessions the World has, the orchestrator aside,
// which a resume must not start a second time.
func runningIDs(w *world.World) map[string]bool {
	ids := make(map[string]bool, len(w.Sessions))
	for id := range w.Sessions {
		ids[id] = true
	}
	return ids
}

// openResume opens the resume picker and reads what it offers.
func (m model) openResume() (model, tea.Cmd) {
	m, zoom := m.openPicker(taskPick{open: true, resume: true})
	return m, tea.Batch(zoom, pastsCmd(m.home.Pasts, m.deps.exists, m.deps.resolve, runningIDs(m.world())))
}

// resumeRows are the conversations in pasts that match every word of
// query, on what the picker calls them, their directory as short shows
// it, and their last prompt, in the order pasts has them.
func resumeRows(pasts []fleet.Past, query string, short func(string) string) []taskRow {
	words := strings.Fields(strings.ToLower(query))
	var out []taskRow
	for _, p := range pasts {
		if matchFields(words, p.Label(), short(p.Cwd), p.LastPrompt) {
			out = append(out, taskRow{past: p})
		}
	}
	return out
}

// resumeListOf is what the resume picker shows: read says pasts has
// landed.
func resumeListOf(pasts []fleet.Past, read bool, query string, short func(string) string) taskList {
	if !read {
		return taskList{note: "reading…"}
	}
	l := taskList{rows: resumeRows(pasts, query, short)}
	switch {
	case len(pasts) == 0:
		l.note = "No past conversations to resume."
	case len(l.rows) == 0:
		l.note = "Nothing matches."
	}
	return l
}

// resumeEnter resumes the selected conversation and closes the picker. A
// session that has started since the picker opened is not resumed again:
// the cursor goes to it instead.
func (m model) resumeEnter() (model, tea.Cmd) {
	l := m.taskList()
	j := m.taskSel(l)
	if j < 0 {
		return m.say("no conversation to resume"), nil
	}
	p, root := l.rows[j].past, m.taskPick.roots[l.rows[j].past.Cwd]
	m.taskPick = taskPick{}
	m, zoom := m.syncZoom()
	if s := m.world().Sessions[p.SessionID]; s != nil {
		m.sel = s.SessionID
		m = m.reveal(entry{kind: sessionEntry, sess: s})
		return m.say(s.Label() + " is running already"), zoom
	}
	m, cmd := m.resume(p, root)
	return m, tea.Batch(zoom, cmd)
}

// resume runs claude --resume on p in the directory it ran in, in a
// window of its own for the project at root, that the stage shows until
// the session joins the list, as start does for a new one.
func (m model) resume(p fleet.Past, root string) (model, tea.Cmd) {
	if m.mux == nil {
		return m.say("sessions start only inside overview's tmux"), nil
	}
	label := p.Label()
	return m.say("resuming " + label + "…").startPane(spawn{kind: spawnSession, name: label,
		session: m.session, dir: p.Cwd, root: root, env: m.claudeEnv(), command: m.home.ResumeArgs(p.SessionID)})
}

// pastLines is one conversation in the resume picker: what it is called,
// wrapped to show all of it, and under that its directory and how long
// ago it was last written, with that time at the right.
func (m model) pastLines(p fleet.Past, selected bool) []string {
	const indent = "  "
	w := m.contentWidth() - len(indent)
	title := []string{p.Label()}
	if w > 0 {
		title = wrap(p.Label(), w)
	}
	var out []string
	for _, t := range title {
		out = append(out, m.line([]seg{{indent, dim}, {t, fg(pal.Text)}}, nil, false, cursorIf(selected)))
	}
	ago := []seg{{m.ago(p.Modified), dim}}
	dir := keepEnd(m.short(p.Cwd), max(w-segsWidth(ago)-1, 1))
	return append(out, m.line([]seg{{indent, dim}, {dir, dim}}, ago, false, cursorIf(selected)))
}
