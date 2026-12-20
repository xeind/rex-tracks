package restore

// The way to find a Cursor chat follows agents/cursor.lua of raptorpack
// (github.com/evgeny-golubev/raptorpack), adapted to Go. Copyright (c) 2026
// Evgeny Golubev, MIT.

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// cursorSlack is how far before the process start a chat may begin and still
// count as the process's.
const cursorSlack = 2 * time.Second

var (
	// lsof prints the working folder as: cwd DIR DEVICE SIZE NODE NAME.
	lsofCwd = regexp.MustCompile(`(?m)\scwd\s+DIR\s+\S+\s+\S+\s+\S+\s+(/.+)$`)
	// cursorResume takes the chat from --resume CHAT or --resume=CHAT. A
	// bare --resume opens Cursor's own chat list and names no chat.
	cursorResume = regexp.MustCompile(`(?:^|\s)--resume[= ]([^\s-]\S*)`)
	uuidName     = regexp.MustCompile(`^` + uuid + `$`)
)

// cursorMeta is the part of a chat's meta row that decides who owns it.
type cursorMeta struct {
	// CreatedAt is the creation time in milliseconds.
	CreatedAt float64 `json:"createdAt"`
	// SubagentInfo is set for a subagent's chat, which sits beside its
	// parent's chat in the same folder.
	SubagentInfo json.RawMessage `json:"subagentInfo"`
}

// readCursorMeta returns the meta of the chat database db, or false when it
// cannot be read. The row holds the chat's JSON written in hex.
func readCursorMeta(p Probes, db string) (cursorMeta, bool) {
	var meta cursorMeta
	text, err := hex.DecodeString(p.CursorMeta(db))
	if err != nil || json.Unmarshal(text, &meta) != nil {
		return cursorMeta{}, false
	}
	return meta, true
}

// cursorChat returns the ID of the chat of a Cursor process, or "" when the
// process has none. A process named agent may be any program, so "" is the
// usual answer for it.
//
// Cursor keeps each chat in ~/.cursor/chats/<md5 of the folder>/<ID>/store.db.
// The chat named with --resume wins. Otherwise it is the one chat in the
// process's folder that began since the process started and is not a
// subagent's. Raptorpack takes the newest of several; this takes none, as
// two panes in one folder would share a chat.
func cursorChat(home, pid string, p Probes) string {
	chats := filepath.Join(home, ".cursor/chats")
	if info, err := os.Stat(chats); err != nil || !info.IsDir() {
		return ""
	}
	m := lsofCwd.FindStringSubmatch(p.Lsof(pid))
	if m == nil {
		return ""
	}
	sum := md5.Sum([]byte(m[1]))
	folder := filepath.Join(chats, hex.EncodeToString(sum[:]))

	if r := cursorResume.FindStringSubmatch(p.Args(pid)); r != nil {
		// The ID names a folder and goes into a command, so it must have
		// the shape of a chat ID before it joins a path.
		if !uuidName.MatchString(r[1]) {
			return ""
		}
		if _, ok := readCursorMeta(p, filepath.Join(folder, r[1], "store.db")); !ok {
			return ""
		}
		return r[1]
	}

	started, err := p.Started(pid)
	if err != nil {
		return ""
	}
	since := started.Add(-cursorSlack)
	entries, _ := os.ReadDir(folder)
	var found []string
	for _, e := range entries {
		if !e.IsDir() || !uuidName.MatchString(e.Name()) {
			continue
		}
		db := filepath.Join(folder, e.Name(), "store.db")
		if !changedSince(db, since) && !changedSince(db+"-wal", since) {
			continue
		}
		meta, ok := readCursorMeta(p, db)
		created := time.UnixMilli(int64(meta.CreatedAt))
		if ok && meta.CreatedAt > 0 && !created.Before(since) && !isSet(meta.SubagentInfo) {
			found = append(found, e.Name())
		}
	}
	if len(found) == 1 {
		return found[0]
	}
	return ""
}

// changedSince reports whether the file was modified at or after t. A chat
// that began after t was written to after t, so older files need no look.
func changedSince(path string, t time.Time) bool {
	info, err := os.Stat(path)
	return err == nil && !info.ModTime().Before(t)
}

// isSet reports whether a JSON field holds a value other than null.
func isSet(raw json.RawMessage) bool {
	return len(raw) > 0 && strings.TrimSpace(string(raw)) != "null"
}
