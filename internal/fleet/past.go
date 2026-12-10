package fleet

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Past is a conversation of this home that `claude --resume` can pick
// up again: what its transcript says about it.
type Past struct {
	SessionID string
	Cwd       string // where it ran, and where it resumes
	// Title is what the list would call it: the name its owner gave it,
	// else the title Claude Code generated, "" for neither.
	Title      string
	Named      bool
	LastPrompt string
	Modified   time.Time // when the transcript was last written
	// Headless says it ran under claude -p, as the digest and scripted
	// agents do, which leaves nothing to resume by hand.
	Headless bool
}

// Label is what the resume picker calls it: its title, else its last
// prompt, else its id.
func (p Past) Label() string {
	switch {
	case p.Title != "":
		return p.Title
	case p.LastPrompt != "":
		return p.LastPrompt
	}
	return p.SessionID
}

// PastLimit is how many conversations Pasts offers at most.
const PastLimit = 50

// pastFile is a top-level transcript, before it is read.
type pastFile struct {
	path     string
	id       string
	modified time.Time
}

// Pasts lists the conversations of this home that can be resumed, newest
// first, at most n of them. running says whether a session runs now, and
// one that does is left out, as are the orchestrator's, headless runs,
// conversations that never got a prompt, and those whose directory has
// gone, since claude resumes a conversation only from where it ran.
func (h Home) Pasts(running func(id string) bool, n int) []Past {
	paths, _ := filepath.Glob(filepath.Join(h.Dir, "projects", "*", "*.jsonl"))
	var files []pastFile
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			files = append(files, pastFile{path: p, id: strings.TrimSuffix(filepath.Base(p), ".jsonl"), modified: info.ModTime()})
		}
	}
	exists := func(dir string) bool {
		info, err := os.Stat(dir)
		return err == nil && info.IsDir()
	}
	return choosePasts(files, n, func(f pastFile) (Past, bool) {
		if running(f.id) {
			return Past{}, false
		}
		p, err := readPast(f)
		if err != nil {
			return Past{}, false
		}
		return p, resumable(p, h.OrchestratorDir, h.legacyOrchestratorDir()) && exists(p.Cwd)
	})
}

// choosePasts orders files newest first, ties by path, and keeps the
// first n that take says to, reading no further once it has them.
func choosePasts(files []pastFile, n int, take func(pastFile) (Past, bool)) []Past {
	files = slices.Clone(files)
	slices.SortFunc(files, func(a, b pastFile) int {
		if c := b.modified.Compare(a.modified); c != 0 {
			return c
		}
		return strings.Compare(a.path, b.path)
	})
	var out []Past
	for _, f := range files {
		if len(out) >= n {
			break
		}
		if p, ok := take(f); ok {
			out = append(out, p)
		}
	}
	return out
}

// resumable says whether a conversation read from its transcript is one
// to offer: interactive, with a prompt in it, and in none of the
// orchestrator's directories, where it runs now and where it ran before
// its default moved. The orchestrator restarts itself.
func resumable(p Past, orchestratorDirs ...string) bool {
	return !p.Headless && p.Cwd != "" && !slices.Contains(orchestratorDirs, p.Cwd) && (p.Title != "" || p.LastPrompt != "")
}

var cwdKey = []byte(`"cwd":"`)

// readPast reads what the picker needs from f's transcript. The titles
// fold as the list's do. Only the lines that carry them are decoded,
// and the first one that names the directory, since the rest are most
// of a transcript and some run to megabytes.
func readPast(f pastFile) (Past, error) {
	file, err := os.Open(f.path)
	if err != nil {
		return Past{}, err
	}
	defer file.Close()
	p := Past{SessionID: f.id, Modified: f.modified}
	var fold folded
	cwdRead := false
	br := bufio.NewReaderSize(file, 1<<16)
	for {
		line, err := br.ReadBytes('\n')
		switch {
		case bytes.Contains(line, typeAiTitle), bytes.Contains(line, typeCustomTitle), bytes.Contains(line, typeLastPrompt):
			fold.line(line)
		case !cwdRead && bytes.Contains(line, cwdKey):
			var e struct {
				Cwd        string `json:"cwd"`
				Entrypoint string `json:"entrypoint"`
			}
			if json.Unmarshal(line, &e) == nil && e.Cwd != "" {
				p.Cwd, p.Headless, cwdRead = e.Cwd, e.Entrypoint == "sdk-cli", true
			}
		}
		if err != nil {
			break
		}
	}
	p.Title, p.Named, p.LastPrompt = fold.title(), fold.customTitle != "", fold.lastPrompt
	return p, nil
}

// ResumeArgs is the command line that resumes the conversation id in
// the terminal. Like NewArgs it only builds the line, which a pane runs
// in the conversation's own directory with ClaudeEnv.
func (h Home) ResumeArgs(id string) []string { return []string{h.Claude, "--resume", id} }
