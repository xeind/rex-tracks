package restore

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Rex is the running Rex server.
type Rex interface {
	// Started returns the server's start time, or "" when it does not answer.
	Started() string
	// Sessions returns the IDs of the server's sessions.
	Sessions() ([]string, error)
	// Report runs paneReport in a session and returns what it printed, which
	// can be a part of the report when the script fails.
	Report(session string) (string, error)
}

// paneReport is the Lua script that asks the server about every pane of a
// session in one process; a rex call per pane cost about 110 processes a
// scan. It prints one line per block: the block ID, and for a terminal pane
// the foreground pid, its name, its argv0, and Rex's own trusted resume
// command with its arguments joined by the unit separator. That command is
// exact, and keeps the flags the agent ran with, except that a line break in
// an argument becomes a space: a report has one line per pane, and a record
// one line per argument. The last line, "ok", shows that the script listed
// the session's blocks to the end.
const paneReport = `
local terminal = "com.superlogical.terminal"
local listed = rex.session.list_blocks({})
if not listed or not listed.blocks then error("no block list") end
for _, block in ipairs(listed.blocks) do
  local fields = { block.block_id, "", "", "", "" }
  if string.find(block.flavor or "", "terminal", 1, true) then
    local at = { block_id = block.block_id }
    local process = rex.block.call(terminal, "process", at)
    local front = process and process.foreground or {}
    local reported = ""
    local resume = rex.block.call(terminal, "program_resume_records", at)
    for _, record in ipairs(resume and resume.records or {}) do
      if record.chosen and record.trusted then reported = table.concat(record.command, "\31"):gsub("[\r\n]+", " ") end
    end
    fields = { block.block_id, front.pid or "", front.name or "", front.argv0 or "", reported }
  end
  print(table.concat(fields, "\t"))
end
print("ok")
`

// shells are the programs that show an agent has left its pane.
var shells = map[string]bool{"nu": true, "zsh": true, "bash": true, "fish": true, "sh": true, "login": true}

// reportable are the agents found from outside that Rex can restart itself
// once told how: Rex has a rule for codex, and the user adds one for agy.
// Claude Code reports for itself. Cursor is absent: Rex ships no rule for
// it, so a report would only be marked untrusted until the user adds one.
var reportable = map[string]bool{"agy": true, "codex": true}

// settleTime is how long after its start a server may still be opening the
// panes it restores.
const settleTime = 5 * time.Minute

// Scanner records what runs in every pane of the running server.
type Scanner struct {
	Rex    Rex
	State  State
	Home   string
	Probes Probes
	Now    func() time.Time
	// Reporter tells Rex how to resume an agent found from outside. Nil
	// sends no report.
	Reporter Reporter
}

// Scan saves the command of each pane that runs an agent, marks the panes
// whose agent has left, and removes the records of panes the server no
// longer has. It changes nothing when the server does not answer. When a
// session cannot be read, it records the panes of the others and returns an
// error that names the session.
//
// It removes records only when every session answered with its whole block
// list, and not in the first scan of a new server or before settleTime, when
// a restore may still be opening panes.
func (s Scanner) Scan() error {
	started := s.Rex.Started()
	if started == "" {
		return errors.New("the Rex server does not answer")
	}
	fresh, err := s.State.NoteServer(started, s.Now())
	if err != nil {
		return err
	}
	sessions, err := s.Rex.Sessions()
	if err != nil {
		return fmt.Errorf("list the Rex sessions: %w", err)
	}
	live := map[string]bool{}
	var failed []string
	for _, session := range sessions {
		out, err := s.Rex.Report(session)
		lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if err == nil && lines[len(lines)-1] != "ok" {
			err = errors.New("pane report cut short")
		}
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", session, err))
		}
		for _, line := range lines {
			if line == "ok" {
				continue
			}
			name, err := s.pane(line)
			if err != nil {
				return err
			}
			if name != "" {
				live[name] = true
			}
		}
	}
	if len(failed) > 0 {
		return errors.New(strings.Join(failed, "; "))
	}
	if !fresh && settled(started, s.Now()) && len(live) > 0 {
		return s.State.Prune(live)
	}
	return nil
}

// settled reports whether the server started at least settleTime before now.
// A start time it cannot read counts as recent.
func settled(started string, now time.Time) bool {
	at, err := time.Parse(time.RFC3339, started)
	return err == nil && now.Sub(at) >= settleTime
}

// pane handles one line of a report, and returns the record name of the
// block, or "" for a line that holds none.
func (s Scanner) pane(line string) (string, error) {
	f := strings.SplitN(line, "\t", 5)
	if len(f) != 5 {
		return "", nil
	}
	block, err := BlockName(f[0])
	if err != nil {
		return "", nil
	}
	pid, name, argv0 := f[1], filepath.Base(f[2]), filepath.Base(f[3])
	var argv []string
	fromOutside := false
	if f[4] != "" {
		argv = strings.Split(f[4], "\x1f")
	} else if pid != "" {
		if harnesses[argv0] {
			name = argv0
		}
		if harnesses[name] {
			argv = HarnessCommand(s.Home, pid, name, s.Probes)
			fromOutside = reportable[name]
		}
	}
	switch {
	case len(argv) > 0:
		if err = s.State.WriteRecord(block, argv); err == nil && fromOutside {
			err = s.report(block, pid, argv)
		}
	case s.State.hasLiveRecord(block) && shells[name]:
		// The pane's shell is back in front: the agent has left. Another
		// program in front (OpenCode, a tool) says nothing either way.
		err = s.State.MarkExited(block, s.Now())
	}
	return block, err
}

// report tells Rex how to resume the agent of a pane that has no trusted
// record, once for each process and command. It marks the command as reported only
// after a report went out, so a pane whose token cannot be read is tried
// again in the next scan.
func (s Scanner) report(block, pid string, argv []string) error {
	if s.Reporter == nil || s.State.hasReported(block, pid, argv) || !s.Reporter.Report(pid, argv) {
		return nil
	}
	return s.State.MarkReported(block, pid, argv)
}

// CLI runs the rex program.
type CLI struct{ Bin string }

func (c CLI) run(args ...string) ([]byte, error) {
	return output(c.Bin, append([]string{"--autostart=false"}, args...)...)
}

func (c CLI) Started() string {
	out, err := c.run("whoami", "--json")
	if err != nil {
		return ""
	}
	var who struct {
		StartedAt string `json:"started_at"`
	}
	json.Unmarshal(out, &who)
	return who.StartedAt
}

func (c CLI) Sessions() ([]string, error) {
	out, err := c.run("ls", "-q", "--short=false")
	return strings.Fields(string(out)), err
}

func (c CLI) Report(session string) (string, error) {
	out, err := c.run("do", "-s", session, "-e", paneReport)
	return string(out), err
}
