package fleet

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"overview/orchestrator"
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

func TestReadThreadKeepsOnlyTurnsInTheWindow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sess1234.jsonl")
	os.WriteFile(path, []byte(transcript), 0o644)
	since := time.Date(2026, 10, 7, 11, 0, 0, 0, time.UTC)

	th, err := readThread(path, since)
	if err != nil {
		t.Fatal(err)
	}
	if th.SessionID != "sess1234" || th.Cwd != "/p/app" || th.Title != "Add a test" {
		t.Fatalf("unexpected thread: %+v", th)
	}
	if len(th.Turns) != 1 || th.Turns[0].Prompt != "add a test" || th.Turns[0].Reply != "Test added and passing." {
		t.Fatalf("unexpected turns: %+v", th.Turns)
	}

	m, ok := NewTranscripts().Facts(path)
	if !ok || m.Title != "Add a test" || m.Named || m.LastPrompt != "add a test" || m.LastReply != "Test added and passing." {
		t.Fatalf("unexpected facts: %+v", m)
	}
	if turns := RecentTurns(path, 5); len(turns) != 2 || turns[0].Prompt != "old prompt" {
		t.Fatalf("unexpected recent turns: %+v", turns)
	}

	out := extract([]Thread{th}, []Row{{Live: Live{SessionID: "sess1234", Name: "app-1a"}, State: Blocked, Reason: "needs permission"}}, since, since.Add(2*time.Hour), "/u")
	for _, want := range []string{"Session: app-1a", "State: blocked (needs permission)", "Prompt: add a test", "Last reply: Test added and passing."} {
		if !strings.Contains(out, want) {
			t.Fatalf("extract lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "old prompt") || strings.Contains(out, "subagent") {
		t.Fatalf("extract leaked text from outside the window or a subagent:\n%s", out)
	}
}

func TestPublishMovesTheCursorToTheExtractNotPastIt(t *testing.T) {
	fake := filepath.Join(t.TempDir(), "claude")
	os.WriteFile(fake, []byte("#!/bin/sh\necho '[]'\n"), 0o755)
	home := Home{Dir: t.TempDir(), Claude: fake, OrchestratorDir: "/p/orchestrator"}

	if _, _, quiet, err := home.Activity(); err != nil || !quiet {
		t.Fatalf("empty home: quiet=%v err=%v", quiet, err)
	}

	write := func(project, cwd string) {
		dir := filepath.Join(home.Dir, "projects", project)
		os.MkdirAll(dir, 0o755)
		now := time.Now().UTC().Add(time.Second).Format(time.RFC3339)
		line := `{"type":"user","timestamp":"` + now + `","cwd":"` + cwd + `","message":{"content":"ship it"}}` + "\n"
		os.WriteFile(filepath.Join(dir, "sess5678.jsonl"), []byte(line), 0o644)
	}
	write("orch", "/p/orchestrator")
	write("old-orch", home.legacyOrchestratorDir())
	if _, _, quiet, _ := home.Activity(); !quiet {
		t.Fatal("the orchestrator's own transcript counted as activity")
	}

	time.Sleep(1100 * time.Millisecond)
	write("app", "/p/app")
	text, _, quiet, err := home.Activity()
	if err != nil || quiet || !strings.Contains(text, "Prompt: ship it") {
		t.Fatalf("quiet=%v err=%v text=%q", quiet, err, text)
	}
	looked := readTime(home.pendingFile())
	if !home.LastDigestAt().Before(looked) {
		t.Fatal("cursor moved before anything was published")
	}

	d, err := home.Publish("## Finished\n- **app** (app): shipped\n")
	if err != nil {
		t.Fatal(err)
	}
	if !home.LastDigestAt().Equal(looked) {
		t.Fatalf("cursor at %v, want the extract time %v", home.LastDigestAt(), looked)
	}
	if got, _, ok := home.LatestDigest(); !ok || got != d.Text || !strings.Contains(got, "shipped") {
		t.Fatalf("latest digest: %q", got)
	}
	if _, err := home.Publish("  "); err == nil {
		t.Fatal("an empty digest was accepted")
	}
}

func TestOrchestratorCommandLine(t *testing.T) {
	for every, want := range map[time.Duration]string{
		15 * time.Minute: "*/15 * * * *", time.Hour: "7 * * * *", 3 * time.Hour: "7 */3 * * *",
	} {
		if got, err := cronFor(every); err != nil || got != want {
			t.Fatalf("cronFor(%v) = %q, %v", every, got, err)
		}
	}
	if _, err := cronFor(time.Minute); err == nil {
		t.Fatal("a one minute tick was accepted")
	}
	h := Home{Dir: "/h/.claude-kira", OrchestratorDir: "/p/orchestrator", Exe: "/b/overview"}
	args, err := h.orchestratorArgs(time.Hour, "sonnet", "")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--bg", "--name overview-orchestrator", "--permission-mode dontAsk",
		`"Bash(/b/overview activity --home /h/.claude-kira --orchestrator-dir /p/orchestrator)"`,
		`"Bash(/b/overview publish --home /h/.claude-kira --orchestrator-dir /p/orchestrator digest.md)"`,
		`"Read(//h/.claude-kira/projects/**)"`, "`7 * * * *`", `"Edit(//p/orchestrator/digest.md)"`,
		// Without this Claude Code moves the session into a worktree
		// before its first write, and the draft never reaches publish.
		`"worktree":{"bgIsolation":"none"}`} {
		if !strings.Contains(joined, want) {
			t.Fatalf("command line lacks %s:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "--claude") {
		t.Fatalf("a claude found on PATH was named:\n%s", joined)
	}
	if strings.Contains(joined, "Bash(overview *)") {
		t.Fatalf("the orchestrator may run any overview command:\n%s", joined)
	}
	// Both prompts give the commands, which carry the home, the config
	// directory when it is not the default, and claude when it is a path,
	// since the orchestrator's PATH may not find it.
	h.ConfigDir, h.Claude = "/c/my config", "/opt/bin/claude"
	for _, resume := range []string{"", "sess-1"} {
		args, err := h.orchestratorArgs(time.Hour, "sonnet", resume)
		if err != nil {
			t.Fatal(err)
		}
		prompt := args[len(args)-1]
		for _, want := range []string{"`/b/overview activity --home /h/.claude-kira --config '/c/my config' --claude /opt/bin/claude --orchestrator-dir /p/orchestrator`",
			"`/b/overview publish --home /h/.claude-kira --config '/c/my config' --claude /opt/bin/claude --orchestrator-dir /p/orchestrator digest.md`",
			"`/b/overview sessions --home /h/.claude-kira --config '/c/my config' --claude /opt/bin/claude --orchestrator-dir /p/orchestrator`"} {
			if !strings.Contains(prompt, want) {
				t.Fatalf("resume %q: the prompt lacks %s:\n%s", resume, want, prompt)
			}
		}
	}
}

func TestHealthTellsASilentOrchestratorFromAHealthyOne(t *testing.T) {
	home := Home{Dir: t.TempDir()}
	now := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	started := now.Add(-5 * time.Hour)
	live := []Live{{Name: OrchestratorName, SessionID: "abc-1", Status: "idle", StartedAt: started.UnixMilli()}}
	home.saveOrchestratorState(orchestratorState{SessionID: "abc-1", Every: time.Hour, StartedAt: started})

	if h := home.health(nil, now); h.Running || h.Stale {
		t.Fatalf("no session: %+v", h)
	}
	writeTime(home.heartbeatFile(), now.Add(-30*time.Minute))
	if h := home.health(live, now); !h.Running || h.Stale {
		t.Fatalf("ticked half an hour ago: %+v", h)
	}
	writeTime(home.heartbeatFile(), now.Add(-3*time.Hour))
	if h := home.health(live, now); !h.Stale {
		t.Fatalf("last tick three hours ago on an hourly schedule: %+v", h)
	}
	// A session restarted a minute ago has not had time to tick yet.
	live[0].StartedAt = now.Add(-time.Minute).UnixMilli()
	if h := home.health(live, now); h.Stale {
		t.Fatalf("just restarted: %+v", h)
	}

	args, _ := home.orchestratorArgs(time.Hour, "sonnet", "abc-1")
	if j := strings.Join(args, " "); !strings.Contains(j, "--bg --resume abc-1") || !strings.Contains(j, "erased your tick schedule") {
		t.Fatalf("resume command line: %s", j)
	}
}

// A session that looks at the fleet on time and publishes nothing is
// behind, which a silent one is not: its trouble is that it does not look.
func TestHealthTellsTicksThatPublishNothing(t *testing.T) {
	home := Home{Dir: t.TempDir()}
	now := time.Date(2026, 11, 3, 19, 0, 0, 0, time.UTC)
	started := now.Add(-5 * time.Hour)
	live := []Live{{PID: 7, Name: OrchestratorName, SessionID: "abc-1", Status: "idle", StartedAt: started.UnixMilli()}}
	home.saveOrchestratorState(orchestratorState{SessionID: "abc-1", Every: time.Hour, StartedAt: started})

	// It ticked ten minutes ago, and no tick has finished at all.
	writeTime(home.heartbeatFile(), now.Add(-10*time.Minute))
	if h := home.health(live, now); h.Stale || !h.Behind || !h.LastDigest.IsZero() {
		t.Fatalf("five hours of ticks and no digest: %+v", h)
	}
	// The last one to finish looked three hours ago.
	home.saveCursor(now.Add(-3 * time.Hour))
	if h := home.health(live, now); h.Stale || !h.Behind || !h.LastDigest.Equal(now.Add(-3*time.Hour)) {
		t.Fatalf("last finished three hours ago: %+v", h)
	}
	// One that finished within two intervals is in time: a tick may run
	// late, and the next may still be writing.
	home.saveCursor(now.Add(-2 * time.Hour))
	if h := home.health(live, now); h.Stale || h.Behind {
		t.Fatalf("last finished two hours ago: %+v", h)
	}
	// A session that does not look is silent, and that is all it is.
	home.saveCursor(now.Add(-3 * time.Hour))
	writeTime(home.heartbeatFile(), now.Add(-3*time.Hour))
	if h := home.health(live, now); !h.Stale || h.Behind {
		t.Fatalf("no look for three hours: %+v", h)
	}
	// One restarted a minute ago has had no time to finish a tick.
	live[0].StartedAt = now.Add(-time.Minute).UnixMilli()
	if h := home.health(live, now); h.Stale || h.Behind {
		t.Fatalf("just restarted: %+v", h)
	}
}

// Claude Code goes on listing a background session whose process has
// gone, with no pid and no status. That is no orchestrator, whichever
// way round the listing has it and a live one of the same name.
func TestASessionWithNoProcessIsNoOrchestrator(t *testing.T) {
	dead := Live{ID: "5717e9de", Name: OrchestratorName, SessionID: "old-1", Kind: "background", BgState: "blocked"}
	alive := Live{PID: 35238, ID: "7b3e62fe", Name: OrchestratorName, SessionID: "new-1", Kind: "background", Status: "idle", BgState: "done"}
	other := Live{PID: 9, Name: "app-1a", SessionID: "app-1", Status: "busy"}
	if l, ok := orchestratorOf([]Live{other, dead}); ok {
		t.Fatalf("a session with no process is the orchestrator: %+v", l)
	}
	for _, live := range [][]Live{{dead, other, alive}, {alive, dead}} {
		if l, ok := orchestratorOf(live); !ok || l.SessionID != "new-1" {
			t.Fatalf("the orchestrator of %+v is %+v, %v", live, l, ok)
		}
	}
	home := Home{Dir: t.TempDir()}
	if h := home.health([]Live{dead}, time.Now()); h.Running || h.Stale || h.Behind {
		t.Fatalf("health with only a session that has no process: %+v", h)
	}
}

// The watchdog's decisions, against a claude that lists what the case
// says, records what it is asked to do, and lists what a stop or a launch
// leaves running.
func TestEnsureOrchestrator(t *testing.T) {
	const (
		dead   = `{"id":"old","kind":"background","startedAt":1,"sessionId":"old-1","name":"overview-orchestrator","state":"blocked"}`
		idle   = `{"pid":7,"id":"old","kind":"background","startedAt":1,"sessionId":"old-1","name":"overview-orchestrator","status":"idle","state":"idle"}`
		busy   = `{"pid":7,"id":"old","kind":"background","startedAt":1,"sessionId":"old-1","name":"overview-orchestrator","status":"busy","state":"working"}`
		idleIn = `{"pid":7,"id":"old","kind":"background","startedAt":1,"sessionId":"old-1","name":"overview-orchestrator","status":"idle","state":"blocked","cwd":"/old/orchestrator"}`
		busyIn = `{"pid":7,"id":"old","kind":"background","startedAt":1,"sessionId":"old-1","name":"overview-orchestrator","status":"busy","state":"working","cwd":"/old/orchestrator"}`
		// What a launch leaves listed: a session with an id of its own,
		// as a resume can come back with, beside the stopped one.
		launched = `[` + dead + `,{"pid":9,"id":"new","kind":"background","startedAt":2,"sessionId":"new-2","name":"overview-orchestrator","status":"busy","state":"working"}]`
		hour     = time.Hour
		fresh    = 10 * time.Minute
	)
	const (
		none   = ""
		resume = "--bg --resume old-1"
		anew   = "--bg --name"
	)
	fastPolls(t)
	for _, c := range []struct {
		name           string
		listing        string
		known          bool
		ranIn          string        // the directory the record names, "" for one from before it named any
		looked, digest time.Duration // how long ago, 0 for never
		want           string        // what ensure says, or its error, by its start
		stops          bool
		launch         string
		// stopRefused makes claude stop fail, and stopLeaves is what the
		// listing shows after a stop that succeeds, by default the
		// session with no process.
		stopRefused bool
		stopLeaves  string
	}{
		{name: "never started", listing: `[]`, want: "not set up"},
		// stop took its record away: a session of that name with no
		// process is not one to adopt.
		{name: "stood down, a dead session listed", listing: "[" + dead + "]", want: "not set up"},
		{name: "started by hand before the record", listing: "[" + idle + "]", looked: fresh, digest: fresh, want: "adopted"},
		{name: "in time", listing: "[" + idle + "]", known: true, ranIn: "orch", looked: fresh, digest: fresh, want: "ok"},
		{name: "exited", listing: `[]`, known: true, ranIn: "orch", looked: 3 * hour, digest: 3 * hour,
			want: "restarted: it was not running", launch: resume},
		// A session with no process is not stopped: there is nothing to
		// stop, and claude refuses.
		{name: "its process gone", listing: "[" + dead + "]", known: true, ranIn: "orch", looked: 3 * hour, digest: 3 * hour,
			want: "restarted: it was not running", launch: resume},
		{name: "silent and idle", listing: "[" + idle + "]", known: true, ranIn: "orch", looked: 3 * hour, digest: 3 * hour,
			want: "restarted: it had not looked", stops: true, launch: resume},
		{name: "silent and busy", listing: "[" + busy + "]", known: true, ranIn: "orch", looked: 3 * hour, digest: 3 * hour,
			want: "overdue but busy"},
		{name: "ticking, publishing nothing", listing: "[" + idle + "]", known: true, ranIn: "orch", looked: fresh, digest: 3 * hour,
			want: "ticking, but no tick has finished since"},
		// Resuming a session that is still running forks it, so one that
		// will not stop is not resumed, and the run fails saying why.
		{name: "stop refused", listing: "[" + idle + "]", known: true, ranIn: "orch", looked: 3 * hour, digest: 3 * hour,
			want: "could not stop old-1 to restart it: claude stop old: no such session", stops: true, stopRefused: true},
		{name: "stopped and still running", listing: "[" + idle + "]", known: true, ranIn: "orch", looked: 3 * hour, digest: 3 * hour,
			want: "could not stop old-1 to restart it: claude stop old returned, and the session is still running", stops: true,
			stopLeaves: "[" + idle + "]"},
		// A conversation is resumed only where it was held, so one that
		// ran in the old default directory starts anew in the new one.
		{name: "exited, in the old default", listing: `[]`, known: true, looked: 3 * hour, digest: 3 * hour,
			want: "restarted in ", launch: anew},
		{name: "exited, elsewhere", listing: `[]`, known: true, ranIn: "/old/orchestrator", looked: 3 * hour, digest: 3 * hour,
			want: "restarted in ", launch: anew},
		// A healthy one in another directory moves, but not mid-tick.
		{name: "running elsewhere, idle", listing: "[" + idleIn + "]", known: true, looked: fresh, digest: 3 * hour,
			want: "moved: restarted in ", stops: true, launch: anew},
		{name: "running elsewhere, busy", listing: "[" + busyIn + "]", known: true, looked: fresh, digest: fresh,
			want: "running in /old/orchestrator, to move"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			log, orch := filepath.Join(dir, "log"), filepath.Join(dir, "orchestrator")
			listing, afterStop, afterLaunch := filepath.Join(dir, "listing.json"), filepath.Join(dir, "stopped.json"), filepath.Join(dir, "launched.json")
			stop := fmt.Sprintf("cp %q %q", afterStop, listing)
			if c.stopRefused {
				stop = "echo 'no such session' >&2; exit 1"
			}
			if c.stopLeaves == "" {
				c.stopLeaves = "[" + dead + "]"
			}
			fake := filepath.Join(dir, "claude")
			script := fmt.Sprintf("#!/bin/sh\necho \"$@\" >> %q\ncase \"$1\" in\nagents) cat %q;;\nstop) %s;;\n*) cp %q %q; echo backgrounded;;\nesac\n",
				log, listing, stop, afterLaunch, listing)
			for path, text := range map[string]string{fake: script, listing: c.listing, afterStop: c.stopLeaves, afterLaunch: launched,
				filepath.Join(orch, "AGENTS.md"): "x"} {
				os.MkdirAll(filepath.Dir(path), 0o755)
				if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			home := Home{Dir: filepath.Join(dir, "home"), Claude: fake, OrchestratorDir: orch, Exe: "/b/overview"}
			now := time.Now()
			if c.known {
				ranIn := c.ranIn
				if ranIn == "orch" {
					ranIn = orch
				}
				home.saveOrchestratorState(orchestratorState{SessionID: "old-1", Dir: ranIn, Every: hour, Model: "sonnet", StartedAt: now.Add(-48 * hour)})
			}
			if c.looked > 0 {
				writeTime(home.heartbeatFile(), now.Add(-c.looked))
			}
			if c.digest > 0 {
				home.saveCursor(now.Add(-c.digest))
			}
			out, err := home.EnsureOrchestrator(hour, "sonnet")
			if err != nil {
				out = err.Error()
			}
			if !strings.HasPrefix(out, c.want) {
				t.Fatalf("ensure said %q, want %q", out, c.want)
			}
			b, _ := os.ReadFile(log)
			calls := string(b)
			if got := strings.Contains(calls, "stop old"); got != c.stops {
				t.Errorf("stopped %v, want %v:\n%s", got, c.stops, calls)
			}
			for _, l := range []string{resume, anew} {
				if got := strings.Contains(calls, l); got != (l == c.launch) {
					t.Errorf("launched with %q: %v, want %v:\n%s", l, got, l == c.launch, calls)
				}
			}
			st, _ := home.orchestratorState()
			if c.launch != none {
				// The listing names the session a launch left running,
				// whatever id it was given.
				if st.Dir != orch || st.SessionID != "new-2" || st.Trouble != "" {
					t.Errorf("the record after a launch is %+v, want new-2 in %s", st, orch)
				}
			}
			if h := home.health(nil, now); (err != nil) != (h.Trouble != "") || (err != nil && h.Trouble != out) {
				t.Errorf("ensure failed with %v, and health reports %q", err, h.Trouble)
			}
		})
	}
}

// A run that gets through, or finds the session healthy, clears the
// trouble an earlier one reported.
func TestEnsureClearsEarlierTrouble(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "claude")
	idle := `[{"pid":7,"id":"old","kind":"background","startedAt":1,"sessionId":"old-1","name":"overview-orchestrator","status":"idle"}]`
	os.WriteFile(fake, []byte("#!/bin/sh\necho '"+idle+"'\n"), 0o755)
	home := Home{Dir: filepath.Join(dir, "home"), Claude: fake, OrchestratorDir: filepath.Join(dir, "orch")}
	home.saveOrchestratorState(orchestratorState{SessionID: "old-1", Dir: home.OrchestratorDir, Every: time.Hour, StartedAt: time.Now(),
		Trouble: "could not stop old-1"})
	if out, err := home.EnsureOrchestrator(time.Hour, "sonnet"); err != nil || out != "ok" {
		t.Fatalf("ensure said %q, %v", out, err)
	}
	if h := home.health(nil, time.Now()); h.Trouble != "" {
		t.Fatalf("the trouble outlived a healthy run: %q", h.Trouble)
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

// A digest run is overview's own, so it must not record itself through the
// hook: it starts with every hook off, from its own arguments.
func TestRunDigestTurnsHooksOff(t *testing.T) {
	dir := t.TempDir()
	argv := filepath.Join(dir, "argv")
	fake := filepath.Join(dir, "claude")
	script := "#!/bin/sh\n[ \"$1\" = agents ] && { echo '[]'; exit; }\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\"; done > " + argv + "\necho '## Finished'\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	home := Home{Dir: filepath.Join(dir, "home"), Claude: fake}
	project := filepath.Join(home.Dir, "projects", "app")
	os.MkdirAll(project, 0o755)
	now := time.Now().UTC().Add(time.Second).Format(time.RFC3339)
	os.WriteFile(filepath.Join(project, "s1.jsonl"),
		[]byte(`{"type":"user","timestamp":"`+now+`","cwd":"/p/app","message":{"content":"ship it"}}`+"\n"), 0o644)
	if _, err := home.RunDigest("sonnet"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(argv)
	if !strings.Contains(string(b), "--settings\n{\"disableAllHooks\":true}\n") {
		t.Fatalf("claude ran with\n%s", b)
	}
}

func TestLaunchWritesTheBuiltInInstructionsToTheDefaultDir(t *testing.T) {
	dir := t.TempDir()
	cwd, fake := filepath.Join(dir, "cwd"), filepath.Join(dir, "claude")
	fastPolls(t)
	if err := os.WriteFile(fake, []byte(fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = agents ]; then echo '[]'; else pwd -P > %q; fi\n", cwd)), 0o755); err != nil {
		t.Fatal(err)
	}
	home := Home{Dir: filepath.Join(dir, "home"), Claude: fake, Exe: "/b/overview", User: dir}
	home.OrchestratorDir = home.DefaultOrchestratorDir()
	if _, err := home.launch(orchestratorState{Every: time.Hour, Model: "sonnet"}, "s-1"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(home.OrchestratorDir, "AGENTS.md")); string(b) != orchestrator.Instructions || len(b) == 0 {
		t.Fatalf("AGENTS.md holds %q", b)
	}
	want, _ := filepath.EvalSymlinks(home.OrchestratorDir)
	if b, _ := os.ReadFile(cwd); strings.TrimSpace(string(b)) != want {
		t.Fatalf("claude ran in %q, want %q", b, want)
	}

	// A directory a flag names keeps its own instructions, and has to have them.
	home.OrchestratorDir = filepath.Join(dir, "elsewhere")
	if _, err := home.launch(orchestratorState{Every: time.Hour, Model: "sonnet"}, "s-1"); err == nil {
		t.Fatal("launched with no AGENTS.md")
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

func TestReadThreadNamesTheSessionByItsOwnersName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sess1234.jsonl")
	os.WriteFile(path, []byte(transcript+`{"type":"custom-title","customTitle":"auth: refresh","sessionId":"sess1234"}
{"type":"ai-title","aiTitle":"Generated later"}
`), 0o644)
	th, err := readThread(path, time.Time{})
	if err != nil || th.Title != "auth: refresh" {
		t.Fatalf("thread %+v, %v", th, err)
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

// The orchestrator's default directory is under the user's state, outside
// the config directory, and named after the home as the header names it.
func TestDefaultOrchestratorDir(t *testing.T) {
	for dir, want := range map[string]string{
		"/u/.claude-kira": "/u/.local/state/overview/kira/orchestrator",
		"/u/.claude":      "/u/.local/state/overview/.claude/orchestrator",
		"/srv/claude":     "/u/.local/state/overview/.%2Fsrv%2Fclaude/orchestrator",
		"/u/.claude-.x":   "/u/.local/state/overview/.%2Fu%2F.claude-.x/orchestrator",
	} {
		if got := (Home{Dir: dir, User: "/u"}).DefaultOrchestratorDir(); got != want {
			t.Errorf("%s: %s, want %s", dir, got, want)
		}
	}
}

// fastPolls shortens the waits for the listing to show a session started
// or stopped, for a test whose fake claude answers at once.
func fastPolls(t *testing.T) {
	poll, polls := orchestratorPoll, orchestratorPolls
	orchestratorPoll, orchestratorPolls = time.Millisecond, 5
	t.Cleanup(func() { orchestratorPoll, orchestratorPolls = poll, polls })
}
