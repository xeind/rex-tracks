package adapters

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/xeind/rex-tracks/internal/session"
)

// piID is the ID in a pi session header. The first character is a letter
// or a digit, so that the ID cannot read as a flag after --session.
var piID = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{3,127}$`)

// Pi reads pi sessions: Root/--<folder>--/<time>_<id>.jsonl.
type Pi struct {
	// Root is ~/.pi/agent/sessions.
	Root string
}

func (Pi) Name() string { return "pi" }

// piDir is the folder name pi gives a working directory: the path without
// its first "/", every "/" as "-", between "--" and "--". Two folders can
// share a name, so the cwd field in each file decides.
func piDir(cwd string) string {
	return "--" + strings.ReplaceAll(strings.TrimPrefix(cwd, "/"), "/", "-") + "--"
}

// piLine holds the fields of a pi line that a list needs.
type piLine struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Cwd     string `json:"cwd"`
	Name    string `json:"name"`
	Message *struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func parsePi(lines [][]byte) []piLine {
	out := make([]piLine, 0, len(lines))
	for _, raw := range lines {
		var l piLine
		if json.Unmarshal(raw, &l) == nil {
			out = append(out, l)
		}
	}
	return out
}

func (p Pi) List(_ context.Context, q session.Query) ([]session.Session, error) {
	dirs := []string{filepath.Join(p.Root, piDir(q.Cwd))}
	if q.All {
		var err error
		if dirs, err = subdirs(p.Root); err != nil {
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
		head, tail, err := readEnds(f.path)
		if err != nil {
			continue
		}
		headLines, tailLines := parsePi(head), parsePi(tail)
		if len(headLines) == 0 || headLines[0].Type != "session" {
			continue
		}
		header := headLines[0]
		if !piID.MatchString(header.ID) || header.Cwd == "" {
			continue
		}
		if !q.All && filepath.Clean(header.Cwd) != q.Cwd {
			continue
		}
		title := piTitle(headLines, tailLines)
		if title == "" {
			continue
		}
		out = append(out, session.Session{
			ID:          header.ID,
			Agent:       "pi",
			Title:       title,
			Cwd:         header.Cwd,
			UpdatedUnix: f.mtime.Unix(),
			ResumeArgv:  piResumeArgv(header.ID),
		})
	}
	return out, nil
}

// piTitle takes the newest session_info name, in the tail and then the
// head, then the first user message of the head.
func piTitle(head, tail []piLine) string {
	for _, lines := range [][]piLine{tail, head} {
		for i := len(lines) - 1; i >= 0; i-- {
			if lines[i].Type == "session_info" && cleanTitle(lines[i].Name) != "" {
				return cleanTitle(lines[i].Name)
			}
		}
	}
	for _, l := range head {
		if l.Type == "message" && l.Message != nil && l.Message.Role == "user" {
			if t := cleanTitle(textOf(l.Message.Content)); t != "" {
				return t
			}
		}
	}
	return ""
}
