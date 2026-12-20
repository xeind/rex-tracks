// Package adapters reads the session files of each coding agent. An adapter
// reads the head and the tail of a file, never the whole of it: session
// files grow to many megabytes, and the fields a list needs sit at their
// two ends.
package adapters

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xeind/rex-tracks/internal/session"
)

// Adapter lists the sessions of one agent and recaps one of them. List
// returns early with an error when ctx ends, if it can; an adapter that
// only reads files may ignore ctx, and ListAll then stops waiting for it.
type Adapter interface {
	Name() string
	List(ctx context.Context, q session.Query) ([]session.Session, error)
	Recap(cwd, id string) (Recap, error)
}

// windowSize is how many bytes an adapter reads from each end of a file.
const windowSize = 64 << 10

// maxTitleRunes is the longest title an adapter returns.
const maxTitleRunes = 200

// candidate is a session file and its modification time.
type candidate struct {
	path  string
	mtime time.Time
}

// jsonlFiles returns the *.jsonl files directly inside each of dirs,
// newest first. A directory that does not exist counts as empty.
func jsonlFiles(dirs []string) ([]candidate, error) {
	var out []candidate
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
				continue
			}
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			out = append(out, candidate{filepath.Join(dir, e.Name()), info.ModTime()})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].mtime.After(out[j].mtime) })
	return out, nil
}

// subdirs returns the directories directly inside root, or nil when root
// does not exist.
func subdirs(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, filepath.Join(root, e.Name()))
		}
	}
	return out, nil
}

// readEnds returns the whole lines in the first and the last windowSize
// bytes of the file. A file under two windows is read once, and head and
// tail are the same lines. A line cut by a window's edge is dropped.
func readEnds(path string) (head, tail [][]byte, err error) {
	return readEndsWindow(path, windowSize)
}

// readEndsWindow is readEnds with a window of the given size.
func readEndsWindow(path string, window int64) (head, tail [][]byte, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	size := info.Size()
	if size <= 2*window {
		data, err := io.ReadAll(f)
		if err != nil {
			return nil, nil, err
		}
		lines := splitLines(data)
		return lines, lines, nil
	}
	// The lines point into their buffers, so each end has its own.
	headBuf := make([]byte, window)
	if _, err := f.ReadAt(headBuf, 0); err != nil {
		return nil, nil, err
	}
	if i := bytes.LastIndexByte(headBuf, '\n'); i >= 0 {
		head = splitLines(headBuf[:i])
	}
	tailBuf := make([]byte, window)
	if _, err := f.ReadAt(tailBuf, size-window); err != nil {
		return nil, nil, err
	}
	if i := bytes.IndexByte(tailBuf, '\n'); i >= 0 {
		tail = splitLines(tailBuf[i+1:])
	}
	return head, tail, nil
}

// scanHead passes the lines of the first limit bytes of the file to fn,
// in order, until fn returns true. The reader holds one line at a time, so
// a long line costs only its length. A line cut by the limit reaches fn
// incomplete, and fn skips it because it does not parse.
func scanHead(path string, limit int64, fn func(line []byte) (stop bool)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReaderSize(io.LimitReader(f, limit), windowSize)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			// The last line has no newline: the file ends, or the limit cut it.
			if line = bytes.TrimSpace(line); len(line) > 0 {
				fn(line)
			}
			return nil
		}
		if line = bytes.TrimSpace(line); len(line) > 0 && fn(line) {
			return nil
		}
	}
}

func splitLines(data []byte) [][]byte {
	var out [][]byte
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		if line = bytes.TrimSpace(line); len(line) > 0 {
			out = append(out, line)
		}
	}
	return out
}

// textOf returns the text of a message's content: a JSON string, or the
// first block of type "text" in an array of blocks.
func textOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		for _, b := range blocks {
			if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
				return b.Text
			}
		}
	}
	return ""
}

// cleanTitle puts a title on one line, with single spaces, and cuts it to
// maxTitleRunes runes.
func cleanTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= maxTitleRunes {
		return s
	}
	return string([]rune(s)[:maxTitleRunes])
}
