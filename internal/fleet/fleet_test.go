package fleet

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestApplyFollowsATurn(t *testing.T) {
	t0 := time.Date(2026, 10, 7, 12, 0, 0, 0, time.UTC)
	steps := []struct {
		ev      HookEvent
		want    State
		changed bool
	}{
		{HookEvent{Name: "SessionStart"}, Idle, true},
		{HookEvent{Name: "UserPromptSubmit", Prompt: "fix  the\nparser"}, Working, true},
		{HookEvent{Name: "PostToolUse"}, Working, false},
		{HookEvent{Name: "Notification", NotificationType: "permission_prompt", Message: "Claude needs your permission"}, Blocked, true},
		{HookEvent{Name: "PostToolUse"}, Working, true},
		{HookEvent{Name: "Stop"}, Idle, true},
		{HookEvent{Name: "Notification", NotificationType: "idle_prompt"}, Idle, false},
		{HookEvent{Name: "SessionEnd"}, Ended, true},
	}
	var s Session
	for i, step := range steps {
		step.ev.SessionID = "abc"
		now := t0.Add(time.Duration(i) * time.Minute)
		next, changed := Apply(s, step.ev, now)
		if next.State != step.want || changed != step.changed {
			t.Fatalf("step %d (%s): got %s changed=%v, want %s changed=%v",
				i, step.ev.Name, next.State, changed, step.want, step.changed)
		}
		if changed && next.State != s.State && !next.Since.Equal(now) {
			t.Fatalf("step %d: Since not moved on a state change", i)
		}
		if next.State != Blocked && next.Reason != "" {
			t.Fatalf("step %d: reason %q outlived the block", i, next.Reason)
		}
		s = next
	}
}

// The transcript path in the payload is all that names a session's home.
func TestHookWritesOnlyUnderItsOwnHome(t *testing.T) {
	kira, seeq := Home{Dir: t.TempDir()}, Home{Dir: t.TempDir()}
	path := filepath.Join(kira.Dir, "projects", "-x", "s1.jsonl")
	Hook(strings.NewReader(`{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"/x","prompt":"hello","transcript_path":"` + path + `"}`))
	Hook(strings.NewReader(`{"hook_event_name":"Stop","session_id":"s1","agent_id":"sub","transcript_path":"` + path + `"}`))

	got := kira.Sessions()["s1"]
	if got.State != Working {
		t.Fatalf("unexpected record: %+v", got)
	}
	if n := len(seeq.Sessions()); n != 0 {
		t.Fatalf("other home has %d sessions", n)
	}
	// With no transcript, or one outside a projects directory, there is no
	// home to write to.
	Hook(strings.NewReader(`{"hook_event_name":"UserPromptSubmit","session_id":"s2","prompt":"lost"}`))
	Hook(strings.NewReader(`{"hook_event_name":"UserPromptSubmit","session_id":"s3","transcript_path":"` + filepath.Join(seeq.Dir, "s3.jsonl") + `"}`))
	if n := len(seeq.Sessions()); n != 0 {
		t.Fatalf("a payload with no home wrote %d sessions", n)
	}

	Hook(strings.NewReader(`{"hook_event_name":"SessionEnd","session_id":"s1","transcript_path":"` + path + `"}`))
	if _, ok := kira.Sessions()["s1"]; ok {
		t.Fatal("record kept after the session ended")
	}
}

func TestResolveHome(t *testing.T) {
	user := t.TempDir()
	if _, err := ResolveHome("", user); err == nil {
		t.Fatal("expected an error with no home given and no ~/.claude")
	}
	def := filepath.Join(user, ".claude")
	os.Mkdir(def, 0o755)
	if got, err := ResolveHome("", user); err != nil || got != def {
		t.Fatalf("ResolveHome(\"\") = %q, %v, want %q", got, err, def)
	}
	if got := OtherHomes(user); len(got) != 0 {
		t.Fatalf("OtherHomes = %q with only ~/.claude", got)
	}
	dir := filepath.Join(user, ".claude-kira")
	os.Mkdir(dir, 0o755)
	os.WriteFile(filepath.Join(user, ".claude-notes"), nil, 0o644)
	if got := OtherHomes(user); len(got) != 1 || got[0] != dir {
		t.Fatalf("OtherHomes = %q, want [%q]", got, dir)
	}
	for _, in := range []string{"kira", "~/.claude-kira", dir} {
		if got, err := ResolveHome(in, user); err != nil || got != dir {
			t.Fatalf("ResolveHome(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ResolveHome("seeq", user); err == nil {
		t.Fatal("expected an error for a missing directory")
	}
}

const transcript = `{"type":"user","timestamp":"2026-10-07T10:00:00Z","cwd":"/p/app","message":{"content":"old prompt"}}
{"type":"assistant","timestamp":"2026-10-07T10:01:00Z","message":{"content":[{"type":"text","text":"old reply"}]}}
{"type":"user","timestamp":"2026-10-07T12:00:00Z","message":{"content":[{"type":"text","text":"add a test"},{"type":"image"}]}}
{"type":"user","isMeta":true,"timestamp":"2026-10-07T12:00:00Z","message":{"content":[{"type":"text","text":"[Image: source]"}]}}
{"type":"assistant","timestamp":"2026-10-07T12:00:05Z","message":{"content":[{"type":"thinking","thinking":"hm"}]}}
{"type":"assistant","timestamp":"2026-10-07T12:00:10Z","message":{"content":[{"type":"text","text":"Looking."},{"type":"tool_use"}]}}
{"type":"user","timestamp":"2026-10-07T12:00:11Z","message":{"content":[{"type":"tool_result","content":"ok"}]}}
{"type":"assistant","isSidechain":true,"timestamp":"2026-10-07T12:00:12Z","message":{"content":[{"type":"text","text":"subagent chatter"}]}}
{"type":"assistant","timestamp":"2026-10-07T12:05:00Z","message":{"content":[{"type":"text","text":"Test added and passing."}]}}
{"type":"ai-title","aiTitle":"Add a test"}
{"type":"last-prompt","lastPrompt":"add a test"}
`

func TestReadTurnsKeepsTheMainConversation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sess1234.jsonl")
	os.WriteFile(path, []byte(transcript), 0o644)

	turns, err := readTurns(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 || turns[0].Prompt != "old prompt" || turns[0].Reply != "old reply" ||
		turns[1].Prompt != "add a test" || turns[1].Reply != "Test added and passing." {
		t.Fatalf("unexpected turns: %+v", turns)
	}
	if last := RecentTurns(path, 1); len(last) != 1 || last[0] != turns[1] {
		t.Fatalf("unexpected recent turns: %+v", last)
	}

	m, ok := NewTranscripts().Facts(path)
	if !ok || m.Title != "Add a test" || m.Named || m.LastPrompt != "add a test" || m.LastReply != "Test added and passing." {
		t.Fatalf("unexpected facts: %+v", m)
	}
}

func TestNeedsYou(t *testing.T) {
	for _, c := range []struct {
		row  Row
		want bool
	}{
		{Row{State: Blocked}, true},
		{Row{State: Idle, LastReply: "Done. Should I push it?"}, true},
		{Row{State: Idle, LastReply: "Want me to **commit**?**"}, true},
		{Row{State: Idle, LastReply: "Committed and pushed."}, false},
		{Row{State: Working, LastReply: "Should I push it?"}, false},
	} {
		if got := c.row.NeedsYou(); got != c.want {
			t.Errorf("%+v: NeedsYou() = %v, want %v", c.row, got, c.want)
		}
	}
	if st, _, _ := liveState(Live{Status: "idle", BgState: "blocked"}, Session{}); st != Blocked {
		t.Errorf("a background session Claude Code reports blocked came out %s", st)
	}
}

// liveState joins Claude Code's view of a session with the hook's record.
// Each case is one step of the precedence: a recorded block, then Claude
// Code's own block, then busy or idle, keeping the record's time only when
// the record agrees.
func TestLiveStatePrecedence(t *testing.T) {
	at := time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name   string
		live   Live
		rec    Session
		state  State
		since  time.Time
		reason string
	}{
		{"recorded block beats busy", Live{Status: "busy"}, Session{State: Blocked, Since: at, Reason: "Bash"}, Blocked, at, "Bash"},
		{"recorded block beats idle", Live{Status: "idle", BgState: "idle"}, Session{State: Blocked, Since: at, Reason: "r"}, Blocked, at, "r"},
		{"Claude Code's block", Live{Status: "idle", BgState: "blocked"}, Session{State: Idle, Since: at}, Blocked, time.Time{}, ""},
		{"a dialog waiting on an answer", Live{Status: "waiting", WaitingFor: "dialog open"}, Session{State: Working, Since: at}, Blocked, time.Time{}, ""},
		{"busy with a working record", Live{Status: "busy"}, Session{State: Working, Since: at}, Working, at, ""},
		{"busy with an idle record", Live{Status: "busy"}, Session{State: Idle, Since: at}, Working, time.Time{}, ""},
		{"no status counts as busy", Live{}, Session{}, Working, time.Time{}, ""},
		{"idle overrides a stale working record", Live{Status: "idle"}, Session{State: Working, Since: at}, Idle, time.Time{}, ""},
		{"idle with an idle record", Live{Status: "idle"}, Session{State: Idle, Since: at}, Idle, at, ""},
		{"idle with an ended record", Live{Status: "idle"}, Session{State: Ended, Since: at}, Idle, time.Time{}, ""},
	} {
		st, since, reason := liveState(c.live, c.rec)
		if st != c.state || !since.Equal(c.since) || reason != c.reason {
			t.Errorf("%s: got %s %v %q, want %s %v %q", c.name, st, since, reason, c.state, c.since, c.reason)
		}
	}
}

// limited lets a usage limit block a session that is not working, and
// name the limit as the reason for a block that has none of its own.
func TestLimited(t *testing.T) {
	at := time.Date(2026, 11, 15, 16, 0, 0, 0, time.UTC)
	hit := at.Add(time.Minute)
	now := at.Add(time.Hour)
	lim := Limit{Text: "out", At: hit, Resets: now.Add(time.Hour)}
	spent := Limit{Text: "out", At: hit, Resets: now.Add(-time.Second)}
	for _, c := range []struct {
		name   string
		st     State
		since  time.Time
		reason string
		lim    Limit
		state  State
		at     time.Time
		why    string
	}{
		{"no limit", Idle, at, "", Limit{}, Idle, at, ""},
		{"working got past it", Working, at, "", lim, Working, at, ""},
		{"idle while it holds", Idle, at, "", lim, Blocked, hit, "out"},
		{"idle after it reset", Idle, at, "", spent, Idle, at, ""},
		{"idle with no reset time", Idle, at, "", Limit{Text: "out", At: hit}, Blocked, hit, "out"},
		{"a block with no reason", Blocked, time.Time{}, "", lim, Blocked, hit, "out"},
		{"a block keeps its time", Blocked, at, "", spent, Blocked, at, "out"},
		{"a block keeps its reason", Blocked, at, "Bash", lim, Blocked, at, "Bash"},
	} {
		st, since, why := limited(c.st, c.since, c.reason, c.lim, now)
		if st != c.state || !since.Equal(c.at) || why != c.why {
			t.Errorf("%s: got %s %v %q, want %s %v %q", c.name, st, since, why, c.state, c.at, c.why)
		}
	}
}

func TestSaveSessionCleansUpWhenRenameFails(t *testing.T) {
	h := Home{Dir: filepath.Join(t.TempDir(), "home")}
	// A directory where the record belongs makes the rename fail.
	if err := os.MkdirAll(h.sessionFile("s1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := h.saveSession(Session{ID: "s1"}); err == nil {
		t.Fatal("expected the rename to fail")
	}
	left, _ := filepath.Glob(filepath.Join(h.sessionsDir(), ".tmp-*"))
	if len(left) != 0 {
		t.Fatalf("temp files left behind: %v", left)
	}
}

// A claude that does not answer is killed when its time is up, and Live
// does not wait for what it started, which may still hold its output
// open.
func TestLiveGivesUpOnAClaudeThatDoesNotAnswer(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "claude")
	// The sleep outlives the shell that started it, and has its output.
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nsleep 5 &\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := Home{Dir: dir, Claude: fake}.liveIn(300 * time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("Live gave %v, want it to time out", err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("Live took %v to give up on a claude given 300ms", took)
	}
}

func TestClaudeEnvLeavesTheDefaultUnset(t *testing.T) {
	user := t.TempDir()
	if env := (Home{Dir: filepath.Join(user, ".claude"), User: user}).ClaudeEnv(); env != nil {
		t.Fatalf("~/.claude: env %q, want none, so claude keeps ~/.claude.json", env)
	}
	work := filepath.Join(user, ".claude-work")
	if env := (Home{Dir: work, User: user}).ClaudeEnv(); len(env) != 1 || env[0] != "CLAUDE_CONFIG_DIR="+work {
		t.Fatalf("~/.claude-work: env %q", env)
	}
}

func TestClaudeEnvironDropsAnInheritedConfigDir(t *testing.T) {
	user := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(user, ".claude-other"))
	for _, h := range []Home{{Dir: filepath.Join(user, ".claude"), User: user}, {Dir: filepath.Join(user, ".claude-work"), User: user}} {
		var got []string
		for _, e := range h.claudeEnviron() {
			if strings.HasPrefix(e, "CLAUDE_CONFIG_DIR=") {
				got = append(got, e)
			}
		}
		if !slices.Equal(got, h.ClaudeEnv()) {
			t.Fatalf("%s: config dir entries %q, want %q", h.Dir, got, h.ClaudeEnv())
		}
	}
}

func TestFactsSayWhetherTheTitleIsTheOwnersName(t *testing.T) {
	dir := t.TempDir()
	for name, tail := range map[string]string{
		"generated": "",
		"named":     `{"type":"custom-title","customTitle":"auth: refresh","sessionId":"s"}` + "\n",
	} {
		path := filepath.Join(dir, name+".jsonl")
		os.WriteFile(path, []byte(transcript+tail), 0o644)
		f, ok := NewTranscripts().Facts(path)
		if !ok || f.Named != (name == "named") {
			t.Errorf("%s: facts %+v", name, f)
		}
	}
}

// Stop is done once the listing shows the session with no process, and an
// error when claude refuses or the session goes on running.
func TestStopWaitsForTheSessionToGo(t *testing.T) {
	poll, polls := stopPoll, stopPolls
	stopPoll, stopPolls = time.Millisecond, 5
	t.Cleanup(func() { stopPoll, stopPolls = poll, polls })
	const (
		running = `[{"pid":7,"id":"abc","sessionId":"abc-1","kind":"background","status":"idle"}]`
		gone    = `[{"id":"abc","sessionId":"abc-1","kind":"background","state":"blocked"}]`
	)
	for _, c := range []struct {
		name, stop, after string // what claude stop does, and the listing after it
		live              Live
		err               string // part of the error, "" for none
	}{
		{"stopped", "exit 0", gone, Live{ID: "abc", SessionID: "abc-1"}, ""},
		{"no short id", "exit 0", `[]`, Live{SessionID: "abc-1"}, ""},
		{"refused", "echo no such session; exit 1", running, Live{ID: "abc", SessionID: "abc-1"}, "no such session"},
		{"still running", "exit 0", running, Live{ID: "abc", SessionID: "abc-1"}, "still running"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			fake, asked := filepath.Join(dir, "claude"), filepath.Join(dir, "asked")
			script := "#!/bin/sh\nif [ \"$1\" = agents ]; then echo '" + c.after + "'; exit; fi\necho \"$@\" > " + asked + "\n" + c.stop + "\n"
			if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			err := Home{Dir: dir, Claude: fake}.Stop(c.live)
			if (err != nil) != (c.err != "") || err != nil && !strings.Contains(err.Error(), c.err) {
				t.Fatalf("err %v, want %q in it", err, c.err)
			}
			if b, _ := os.ReadFile(asked); strings.TrimSpace(string(b)) != "stop abc" {
				t.Fatalf("claude was asked %q", b)
			}
		})
	}
}
