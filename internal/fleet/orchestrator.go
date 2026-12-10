package fleet

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"overview/orchestrator"
)

// OrchestratorName is the session name the orchestrator runs under. It is how
// the view and the stop command find it among the live sessions.
const OrchestratorName = "overview-orchestrator"

// DefaultOrchestratorDir is the directory the orchestrator session runs in
// unless --orchestrator-dir or the config file says otherwise, one for each
// config directory. Each start writes the instructions built into overview
// to its AGENTS.md. It is outside the config directory because Claude Code
// protects that directory: a session in dontAsk mode may not write there,
// whatever its permissions allow, so the draft digest could never be saved.
func (h Home) DefaultOrchestratorDir() string {
	return filepath.Join(h.User, ".local", "state", "overview", h.stateName(), "orchestrator")
}

// legacyOrchestratorDir is where the orchestrator ran by default before it
// moved out of the config directory. Nothing is written there any more,
// but a session started there may still be running, or be resumed.
func (h Home) legacyOrchestratorDir() string { return filepath.Join(h.dataDir(), "orchestrator") }

// stateName names this home's directory under overview's state, so that no
// two config directories share one. ~/.claude-<name> is <name>, as the view's
// header names it, and ~/.claude is ".claude". Any other config directory is
// its whole path, escaped into one name and led by a dot: a name of the
// first kind never starts with a dot, and ".claude" has no escaped slash in
// it, so the three kinds never meet.
func (h Home) stateName() string {
	if h.User != "" && filepath.Dir(h.Dir) == filepath.Clean(h.User) {
		base := filepath.Base(h.Dir)
		if n, ok := strings.CutPrefix(base, ".claude-"); ok && n != "" && !strings.HasPrefix(n, ".") {
			return n
		}
		if base == ".claude" {
			return base
		}
	}
	return "." + url.PathEscape(h.Dir)
}

// sameDir reports whether a and b are one directory, through any symlinks.
func sameDir(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// Orchestrator returns the running orchestrator session, if there is one.
func (h Home) Orchestrator() (Live, bool, error) {
	live, err := h.Live()
	if err != nil {
		return Live{}, false, err
	}
	l, ok := orchestratorOf(live)
	return l, ok, nil
}

// orchestratorOf is the orchestrator among the sessions listed: the one
// by its name that has a process. Claude Code goes on listing a
// background session whose process has gone, as after a restart of the
// machine, with no pid and no status. That one never ticks again, and
// neither `claude stop` nor `claude rm` reaches it while no background
// session is up, so it counts as no orchestrator: start may start one
// beside it, and ensure brings its conversation back.
func orchestratorOf(live []Live) (Live, bool) {
	for _, l := range live {
		if l.Name == OrchestratorName && (l.PID != 0 || l.Status != "") {
			return l, true
		}
	}
	return Live{}, false
}

// orchestratorState is what start records so that a later ensure can tell a
// silent orchestrator from a healthy one, and bring back the same
// conversation.
type orchestratorState struct {
	SessionID string `json:"session_id"`
	// Dir is the directory the session runs in. A record from before
	// overview kept it means the legacy default.
	Dir       string        `json:"dir,omitempty"`
	Every     time.Duration `json:"every"`
	Model     string        `json:"model"`
	StartedAt time.Time     `json:"started_at"`
	// Trouble is why the last ensure could not restart the session, ""
	// once one has, or once it found the session healthy.
	Trouble string `json:"trouble,omitempty"`
}

func (h Home) orchestratorFile() string { return filepath.Join(h.dataDir(), "orchestrator.json") }
func (h Home) heartbeatFile() string    { return filepath.Join(h.dataDir(), "orchestrator-heartbeat") }

func (h Home) orchestratorState() (orchestratorState, bool) {
	var st orchestratorState
	b, err := os.ReadFile(h.orchestratorFile())
	return st, err == nil && json.Unmarshal(b, &st) == nil
}

func (h Home) saveOrchestratorState(st orchestratorState) error {
	if err := os.MkdirAll(h.dataDir(), 0o755); err != nil {
		return err
	}
	b, _ := json.Marshal(st)
	return os.WriteFile(h.orchestratorFile(), b, 0o644)
}

// Health says whether the orchestrator is doing its job, which is more than
// whether its session exists. Its tick schedule lives in the session's memory
// and is lost when the process restarts, and a session in that state looks
// alive while never waking again.
type Health struct {
	Running bool
	// Stale is set when the session is running but has gone longer than its
	// interval, plus some slack, without looking at the fleet.
	Stale     bool
	LastCheck time.Time
	// Behind is set when the session looks at the fleet on time and yet no
	// tick has finished for more than two intervals: each found something
	// to report, and no digest came of it. LastDigest is when the last
	// tick that finished looked, zero when none has.
	Behind     bool
	LastDigest time.Time
	Live       Live
	// Trouble is why the watchdog last failed to restart the session, as
	// when it could not stop the old one and so would not resume it.
	Trouble string
}

// staleSlack covers a tick that starts late or takes a while to finish.
const staleSlack = 15 * time.Minute

func (h Home) health(live []Live, now time.Time) Health {
	var out Health
	out.Live, out.Running = orchestratorOf(live)
	out.LastCheck, out.LastDigest = readTime(h.heartbeatFile()), h.LastDigestAt()
	st, known := h.orchestratorState()
	out.Trouble = st.Trouble
	if !out.Running {
		return out
	}
	if !known {
		st.Every = time.Hour
	}
	// Before the first tick, count from when the session started.
	started := st.StartedAt
	if t := time.UnixMilli(out.Live.StartedAt); t.After(started) {
		started = t
	}
	latest := func(t time.Time) time.Time {
		if started.After(t) {
			return started
		}
		return t
	}
	out.Stale = now.Sub(latest(out.LastCheck)) > st.Every+staleSlack
	// A tick that finds nothing finishes too, and moves the cursor as a
	// published digest does. So a cursor two intervals old under a fresh
	// heartbeat means ticks that found work and published none of it.
	out.Behind = !out.Stale && now.Sub(latest(out.LastDigest)) > 2*st.Every+staleSlack
	return out
}

// OrchestratorHealth reports on the orchestrator from the live listing.
func (h Home) OrchestratorHealth() (Health, error) {
	live, err := h.Live()
	if err != nil {
		return Health{}, err
	}
	return h.health(live, time.Now()), nil
}

// HealthOf is OrchestratorHealth for a caller that already has the rows.
func (h Home) HealthOf(rows []Row) Health {
	live := make([]Live, len(rows))
	for i, r := range rows {
		live[i] = r.Live
	}
	return h.health(live, time.Now())
}

// cronFor turns a tick interval into a cron expression. Whole hours fire at
// seven past, to stay off the minute everyone else's hourly jobs use.
func cronFor(every time.Duration) (string, error) {
	mins := int(every.Minutes())
	switch {
	case mins < 5:
		return "", errors.New("the tick interval must be at least 5m")
	case mins < 60:
		return fmt.Sprintf("*/%d * * * *", mins), nil
	case mins == 60:
		return "7 * * * *", nil
	default:
		return fmt.Sprintf("7 */%d * * *", mins/60), nil
	}
}

// overviewCmd is the shell command line that runs overview's sub command
// against this home, with the config directory when it is not the
// default, and then args. It names the orchestrator's directory, so that
// the activity extract leaves out the orchestrator's own transcript
// whatever the config file the command reads says. It names the claude
// too when that is a path: the orchestrator's PATH is the one of whatever
// started it, such as a timer's, which need not find claude.
func (h Home) overviewCmd(sub string, args ...string) string {
	exe := h.Exe
	if exe == "" {
		exe = "overview"
	}
	words := []string{exe, sub, "--home", h.Dir}
	if h.ConfigDir != "" {
		words = append(words, "--config", h.ConfigDir)
	}
	if strings.ContainsRune(h.Claude, filepath.Separator) {
		words = append(words, "--claude", h.Claude)
	}
	words = append(words, "--orchestrator-dir", h.OrchestratorDir)
	words = append(words, args...)
	for i, w := range words {
		words[i] = shellQuote(w)
	}
	return strings.Join(words, " ")
}

// shellQuote quotes s for a POSIX shell when it needs it.
func shellQuote(s string) string {
	plain := s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-./:@%+=,", r))
	}) < 0
	if plain {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// orchestratorArgs is the command line that starts the orchestrator as a
// background session, or brings back the conversation `resume` names. It may
// run the overview commands its prompt gives, which name this home, schedule
// its own ticks, read this home's transcripts and write its draft digest.
// With dontAsk as the permission mode, anything else is refused without a
// prompt, since nobody is attached to answer one.
//
// Claude Code moves a background session that starts inside a git
// repository into a worktree of its own before it lets it edit a file
// there. The draft would then be somewhere the one path it may write does
// not cover, and where the publish command does not look, so no digest
// would ever be published. The draft is the only file the session
// writes, and git ignores it, so the session is told to write in place.
func (h Home) orchestratorArgs(every time.Duration, model, resume string) ([]string, error) {
	cron, err := cronFor(every)
	if err != nil {
		return nil, err
	}
	activity, publish, sessions := h.overviewCmd("activity"), h.overviewCmd("publish", "digest.md"), h.overviewCmd("sessions")
	settings, _ := json.Marshal(map[string]any{
		"permissions": map[string]any{"allow": []string{
			"Bash(" + activity + ")", "Bash(" + publish + ")", "Bash(" + sessions + ")",
			"CronCreate", "CronList", "CronDelete",
			"Read(/" + h.Dir + "/projects/**)", "Read(/" + h.Dir + "/overview/**)",
			"Edit(/" + h.OrchestratorDir + "/digest.md)",
		}},
		"worktree": map[string]any{"bgIsolation": "none"},
	})
	commands := fmt.Sprintf(" Your overview commands, to run exactly as written: `%s` prints the activity extract, "+
		"`%s` publishes digest.md, and `%s` lists the sessions.", activity, publish, sessions)
	prompt := fmt.Sprintf("Start orchestrating. Your tick schedule is the cron expression `%s`. "+
		"Schedule it as AGENTS.md describes, then run the first tick now.", cron) + commands
	args := []string{"--bg"}
	if resume != "" {
		prompt = fmt.Sprintf("You were restarted, and the restart erased your tick schedule. "+
			"It is the cron expression `%s`. Schedule it again, then run a tick now.", cron) + commands
		args = append(args, "--resume", resume)
	}
	return append(args, "--name", OrchestratorName, "--model", model,
		"--permission-mode", "dontAsk", "--settings", string(settings), prompt), nil
}

func (h Home) launch(st orchestratorState, resume string) (string, error) {
	dir := h.OrchestratorDir
	if dir == h.DefaultOrchestratorDir() {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(orchestrator.Instructions), 0o644); err != nil {
			return "", err
		}
	} else if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err != nil {
		return "", fmt.Errorf("no orchestrator instructions at %s", dir)
	}
	args, err := h.orchestratorArgs(st.Every, st.Model, resume)
	if err != nil {
		return "", err
	}
	// The orchestrator is a session like any other and shows in the view,
	// so unlike a digest run it keeps its hooks.
	cmd := h.claude(args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	// The listing is the only place the new session's id shows up, and it
	// can take a moment to appear there. A resume can come back under
	// another id than the one it was given, as when Claude Code copies a
	// conversation it finds still running, so the listing decides then too.
	st.StartedAt, st.SessionID, st.Dir, st.Trouble = time.Now(), resume, dir, ""
	for i := 0; i < orchestratorPolls; i++ {
		if l, running, _ := h.Orchestrator(); running {
			st.SessionID = l.SessionID
			break
		}
		time.Sleep(orchestratorPoll)
	}
	return strings.TrimSpace(string(out)), h.saveOrchestratorState(st)
}

// orchestratorPoll and orchestratorPolls are how often, and how many times,
// overview looks at the listing for a session it started or stopped to show
// there as started or stopped. Tests shorten the wait.
var (
	orchestratorPoll  = 500 * time.Millisecond
	orchestratorPolls = 20
)

// StartOrchestrator launches the orchestrator unless one is already running,
// and returns what Claude Code printed.
func (h Home) StartOrchestrator(every time.Duration, model string) (string, error) {
	if _, running, err := h.Orchestrator(); err != nil {
		return "", err
	} else if running {
		return "", errors.New("the orchestrator is already running: claude attach " + OrchestratorName)
	}
	return h.launch(orchestratorState{Every: every, Model: model}, "")
}

// EnsureOrchestrator is the watchdog, meant to be run on a timer from
// outside Claude Code. It restarts an orchestrator that has exited or gone
// silent, resuming the same conversation so that it keeps its memory of
// earlier digests. It never starts one that was not started by hand first,
// and stop makes it stand down. One that ticks and publishes nothing it
// leaves alone and says so: a restart would not make a digest land, and
// each one costs a first tick.
//
// One that runs in another directory than this home's orchestrator
// directory, as after the default moved, it moves there once it is idle.
// Claude Code keeps a conversation under the directory it was held in, and
// a resume from elsewhere is not one overview relies on, so the moved
// orchestrator starts a new one.
func (h Home) EnsureOrchestrator(every time.Duration, model string) (string, error) {
	hl, err := h.OrchestratorHealth()
	if err != nil {
		return "", err
	}
	st, known := h.orchestratorState()
	moved := hl.Running && hl.Live.Cwd != "" && !sameDir(hl.Live.Cwd, h.OrchestratorDir)
	switch {
	case !known && !hl.Running:
		return "not set up: run overview orchestrator start", nil
	case !known:
		// Started before this record existed. Adopt it as it is.
		st = orchestratorState{SessionID: hl.Live.SessionID, Dir: hl.Live.Cwd, Every: every, Model: model,
			StartedAt: time.UnixMilli(hl.Live.StartedAt)}
		return "adopted the running orchestrator", h.saveOrchestratorState(st)
	case moved && hl.Live.Status != "idle":
		return "running in " + hl.Live.Cwd + ", to move to " + h.OrchestratorDir + " once it is idle", nil
	case moved:
	case hl.Running && hl.Behind:
		return "ticking, but no tick has finished since " + stamp(hl.LastDigest), nil
	case hl.Running && !hl.Stale:
		if st.Trouble != "" {
			st.Trouble = ""
			return "ok", h.saveOrchestratorState(st)
		}
		return "ok", nil
	case hl.Running && hl.Live.Status != "idle":
		return "overdue but busy, left alone", nil
	}
	if hl.Running {
		// Resuming a session that has not stopped would fork it, so a
		// failure here ends the run, and status reports it until a later
		// run gets through.
		if err := h.stopSession(hl.Live); err != nil {
			st.Trouble = "could not stop " + hl.Live.SessionID + " to restart it: " + err.Error()
			if serr := h.saveOrchestratorState(st); serr != nil {
				return "", serr
			}
			return "", errors.New(st.Trouble)
		}
	}
	ranIn := st.Dir
	if ranIn == "" {
		ranIn = h.legacyOrchestratorDir()
	}
	resume := st.SessionID
	if moved || !sameDir(ranIn, h.OrchestratorDir) {
		resume = ""
	}
	if _, err := h.launch(st, resume); err != nil {
		return "", err
	}
	why := "it was not running"
	if hl.Running {
		why = "it had not looked at the fleet since " + stamp(hl.LastCheck)
	}
	switch {
	case moved:
		return "moved: restarted in " + h.OrchestratorDir + " as a new conversation", nil
	case resume == "":
		return "restarted in " + h.OrchestratorDir + " as a new conversation: " + why, nil
	}
	return "restarted: " + why, nil
}

// stamp is a moment as the orchestrator's commands print it, "never" for
// one that has not come.
func stamp(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return t.Local().Format("Mon 2 Jan 15:04")
}

// stopSession stops l and waits for the listing to show it without a
// process. claude stop can return before the session has gone, and a
// resume of a session that is still running starts a copy of it beside
// the original, so nothing is resumed until the listing agrees.
func (h Home) stopSession(l Live) error {
	short := l.ID
	if short == "" {
		// Claude Code's short id for a session is the first block of its id.
		short, _, _ = strings.Cut(l.SessionID, "-")
	}
	if out, err := h.claude("stop", short).CombinedOutput(); err != nil {
		return fmt.Errorf("claude stop %s: %s", short, strings.TrimSpace(string(out)))
	}
	for i := 0; i < orchestratorPolls; i++ {
		live, err := h.Live()
		if err == nil && !hasProcess(live, l.SessionID) {
			return nil
		}
		time.Sleep(orchestratorPoll)
	}
	return fmt.Errorf("claude stop %s returned, and the session is still running after %v", short,
		time.Duration(orchestratorPolls)*orchestratorPoll)
}

// hasProcess reports whether the listing shows the session with a process.
func hasProcess(live []Live, sessionID string) bool {
	for _, l := range live {
		if l.SessionID == sessionID && (l.PID != 0 || l.Status != "") {
			return true
		}
	}
	return false
}

// StopOrchestrator stops the orchestrator session and tells the watchdog to
// leave it stopped. Its conversation is kept.
func (h Home) StopOrchestrator() error {
	l, running, err := h.Orchestrator()
	if err != nil {
		return err
	}
	os.Remove(h.orchestratorFile())
	if !running {
		return errors.New("the orchestrator is not running")
	}
	return h.stopSession(l)
}
