package adapters

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/xeind/rex-tracks/internal/session"
)

// claudeID is a session UUID in lower case. The ID comes from a file name,
// and a name can hold any character but "/".
var claudeID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

var nonAlphanumeric = regexp.MustCompile(`[^A-Za-z0-9]`)

// Claude reads Claude Code sessions: Root/<encoded folder>/<uuid>.jsonl.
type Claude struct {
	// Root is ~/.claude/projects.
	Root string
}

func (Claude) Name() string { return "claude" }

// claudeDir is the folder name Claude Code gives a working directory: every
// character but a letter or a digit becomes "-". Two folders can share a
// name, so the cwd field in each file decides.
func claudeDir(cwd string) string {
	return nonAlphanumeric.ReplaceAllString(cwd, "-")
}

// claudeLine holds the fields of a Claude Code line that a list needs.
type claudeLine struct {
	Type        string `json:"type"`
	Cwd         string `json:"cwd"`
	GitBranch   string `json:"gitBranch"`
	IsSidechain bool   `json:"isSidechain"`
	IsMeta      bool   `json:"isMeta"`
	LastPrompt  string `json:"lastPrompt"`
	AITitle     string `json:"aiTitle"`
	Message     *struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func parseClaude(lines [][]byte) []claudeLine {
	out := make([]claudeLine, 0, len(lines))
	for _, raw := range lines {
		var l claudeLine
		if json.Unmarshal(raw, &l) != nil || l.IsSidechain {
			continue
		}
		out = append(out, l)
	}
	return out
}

func (c Claude) List(_ context.Context, q session.Query) ([]session.Session, error) {
	dirs := []string{filepath.Join(c.Root, claudeDir(q.Cwd))}
	if q.All {
		var err error
		if dirs, err = subdirs(c.Root); err != nil {
			return nil, err
		}
	}
	files, err := jsonlFiles(dirs)
	if err != nil {
		return nil, err
	}
	var out []session.Session
	for _, f := range files {
		if len(out) >= q.Limit {
			break
		}
		id := strings.TrimSuffix(filepath.Base(f.path), ".jsonl")
		if !claudeID.MatchString(id) {
			continue
		}
		head, tail, err := readEnds(f.path)
		if err != nil {
			continue
		}
		headLines, tailLines := parseClaude(head), parseClaude(tail)
		cwd := ""
		for _, l := range headLines {
			if l.Cwd != "" {
				cwd = l.Cwd
				break
			}
		}
		if cwd == "" || (!q.All && filepath.Clean(cwd) != q.Cwd) {
			continue
		}
		title := claudeTitle(headLines, tailLines)
		if title == "" {
			continue
		}
		out = append(out, session.Session{
			ID:          id,
			Agent:       "claude",
			Title:       title,
			Cwd:         cwd,
			UpdatedUnix: f.mtime.Unix(),
			ResumeArgv:  claudeResumeArgv(id),
		})
	}
	return out, nil
}

// claudeTitle takes the newest last-prompt or ai-title line of the tail,
// then the first user message of the head.
func claudeTitle(head, tail []claudeLine) string {
	for i := len(tail) - 1; i >= 0; i-- {
		l := tail[i]
		if l.Type == "last-prompt" && cleanTitle(l.LastPrompt) != "" {
			return cleanTitle(l.LastPrompt)
		}
		if l.Type == "ai-title" && cleanTitle(l.AITitle) != "" {
			return cleanTitle(l.AITitle)
		}
	}
	for _, l := range head {
		if l.Type == "user" && !l.IsMeta && l.Message != nil {
			if t := cleanTitle(textOf(l.Message.Content)); t != "" {
				return t
			}
		}
	}
	return ""
}
