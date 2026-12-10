package fleet

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// writePast writes the transcript of conversation id under h, in the
// project directory Claude Code would name for cwd, last written at.
func writePast(t *testing.T, h Home, id string, at time.Time, lines ...string) {
	t.Helper()
	path := filepath.Join(h.Dir, "projects", "-proj", id+".jsonl")
	writeLines(t, path, lines...)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func headless(cwd, prompt string) string {
	return fmt.Sprintf(`{"type":"user","entrypoint":"sdk-cli","timestamp":"2026-12-01T10:00:00Z","cwd":%q,"message":{"role":"user","content":%q}}`, cwd, prompt)
}

func TestPastsOfferWhatCanBeResumedNewestFirst(t *testing.T) {
	user := t.TempDir()
	h := Home{Dir: filepath.Join(user, ".claude-work"), OrchestratorDir: filepath.Join(user, "orch")}
	app, gone := filepath.Join(user, "app"), filepath.Join(user, "gone")
	legacy := h.legacyOrchestratorDir()
	for _, d := range []string{app, h.OrchestratorDir, legacy} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	prompt := userPrompt("2026-12-01T10:00:00Z", app, "fix the login")
	writePast(t, h, "named", at.Add(3*time.Hour), prompt,
		`{"type":"ai-title","aiTitle":"Fix login"}`,
		`{"type":"custom-title","customTitle":"auth: login","sessionId":"named"}`)
	writePast(t, h, "titled", at.Add(2*time.Hour), prompt, `{"type":"ai-title","aiTitle":"Fix login"}`)
	writePast(t, h, "untitled", at.Add(time.Hour), prompt, `{"type":"last-prompt","lastPrompt":"fix the login"}`)
	writePast(t, h, "running", at.Add(4*time.Hour), prompt, `{"type":"ai-title","aiTitle":"Still going"}`)
	writePast(t, h, "orchestrator", at.Add(5*time.Hour), userPrompt("2026-12-01T10:00:00Z", h.OrchestratorDir, "tick"), `{"type":"ai-title","aiTitle":"Tick"}`)
	writePast(t, h, "legacy", at.Add(5*time.Hour), userPrompt("2026-12-01T10:00:00Z", legacy, "tick"), `{"type":"ai-title","aiTitle":"Old tick"}`)
	writePast(t, h, "headless", at.Add(6*time.Hour), headless(app, "summarise"), `{"type":"ai-title","aiTitle":"Summary"}`)
	writePast(t, h, "gone", at.Add(7*time.Hour), userPrompt("2026-12-01T10:00:00Z", gone, "hi"), `{"type":"ai-title","aiTitle":"Gone"}`)
	writePast(t, h, "empty", at.Add(8*time.Hour), `{"type":"mode","mode":"normal","sessionId":"empty"}`)

	got := h.Pasts(func(id string) bool { return id == "running" }, 10)
	var ids []string
	for _, p := range got {
		ids = append(ids, p.SessionID)
	}
	if want := []string{"named", "titled", "untitled"}; !slices.Equal(ids, want) {
		t.Fatalf("offered %v, want %v", ids, want)
	}
	if p := got[0]; p.Title != "auth: login" || !p.Named || p.Cwd != app || p.Label() != "auth: login" {
		t.Errorf("named: %+v", p)
	}
	if p := got[1]; p.Title != "Fix login" || p.Named {
		t.Errorf("titled: %+v", p)
	}
	if p := got[2]; p.Title != "" || p.Label() != "fix the login" {
		t.Errorf("untitled: %+v", p)
	}
	if got := h.Pasts(func(string) bool { return false }, 2); len(got) != 2 || got[0].SessionID != "running" {
		t.Errorf("capped at two: %+v", got)
	}
}

func TestResumeArgs(t *testing.T) {
	h := Home{Claude: "/bin/claude"}
	if got := h.ResumeArgs("abc"); !slices.Equal(got, []string{"/bin/claude", "--resume", "abc"}) {
		t.Fatalf("%v", got)
	}
}
