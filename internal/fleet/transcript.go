package fleet

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// entry is one line of a Claude Code transcript, reduced to the fields used
// here.
type entry struct {
	Type        string    `json:"type"`
	IsSidechain bool      `json:"isSidechain"`
	IsMeta      bool      `json:"isMeta"`
	Timestamp   time.Time `json:"timestamp"`
	AiTitle     string    `json:"aiTitle"`
	CustomTitle string    `json:"customTitle"`
	LastPrompt  string    `json:"lastPrompt"`
	Message     struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// text returns the entry's prose. Content is either a plain string or a list
// of blocks, of which only the text blocks count: tool calls, tool results,
// thinking and images are skipped.
func (e entry) text() string {
	var s string
	if json.Unmarshal(e.Message.Content, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(e.Message.Content, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// eachEntry calls fn for every line of a transcript. Lines can run to
// megabytes when they hold a pasted image, so they are read without a length
// limit.
func eachEntry(r io.Reader, fn func(entry)) {
	br := bufio.NewReaderSize(r, 1<<16)
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var e entry
			if json.Unmarshal(line, &e) == nil {
				fn(e)
			}
		}
		if err != nil {
			return
		}
	}
}

// FindTranscript locates a session's transcript by id. Transcripts sit at
// <home>/projects/<project>/<session>.jsonl.
func (h Home) FindTranscript(sessionID string) string {
	m, _ := filepath.Glob(filepath.Join(h.Dir, "projects", "*", filepath.Base(sessionID)+".jsonl"))
	if len(m) == 0 {
		return ""
	}
	return m[0]
}

// Turn is one prompt and the last thing the session said in answer to it.
type Turn struct {
	At      time.Time
	Prompt  string
	Reply   string
	ReplyAt time.Time
}

// readTurns collects the turns of a transcript, oldest first. A turn opens
// at each prompt in the main conversation. Subagent traffic and the
// harness's own injected notes are left out.
func readTurns(path string) ([]Turn, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var turns []Turn
	eachEntry(f, func(e entry) {
		switch {
		case e.IsSidechain || e.IsMeta:
		case e.Type == "user":
			if t := e.text(); t != "" {
				turns = append(turns, Turn{At: e.Timestamp, Prompt: t})
			}
		case e.Type == "assistant" && len(turns) > 0:
			if t := e.text(); t != "" {
				last := &turns[len(turns)-1]
				last.Reply, last.ReplyAt = t, e.Timestamp
			}
		}
	})
	return turns, nil
}

type turnsCache struct {
	modified time.Time
	turns    []Turn
}

var recentCache sync.Map // path -> turnsCache

// RecentTurns returns up to n of the last turns in a transcript, oldest
// first. The view asks again every refresh, so the result is reused until the
// file changes.
func RecentTurns(path string, n int) []Turn {
	info, err := os.Stat(path)
	if path == "" || err != nil {
		return nil
	}
	if c, ok := recentCache.Load(path); ok && c.(turnsCache).modified.Equal(info.ModTime()) {
		return lastN(c.(turnsCache).turns, n)
	}
	turns, err := readTurns(path)
	if err != nil {
		return nil
	}
	recentCache.Store(path, turnsCache{info.ModTime(), turns})
	return lastN(turns, n)
}

func lastN(ts []Turn, n int) []Turn { return ts[max(len(ts)-n, 0):] }
