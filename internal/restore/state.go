// Package restore brings agent panes back after a Rex restart. Rex
// restores every pane and resumes a program that reported a resume command
// to it. Two gaps remain: an agent that reports nothing (agy), and a
// program that macOS ends before the Rex server, which makes Rex drop its
// record. So scan keeps its own record for each pane, found by looking at
// the pane from outside, and command prints it when a restored pane starts.
// For agy and Codex found that way, scan also reports the command to Rex
// (report.go), so that Rex can restart them itself.
//
// The state folder, in ~/.local/state/resume-rex-harnesses (or
// RESUME_REX_HARNESSES_STATE), keeps the layout of the zsh script this
// replaces:
//
//	BLOCK         the command, one argument per line
//	BLOCK.exited  epoch seconds at which a scan first saw the agent gone
//	BLOCK.reported  the pid of the process last reported to Rex for the
//	              pane, then its command in the form of BLOCK
//	server        the Rex server's start time, then the epoch seconds of
//	              the last scan that saw it running
//	previous_end  the last scan that saw the server before this one
package restore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// GraceSeconds is how long before the server's end an agent may have left
// its pane and still count as running. On a Mac restart, macOS ends the
// agent about 10 s before the Rex server, and a scan can be up to 5 minutes
// late in seeing either event.
const GraceSeconds = 630

// ErrNoRecord means the pane has nothing to resume.
var ErrNoRecord = errors.New("no record")

// blockID is the name of a pane's record: a block ID without "block:".
var blockID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// StateDir returns the state folder.
func StateDir() (string, error) {
	if dir := os.Getenv("RESUME_REX_HARNESSES_STATE"); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local/state/resume-rex-harnesses"), nil
}

// State is the state folder.
type State struct{ Dir string }

// BlockName turns the ID Rex gives a block, with or without "block:", into
// a record name. It refuses anything but a UUID, so an ID cannot name a
// file outside the folder.
func BlockName(id string) (string, error) {
	name := strings.TrimPrefix(id, "block:")
	if !blockID.MatchString(name) {
		return "", fmt.Errorf("%q is not a block ID", id)
	}
	return name, nil
}

// write puts a file in place whole: a restored pane may read it during a
// scan.
func (s State) write(name, content string) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(s.Dir, name)
	if err := os.WriteFile(path+".new", []byte(content), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

func (s State) read(name string) (string, bool) {
	b, err := os.ReadFile(filepath.Join(s.Dir, name))
	return string(b), err == nil
}

func (s State) remove(names ...string) {
	for _, n := range names {
		os.Remove(filepath.Join(s.Dir, n))
	}
}

// WriteRecord saves the command of a pane, one argument per line, and
// clears its exited mark. It leaves an unchanged record alone.
func (s State) WriteRecord(block string, argv []string) error {
	content := strings.Join(argv, "\n") + "\n"
	if old, ok := s.read(block); !ok || strings.TrimRight(old, "\n") != strings.TrimRight(content, "\n") {
		if err := s.write(block, content); err != nil {
			return err
		}
	}
	s.remove(block + ".exited")
	return nil
}

// Record returns the saved command of a pane.
func (s State) Record(block string) ([]string, bool) {
	text, ok := s.read(block)
	if !ok {
		return nil, false
	}
	return strings.Split(strings.TrimRight(text, "\n"), "\n"), true
}

// MarkReported records that a report of the command went to Rex for the
// process pid, so the scan sends none again for that process and command,
// whatever Rex made of it. Rex keeps a record only while its process runs,
// so a new process, such as the one Rex resumes after a restart, is
// reported again.
func (s State) MarkReported(block, pid string, argv []string) error {
	return s.write(block+".reported", pid+"\n"+strings.Join(argv, "\n")+"\n")
}

// hasReported reports whether a report of argv went to Rex for the pane's
// process pid.
func (s State) hasReported(block, pid string, argv []string) bool {
	old, ok := s.read(block + ".reported")
	return ok && strings.TrimRight(old, "\n") == pid+"\n"+strings.Join(argv, "\n")
}

// MarkExited records the time a scan first saw the agent gone.
func (s State) MarkExited(block string, now time.Time) error {
	return s.write(block+".exited", strconv.FormatInt(now.Unix(), 10)+"\n")
}

// hasLiveRecord reports whether a pane has a record that is not marked exited.
func (s State) hasLiveRecord(block string) bool {
	_, record := s.read(block)
	_, exited := s.read(block + ".exited")
	return record && !exited
}

// seconds reads the epoch seconds of a state file; a missing or damaged
// file reads as 0.
func seconds(text string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
	return n
}

// serverLines returns the two lines of the server file: the server's start
// time and the epoch seconds of the last scan that saw it.
func (s State) serverLines() (started, seen string, ok bool) {
	text, ok := s.read("server")
	if !ok {
		return "", "", false
	}
	lines := strings.SplitN(text, "\n", 3)
	started = lines[0]
	if len(lines) > 1 {
		seen = lines[1]
	}
	return started, seen, true
}

// NoteServer records that a scan saw the server started at the given time.
// When it is a new server, the old one's last seen time moves to
// previous_end. It reports whether the server is new.
func (s State) NoteServer(started string, now time.Time) (fresh bool, err error) {
	old, seen, ok := s.serverLines()
	if ok && old != started {
		fresh = true
		if err := s.write("previous_end", seen+"\n"); err != nil {
			return false, err
		}
	}
	return fresh, s.write("server", started+"\n"+strconv.FormatInt(now.Unix(), 10)+"\n")
}

// Command returns the command to run in a restored pane. serverStarted
// gives the running server's start time; it runs only when a pane is marked
// exited. When the agent left more than GraceSeconds before the server
// ended, the user quit it: the record is removed and the pane resumes
// nothing. When the time the server ended is unknown, that counts as long
// ago.
func (s State) Command(block string, serverStarted func() string) ([]string, error) {
	argv, ok := s.Record(block)
	if !ok {
		return nil, ErrNoRecord
	}
	if exited, marked := s.read(block + ".exited"); marked {
		var ended int64
		if started, seen, ok := s.serverLines(); ok && started != serverStarted() {
			ended = seconds(seen)
		} else if prev, ok := s.read("previous_end"); ok {
			ended = seconds(prev)
		}
		if ended == 0 || ended-seconds(exited) > GraceSeconds {
			s.remove(block, block+".exited")
			return nil, ErrNoRecord
		}
		s.remove(block + ".exited")
	}
	return argv, nil
}

// Status lists the recorded panes, one line each, sorted by block.
func (s State) Status() ([]string, error) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var lines []string
	for _, e := range entries {
		if !blockID.MatchString(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		argv, _ := s.Record(e.Name())
		line := e.Name() + "  " + strings.Join(argv, " ")
		if _, exited := s.read(e.Name() + ".exited"); exited {
			line += "  (left the pane)"
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// Prune removes the record and marks of every pane that is not in
// live.
func (s State) Prune(live map[string]bool) error {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := strings.TrimSuffix(strings.TrimSuffix(e.Name(), ".exited"), ".reported")
		if blockID.MatchString(name) && !live[name] {
			s.remove(e.Name())
		}
	}
	return nil
}
