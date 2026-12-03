package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"overview/internal/fleet"
	"overview/internal/tmux"
)

// named is a session in /w/p its owner called title, started at start.
func named(id, title string, pid int, start int64) fleet.Row {
	r := in("/w/p", row(id, id, title, pid))
	r.Named = true
	r.StartedAt = start
	return r
}

// groupedRows are one ungrouped session, two in auth and one in billing,
// and a session whose title Claude Code generated that reads like a
// group's.
func groupedRows() []fleet.Row {
	generated := in("/w/p", row("gen", "gen", "auth: made up", 15))
	generated.StartedAt = 6
	plain := in("/w/p", row("plain", "plain", "plain", 11))
	plain.StartedAt = 5
	return []fleet.Row{
		plain, generated,
		named("tokens", "auth: tokens", 12, 4),
		named("login", "auth: login", 13, 3),
		named("inv", "billing: invoices", 14, 2),
	}
}

func authKey() string { return groupKey("/w/p", "auth") }

func keysOf(es []entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.key())
	}
	return out
}

// projectKeys are the keys of the project's entries, in order.
func projectKeys(m model) []string {
	for _, s := range m.sections() {
		if !s.Away && !s.Agents {
			return keysOf(s.Entries)
		}
	}
	return nil
}

func listText(m model) []string {
	lines, _ := m.projectLines(m.sections(), m.marked(m.sections()))
	for i := range lines {
		lines[i] = dropBar(strings.TrimRight(ansi.Strip(lines[i]), " "))
	}
	return lines
}

func TestAProjectListsUngroupedThenGroupsThenTerminals(t *testing.T) {
	term := tmux.Pane{ID: "%9", Session: "ov", Window: "@4", Project: "/w/p", Command: "node", Path: "/w/p/web"}
	secs := present(listWorld(groupedRows(), []tmux.Pane{term}, nil, nil), "")
	want := []string{
		"project:/w/p", "gen", "plain",
		authKey(), "tokens", "login",
		groupKey("/w/p", "billing"), "inv",
		"@4",
	}
	if got := keysOf(secs[0].Entries); !slices.Equal(got, want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
	if secs[0].Sessions != 5 {
		t.Fatalf("the project counts %d sessions", secs[0].Sessions)
	}
}

func TestAGroupedRowShowsTheRestOfItsName(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	text := strings.Join(listText(m), "\n")
	for _, want := range []string{"▾ auth", "  ○ tokens", "  ○ login", "▾ billing", "  ○ invoices", "○ auth: made up", "○ plain"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "auth: tokens") || strings.Contains(text, "billing: invoices") {
		t.Errorf("a grouped row repeats its group:\n%s", text)
	}
	if !strings.Contains(text, "2 sessions") {
		t.Errorf("the heading does not count its sessions:\n%s", text)
	}
}

func TestTheAgentsKeepTheFullTitleAndNeverFold(t *testing.T) {
	rows := groupedRows()
	open := agentLines(newTestModel(t, rows...))
	m := newTestModel(t, rows...)
	m.sel = authKey()
	m, _ = press(m, "z")
	if !m.folds[authKey()] {
		t.Fatal("z did not fold the group")
	}
	if got := agentLines(m); !slices.Equal(got, open) {
		t.Fatalf("folding changed the agents:\n%v\n%v", got, open)
	}
	if !slices.ContainsFunc(open, func(l string) bool { return strings.Contains(l, "auth: tokens") }) {
		t.Fatalf("the agents list does not show full titles: %v", open)
	}
}

func agentLines(m model) []string {
	var out []string
	for _, e := range agentEntries(m.sections()) {
		out = append(out, strings.TrimRight(ansi.Strip(m.entryLine(e, unmarked)), " "))
	}
	return out
}

func TestZFoldsTheGroupTheCursorIsIn(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	m.sel = "login"
	m, _ = press(m, "z")
	if m.sel != authKey() {
		t.Fatalf("the cursor is on %q, want the heading", m.sel)
	}
	want := []string{"project:/w/p", "gen", "plain", authKey(), groupKey("/w/p", "billing"), "inv"}
	if got := projectKeys(m); !slices.Equal(got, want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
	m, _ = press(m, "z")
	if m.sel != authKey() || len(projectKeys(m)) != 8 {
		t.Fatalf("z on the heading: cursor %q, entries %v", m.sel, projectKeys(m))
	}
}

func TestEnterOnAHeadingFoldsAndUnfolds(t *testing.T) {
	for _, key := range []string{"enter", "l", "tab"} {
		m := newTestModel(t, groupedRows()...)
		m.sel = authKey()
		if h := m.enterHint(m.mustSelected()); h[0].label != "fold" {
			t.Fatalf("hint %v", h)
		}
		m, _ = press(m, key)
		if !m.folds[authKey()] || m.sel != authKey() {
			t.Fatalf("%s: folds %v, cursor %q", key, m.folds, m.sel)
		}
		if h := m.enterHint(m.mustSelected()); h[0].label != "unfold" {
			t.Fatalf("hint %v", h)
		}
		m, _ = press(m, key)
		if m.folds[authKey()] {
			t.Fatalf("%s did not unfold", key)
		}
	}
}

func (m model) mustSelected() entry {
	e, _, _ := m.selected(m.ordered())
	return e
}

func TestZOutsideAGroupSaysSo(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	m.sel = "plain"
	m, _ = press(m, "z")
	if len(m.folds) != 0 || m.sel != "plain" || !strings.Contains(m.note, "z folds a group") {
		t.Fatalf("folds %v, cursor %q, note %q", m.folds, m.sel, m.note)
	}
}

func TestAFoldedHeadingCountsItsSessionsAndWhatNeedsYou(t *testing.T) {
	rows := groupedRows()
	rows[2].LastReply = "Which one?"
	m := newTestModel(t, rows...)
	m.sel = authKey()
	line := func() string {
		for _, l := range listText(m) {
			if strings.Contains(l, "auth") && strings.ContainsAny(l, "▾▸") {
				return l
			}
		}
		return ""
	}
	if l := line(); !strings.Contains(l, "2 sessions") || strings.Contains(l, "waiting") {
		t.Fatalf("open: %q", l)
	}
	m, _ = press(m, "z")
	if l := line(); !strings.HasPrefix(l, "▸ auth") || !strings.Contains(l, "1 waiting · 2 sessions") {
		t.Fatalf("folded: %q", l)
	}
	// The project's rule still counts the folded sessions.
	if l := listText(m)[0]; !strings.Contains(l, "5 sessions") {
		t.Fatalf("project rule %q", l)
	}
}

func TestJWalksOntoGroupHeadings(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	m.sel = "plain"
	m, _ = press(m, "j")
	if m.sel != authKey() {
		t.Fatalf("cursor %q", m.sel)
	}
	m, _ = press(m, "j", "j", "j")
	if m.sel != groupKey("/w/p", "billing") {
		t.Fatalf("cursor %q", m.sel)
	}
}

func TestHeadingsAreNotWhereTheCursorLandsWhenItsEntryGoes(t *testing.T) {
	old := flatten(present(listWorld(groupedRows(), nil, nil, nil), ""))
	// "inv" is the only session of billing, and the project's last entry:
	// with it gone the cursor goes to the entry before it that it can
	// land on, not to billing's heading.
	rest := groupedRows()[:4]
	now := flatten(present(listWorld(rest, nil, nil, nil), ""))
	if key, ok := nearKey(old, now, "inv"); !ok || key != "login" {
		t.Fatalf("cursor goes to %q, %v", key, ok)
	}
	// Alone in its group, a session leaves the heading behind, and the
	// cursor still goes to a session.
	only := []fleet.Row{groupedRows()[0], groupedRows()[4]}
	now = flatten(present(listWorld(only, nil, nil, nil), ""))
	if key, ok := nearKey(old, now, "login"); !ok || landing(entryByKey(now, key)) == false {
		t.Fatalf("cursor goes to %q, %v", key, ok)
	}
	if !landing(entry{kind: sessionEntry}) || landing(entry{kind: groupEntry}) {
		t.Fatal("landing")
	}
}

func entryByKey(es []entry, key string) entry {
	for _, e := range es {
		if e.key() == key {
			return e
		}
	}
	return entry{}
}

func TestASearchIgnoresFoldsAndShowsTheHeadingOfWhatItFinds(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	m.sel = authKey()
	m, _ = press(m, "z")
	m, _ = press(m, append([]string{"/"}, typed("tokens")...)...)
	want := []string{"project:/w/p", authKey(), "tokens"}
	if got := projectKeys(m); !slices.Equal(got, want) {
		t.Fatalf("entries %v, want %v", got, want)
	}
	if l := strings.Join(listText(m), "\n"); !strings.Contains(l, "▾ auth") || !strings.Contains(l, "1 of 2 sessions") {
		t.Fatalf("heading under a search:\n%s", l)
	}
	m, _ = press(m, "esc", "esc")
	if !m.folds[authKey()] || slices.Contains(projectKeys(m), "tokens") {
		t.Fatalf("the fold was lost: %v", projectKeys(m))
	}
}

func TestZDuringASearchChangesNothing(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	m, _ = press(m, append([]string{"/"}, typed("auth")...)...)
	m, _ = press(m, "enter") // acts on the match and clears the search
	m, _ = press(m, append([]string{"/"}, typed("auth")...)...)
	m.filtering = false
	m.sel = authKey()
	m, _ = press(m, "z")
	if len(m.folds) != 0 || !strings.Contains(m.note, "search") {
		t.Fatalf("folds %v, note %q", m.folds, m.note)
	}
}

func TestNextWaitingOpensAFoldedGroup(t *testing.T) {
	rows := groupedRows()
	rows[3].LastReply = "Which one?" // login
	m := newTestModel(t, rows...)
	m.sel = authKey()
	m, _ = press(m, "z")
	m, _ = press(m, "n")
	if m.sel != "login" || m.folds[authKey()] {
		t.Fatalf("cursor %q, folds %v", m.sel, m.folds)
	}
	if !slices.Contains(projectKeys(m), "login") {
		t.Fatal("the session is not listed")
	}
}

func TestAnAgentsEntryLeavesItsFoldedGroupAndTheHeadingEchoesIt(t *testing.T) {
	rows := groupedRows()
	// The oldest activity puts it last among the agents.
	rows[4].Since = t0.Add(-time.Hour)
	for i := range rows[:4] {
		rows[i].Since = t0
	}
	m := newTestModel(t, rows...)
	billing := groupKey("/w/p", "billing")
	m.sel = billing
	m, _ = press(m, "z")
	m, _ = press(m, "G")
	if e := m.mustSelected(); e.alias != agentsPrefix || e.sess.SessionID != "inv" {
		t.Fatalf("cursor on %q", m.sel)
	}
	if !m.folds[billing] || slices.Contains(projectKeys(m), "inv") {
		t.Fatal("the group opened")
	}
	if mk := m.marked(m.sections()); mk.of(billing) != echoRow {
		t.Fatalf("the heading is not echoed: %+v", mk)
	}
}

func TestAClickOnAnAgentsEntryLeavesItsFoldedGroup(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	m.sel = authKey()
	m, _ = press(m, "z")
	var y int
	for i, o := range m.shownColumn().owners {
		if o == agentsPrefix+"/tokens" {
			y = i
		}
	}
	if y == 0 {
		t.Fatal("the agent is not drawn")
	}
	m, _ = mouseClick(m, 5, y)
	if m.sel != agentsPrefix+"/tokens" || !m.folds[authKey()] {
		t.Fatalf("cursor %q, folds %v", m.sel, m.folds)
	}
}

func TestCrossingFromAnAgentOfAFoldedGroupLandsOnItsHeading(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	m.sel = authKey()
	m, _ = press(m, "z")
	m.sel = agentsPrefix + "/tokens"
	es := m.ordered()
	_, i, _ := m.selected(es)
	if key, ok := across(es, i, false); !ok || key != authKey() {
		t.Fatalf("across gives %q, %v", key, ok)
	}
	if !m.folds[authKey()] {
		t.Fatal("the group opened")
	}
}

func TestGroupHeadingsDoNotCountAsMatches(t *testing.T) {
	secs := present(listWorld(groupedRows(), nil, nil, nil), "auth")
	if n := matches(secs); n != 3 {
		t.Fatalf("%d matches", n)
	}
}

// dropBar is a line without its first column, where the cursor's bar goes.
func dropBar(l string) string { return string([]rune(l)[1:]) }

func TestEnterOnAMatchInAFoldedGroupOpensTheGroup(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	m.sel = authKey()
	m, _ = press(m, "z")
	m, _ = press(m, append([]string{"/"}, typed("tokens")...)...)
	m, _ = press(m, "enter")
	if m.sel != "tokens" || m.folds[authKey()] || !slices.Contains(projectKeys(m), "tokens") {
		t.Fatalf("cursor %q, folds %v", m.sel, m.folds)
	}
}

func TestClearingASearchLeavesTheCursorOnAFoldedGroupsHeading(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	m.sel = authKey()
	m, _ = press(m, "z")
	m, _ = press(m, append([]string{"/"}, typed("tokens")...)...)
	if m.sel != "tokens" {
		t.Fatalf("cursor %q", m.sel)
	}
	m, _ = press(m, "esc")
	if m.sel != authKey() {
		t.Fatalf("cursor %q", m.sel)
	}
}

func TestAHelpLineForFoldingFits(t *testing.T) {
	left, right := helpSections()
	found := false
	for _, s := range append(left, right...) {
		for _, e := range s.entries {
			found = found || e.keys == "z"
		}
	}
	if !found {
		t.Fatal("the help does not list z")
	}
}

// refreshRows is a refresh that finds rows.
func refreshRows(m model, rows []fleet.Row) model {
	ttys := map[int]string{}
	for _, r := range rows {
		ttys[r.PID] = "ttys" + string(rune('0'+r.PID%10))
	}
	return update(m, rowsMsg{rows: rows, ttys: ttys})
}

// renamed is groupedRows with the plain session named into auth.
func renamed() []fleet.Row {
	rows := groupedRows()
	rows[0].Title, rows[0].Named = "auth: plain", true
	return rows
}

func TestARenameIntoAFoldedGroupMovesTheCursorToItsHeading(t *testing.T) {
	for _, blurred := range []bool{false, true} {
		m := newTestModel(t, groupedRows()...)
		m.sel = authKey()
		m, _ = press(m, "z")
		m.sel, m.blurred = "plain", blurred
		m = refreshRows(m, renamed())
		if m.sel != authKey() {
			t.Fatalf("blurred %v: cursor on %q", blurred, m.sel)
		}
	}
}

func TestAFoldGoesWithItsGroup(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	m.sel = authKey()
	m, _ = press(m, "z")
	m = refreshRows(m, groupedRows()[:2]) // no auth sessions left
	if len(m.folds) != 0 {
		t.Fatalf("folds %v", m.folds)
	}
	m = refreshRows(m, renamed())
	if !slices.Contains(projectKeys(m), "plain") {
		t.Fatalf("a new auth group starts folded: %v", projectKeys(m))
	}
}

func TestAProjectOfFoldedGroupsHasWhereTheCursorLands(t *testing.T) {
	rows := []fleet.Row{named("tokens", "auth: tokens", 12, 4), named("inv", "billing: invoices", 14, 2)}
	m := newTestModel(t, rows...)
	m.sel = authKey()
	m, _ = press(m, "z")
	m.sel = groupKey("/w/p", "billing")
	m, _ = press(m, "z")
	m, _ = press(m, "G", "g")
	if m.sel != authKey() {
		t.Fatalf("g went to %q", m.sel)
	}
}

func TestTheCursorLostInAProjectGoesToItsFoldedGroup(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	m.sel = authKey()
	m, _ = press(m, "z")
	m.sel = "plain"
	m = refreshRows(m, slices.DeleteFunc(groupedRows(), func(r fleet.Row) bool { return r.SessionID == "plain" || r.SessionID == "gen" }))
	if m.sel != authKey() && m.sel != groupKey("/w/p", "billing") {
		t.Fatalf("cursor on %q", m.sel)
	}
}

func TestStandingInOnAHeadingDropsAPendingStop(t *testing.T) {
	m := newTestModel(t, groupedRows()...)
	m.sel = authKey()
	m, _ = press(m, "z")
	m.sel, m.confirm = "plain", "plain"
	m = refreshRows(m, renamed())
	if m.sel != authKey() || m.confirm != "" {
		t.Fatalf("cursor %q, confirm %q", m.sel, m.confirm)
	}
}
