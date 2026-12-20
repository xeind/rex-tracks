package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/xeind/rex-tracks/internal/session"
)

// codexID is a Codex session ID: a lower-case UUID (version 7). It comes
// from a file name and from the first line of the file.
var codexID = claudeID

// rolloutName is the name of a Codex session file: rollout-<start time>-<ID>.jsonl.
var rolloutName = regexp.MustCompile(`^rollout-.+-([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.jsonl$`)

// codexScanLimit is how many bytes of a file's head the adapter reads to
// find the first prompt.
//
// Measured on this Mac (codex-cli 0.174.0, 32 files, 2026-12-20): every
// file opens with Codex's own instructions, 220 to 290 KB of them in about
// ten lines, before the first prompt. Line 0 is a session_meta line of
// 16 to 32 KB with payload.id, payload.cwd, payload.source ("exec",
// "vscode") and payload.thread_source ("user"). The prompt is the first
// {"type":"response_item","payload":{"type":"message","role":"user",
// "content":[{"type":"input_text","text":...}]}} whose text is not
// Codex's own: "# AGENTS.md instructions ..." and "<environment_context>
// ..." come first as user messages too. A subagent's file has
// thread_source "subagent" and an object in payload.source; 11 of the 32
// files are such, and 9 of those hold a second session_meta. 1 MiB leaves
// room for the next version's instructions to grow.
const codexScanLimit = 1 << 20

// Codex reads Codex sessions: Root/YYYY/MM/DD/rollout-<time>-<id>.jsonl.
type Codex struct {
	// Root is ~/.codex/sessions.
	Root string
}

func (Codex) Name() string { return "codex" }

// codexLine holds the fields of a Codex line that a list needs.
type codexLine struct {
	Type    string `json:"type"`
	Payload struct {
		Type         string          `json:"type"`
		ID           string          `json:"id"`
		Cwd          string          `json:"cwd"`
		Source       json.RawMessage `json:"source"`
		ThreadSource string          `json:"thread_source"`
		Role         string          `json:"role"`
		Content      json.RawMessage `json:"content"`
	} `json:"payload"`
}

// isSubagent reports whether a session_meta line opens a subagent's file,
// which sits beside its parent's and is not a conversation to resume.
func (l codexLine) isSubagent() bool {
	return l.Payload.ThreadSource == "subagent" || strings.HasPrefix(strings.TrimSpace(string(l.Payload.Source)), "{")
}

// codexPrompt returns the first text a person typed in the content of a
// user message, or "" when the message holds only Codex's own context.
func codexPrompt(content json.RawMessage) string {
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(content, &blocks) != nil {
		return ""
	}
	for _, b := range blocks {
		text := strings.TrimSpace(b.Text)
		if b.Type == "input_text" && text != "" && !strings.HasPrefix(text, "<") && !strings.HasPrefix(text, "# AGENTS.md instructions") {
			return text
		}
	}
	return ""
}

// rolloutFiles returns the session files under root, newest first. A
// folder that cannot be read counts as empty.
func rolloutFiles(root string) []candidate {
	var out []candidate
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !rolloutName.MatchString(d.Name()) {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			out = append(out, candidate{path, info.ModTime()})
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].mtime.After(out[j].mtime) })
	return out
}

func (c Codex) List(ctx context.Context, q session.Query) ([]session.Session, error) {
	var out []session.Session
	for _, f := range rolloutFiles(c.Root) {
		if len(out) >= q.Limit {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		id := rolloutName.FindStringSubmatch(filepath.Base(f.path))[1]
		if !codexID.MatchString(id) {
			continue
		}
		cwd, title := "", ""
		first := true
		// The first line decides whether the file is wanted, so a file of
		// another folder costs one line, not the whole instructions block.
		err := scanHead(f.path, codexScanLimit, func(line []byte) bool {
			var l codexLine
			if json.Unmarshal(line, &l) != nil {
				return first
			}
			if first {
				first = false
				if l.Type != "session_meta" || l.Payload.ID != id || l.isSubagent() {
					return true
				}
				cwd = l.Payload.Cwd
				return cwd == "" || (!q.All && filepath.Clean(cwd) != q.Cwd)
			}
			if l.Type == "response_item" && l.Payload.Type == "message" && l.Payload.Role == "user" {
				title = cleanTitle(codexPrompt(l.Payload.Content))
			}
			return title != ""
		})
		if err != nil || cwd == "" || title == "" || (!q.All && filepath.Clean(cwd) != q.Cwd) {
			continue
		}
		out = append(out, session.Session{
			ID:          id,
			Agent:       "codex",
			Title:       title,
			Cwd:         cwd,
			UpdatedUnix: f.mtime.Unix(),
			ResumeArgv:  codexResumeArgv(id),
		})
	}
	return out, nil
}

// Recap is not built for Codex yet.
func (Codex) Recap(cwd, id string) (Recap, error) {
	return Recap{}, errors.New("recap is not available for codex sessions")
}
