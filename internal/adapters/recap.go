package adapters

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Recap is what a session set out to do and where it stopped, read from
// its file without starting the agent.
type Recap struct {
	// Goal is the first prompt a person typed.
	Goal string `json:"goal"`
	// LastPrompt is the newest prompt a person typed.
	LastPrompt string `json:"last_prompt"`
	// LastReply is the newest text the agent wrote.
	LastReply string `json:"last_reply"`
	// Branch is the git branch of the newest line that names one. Pi
	// records none, so it is empty there.
	Branch string `json:"branch,omitempty"`
}

// HasRecap reports whether Recap reads the sessions of agent. The other
// adapters return an error from Recap.
func HasRecap(agent string) bool { return agent == "claude" || agent == "pi" }

// recapWindow is how many bytes a recap reads from each end of a file:
// more than a list reads, because a long tool output can push the last
// prompt far from the end, and a recap reads one file only.
const recapWindow = 1 << 20

// maxRecapRunes is the longest text a recap field holds; a longer one is
// cut and ends with "…".
const maxRecapRunes = 1200

// cutText drops control characters from s but newline and tab, trims it,
// and cuts it to maxRecapRunes runes. The recap prints to a terminal, and
// an escape sequence in a session's text must not reach it as one.
func cutText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= maxRecapRunes {
		return s
	}
	return string([]rune(s)[:maxRecapRunes]) + "…"
}

// typedPrompt returns the text of a prompt a person typed, or "" for a
// line Claude Code writes on its own: a slash command, a command's output,
// or a tool result.
func typedPrompt(text string) string {
	if strings.HasPrefix(strings.TrimSpace(text), "<") {
		return ""
	}
	return cutText(text)
}

// Recap reads the session id of folder cwd. The ID must pass the
// validator, so it cannot name a file outside the folder's directory.
func (c Claude) Recap(cwd, id string) (Recap, error) {
	if !claudeID.MatchString(id) {
		return Recap{}, fmt.Errorf("%q is not a claude session ID", id)
	}
	head, tail, err := readEndsWindow(filepath.Join(c.Root, claudeDir(cwd), id+".jsonl"), recapWindow)
	if err != nil {
		return Recap{}, err
	}
	var r Recap
	prompt := func(l claudeLine) string {
		if l.Type != "user" || l.IsMeta || l.Message == nil {
			return ""
		}
		return typedPrompt(textOf(l.Message.Content))
	}
	for _, l := range parseClaude(head) {
		if r.Goal = prompt(l); r.Goal != "" {
			break
		}
	}
	lines := parseClaude(tail)
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		if r.LastPrompt == "" {
			r.LastPrompt = prompt(l)
		}
		if r.LastReply == "" && l.Type == "assistant" && l.Message != nil {
			r.LastReply = cutText(textOf(l.Message.Content))
		}
		// "HEAD" is a detached checkout and names no branch.
		if r.Branch == "" && l.GitBranch != "HEAD" {
			r.Branch = cutText(l.GitBranch)
		}
	}
	return r, nil
}

// Recap reads the session id of folder cwd: the file whose name ends in
// _<id>.jsonl and whose header holds the same ID.
func (p Pi) Recap(cwd, id string) (Recap, error) {
	if !piID.MatchString(id) {
		return Recap{}, fmt.Errorf("%q is not a pi session ID", id)
	}
	// piID allows no glob character, so the pattern matches the ID only.
	matches, err := filepath.Glob(filepath.Join(p.Root, piDir(cwd), "*_"+id+".jsonl"))
	if err != nil {
		return Recap{}, err
	}
	for _, path := range matches {
		head, tail, err := readEndsWindow(path, recapWindow)
		if err != nil {
			continue
		}
		headLines := parsePi(head)
		if len(headLines) == 0 || headLines[0].Type != "session" || headLines[0].ID != id {
			continue
		}
		text := func(l piLine, role string) string {
			if l.Type != "message" || l.Message == nil || l.Message.Role != role {
				return ""
			}
			return cutText(textOf(l.Message.Content))
		}
		var r Recap
		for _, l := range headLines {
			if r.Goal = text(l, "user"); r.Goal != "" {
				break
			}
		}
		lines := parsePi(tail)
		for i := len(lines) - 1; i >= 0 && (r.LastPrompt == "" || r.LastReply == ""); i-- {
			if r.LastPrompt == "" {
				r.LastPrompt = text(lines[i], "user")
			}
			if r.LastReply == "" {
				r.LastReply = text(lines[i], "assistant")
			}
		}
		return r, nil
	}
	return Recap{}, fmt.Errorf("no pi session %s in %s", id, cwd)
}
