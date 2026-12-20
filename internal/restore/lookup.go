package restore

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/xeind/rex-tracks/internal/adapters"
)

// Probes look at a running process from outside. Tests replace them.
type Probes struct {
	// Lsof returns the output of lsof -p PID: the files the process holds
	// open. Empty when it cannot be read.
	Lsof func(pid string) string
	// Started returns the time the process started.
	Started func(pid string) (time.Time, error)
	// Args returns the command line of the process. Empty when it cannot
	// be read.
	Args func(pid string) string
	// CursorMeta returns the text of the meta row "0" of a Cursor chat
	// database: the chat's JSON in hex. Empty when it cannot be read.
	CursorMeta func(db string) string
}

// SystemProbes runs lsof and ps.
func SystemProbes() Probes {
	return Probes{
		Lsof: func(pid string) string {
			out, _ := exec.Command("lsof", "-p", pid).Output() // lsof exits 1 on a partial listing
			return string(out)
		},
		Started: func(pid string) (time.Time, error) {
			out, err := exec.Command("ps", "-o", "lstart=", "-p", pid).Output()
			if err != nil {
				return time.Time{}, err
			}
			// lstart pads a one-digit day with a space.
			text := strings.Join(strings.Fields(string(out)), " ")
			return time.ParseInLocation("Mon Jan 2 15:04:05 2006", text, time.Local)
		},
		Args: func(pid string) string {
			out, _ := exec.Command("ps", "-ww", "-o", "args=", "-p", pid).Output()
			return strings.TrimSpace(string(out))
		},
		CursorMeta: func(db string) string {
			out, _ := exec.Command("sqlite3", "-readonly", db, "SELECT value FROM meta WHERE key = '0'").Output()
			return strings.TrimSpace(string(out))
		},
	}
}

// harnesses are the programs found from outside when Rex has no record.
// "agent" is Cursor's short name and also a common one, so a pane that runs it
// counts only when cursorChat finds a Cursor chat for it.
var harnesses = map[string]bool{"claude": true, "agy": true, "codex": true, "cursor-agent": true, "agent": true}

// uuid is the ID of an agy conversation or a Codex rollout.
const uuid = `[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`

var (
	agyConversation = regexp.MustCompile(`antigravity-cli/brain/(` + uuid + `)`)
	rolloutName     = regexp.MustCompile(`^rollout-.*(` + uuid + `)\.jsonl$`)
)

// codexBefore and codexAfter bound how far a Codex rollout's
// start time may lie from its process's start time.
const (
	codexBefore = 5 * time.Second
	codexAfter  = 120 * time.Second
)

// HarnessCommand returns the command that reopens the conversation of the
// process pid, which runs the named harness, or nil when it has none.
func HarnessCommand(home, pid, harness string, p Probes) []string {
	switch harness {
	case "claude":
		// Claude Code keeps one file per running process with its conversation.
		data, err := os.ReadFile(filepath.Join(home, ".claude/sessions", pid+".json"))
		if err != nil {
			return nil
		}
		var file struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(data, &file) != nil {
			return nil
		}
		argv, err := adapters.ResumeArgv("claude", file.SessionID)
		if err != nil {
			return nil
		}
		return argv
	case "agy":
		// agy keeps its conversation's folder open; the folder's name is the ID.
		var ids []string
		for _, m := range agyConversation.FindAllStringSubmatch(p.Lsof(pid), -1) {
			if !slices.Contains(ids, m[1]) {
				ids = append(ids, m[1])
			}
		}
		if len(ids) == 1 {
			return []string{"agy", "--conversation", ids[0]}
		}
	case "codex":
		if id := codexRollout(home, pid, p); id != "" {
			return []string{"codex", "resume", id}
		}
	case "cursor-agent", "agent":
		if id := cursorChat(home, pid, p); id != "" {
			if argv, err := adapters.ResumeArgv("cursor", id); err == nil {
				return argv
			}
		}
	}
	return nil
}

// codexRollout returns the ID of the conversation of a Codex process. Codex
// names each conversation file rollout-<start time>-<ID>.jsonl and only
// sometimes holds it open, so it falls back to the file whose start time
// follows the process start by under 2 minutes.
func codexRollout(home, pid string, p Probes) string {
	sessions := filepath.Join(home, ".codex/sessions")
	open := regexp.MustCompile(regexp.QuoteMeta(sessions) + `/[^ ]*rollout[^ ]*\.jsonl`)
	if path := open.FindString(p.Lsof(pid)); path != "" {
		if m := rolloutName.FindStringSubmatch(filepath.Base(path)); m != nil {
			return m[1]
		}
		return ""
	}
	started, err := p.Started(pid)
	if err != nil {
		return ""
	}
	entries, _ := os.ReadDir(filepath.Join(sessions, started.Format("2006/01/02")))
	for _, e := range entries {
		m := rolloutName.FindStringSubmatch(e.Name())
		if m == nil || len(e.Name()) < 27 {
			continue
		}
		at, err := time.ParseInLocation("2006-01-02T15-04-05", e.Name()[8:27], time.Local)
		if err == nil && !at.Before(started.Add(-codexBefore)) && !at.After(started.Add(codexAfter)) {
			return m[1]
		}
	}
	return ""
}
