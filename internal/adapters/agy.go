package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/xeind/rex-tracks/internal/session"
)

// agyID is an agy conversation ID: a lower-case UUID. It is the name of
// the conversation's folder and database, and a key of the metadata file.
var agyID = claudeID

// Agy reads agy (Antigravity CLI) conversations.
//
// Measured on this Mac (agy, 63 conversations, 2026-12-20). A conversation
// is conversations/<id>.db (SQLite; `sqlite3` cannot open it) and
// brain/<id>/.system_generated/logs/transcript.jsonl, a log of steps
// (step_index, source, type, created_at, content) that names no folder.
// The folder and the title are in cache/conversation_metadata.json, the
// file `agy conversations list` and the CLI's own picker use:
//
//	{"conversations": {"<id>": {
//	  "is_internal": false,
//	  "last_modified_time": "2026-12-05T08:51:21.016541783+08:00",
//	  "summary": {"Title": "...", "Preview": "...", "NumSteps": 289,
//	    "WorkspaceURIs": ["file:///Users/x/dev/app"],
//	    "Archived": false, "Internal": false, ...}}}}
//
// It held all 63 conversations. last_modified_time equals the MODIFIED
// column of `agy conversations list`. 14 entries are internal and have no
// summary; of 49 summaries, 46 name one folder and 3 name none; 12 have an
// empty Title, and 11 of those have a Preview. Each held 0 or 1 URIs; a
// conversation with --add-dir may name more, and any of them counts. The
// file is small (52 KB for 63 conversations), so the adapter reads all of
// it. For 2 of 63 conversations its last_modified_time differed from the
// database file's time by 37 and 56 minutes. Whether agy writes a new
// conversation to it at once is unproven; until it does, the conversation
// is missing from a list.
type Agy struct {
	// Root is ~/.gemini/antigravity-cli.
	Root string
}

func (Agy) Name() string { return "agy" }

func (a Agy) List(_ context.Context, q session.Query) ([]session.Session, error) {
	data, err := os.ReadFile(filepath.Join(a.Root, "cache", "conversation_metadata.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var meta struct {
		Conversations map[string]struct {
			IsInternal   bool   `json:"is_internal"`
			LastModified string `json:"last_modified_time"`
			Summary      *struct {
				Title         string   `json:"Title"`
				Preview       string   `json:"Preview"`
				WorkspaceURIs []string `json:"WorkspaceURIs"`
				Archived      bool     `json:"Archived"`
				Internal      bool     `json:"Internal"`
			} `json:"summary"`
		} `json:"conversations"`
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, err
	}
	var out []session.Session
	for id, c := range meta.Conversations {
		s := c.Summary
		if s == nil || c.IsInternal || s.Internal || s.Archived || !agyID.MatchString(id) {
			continue
		}
		title := cleanTitle(s.Title)
		if title == "" {
			title = cleanTitle(s.Preview)
		}
		at, err := time.Parse(time.RFC3339Nano, c.LastModified)
		cwd := ""
		for _, uri := range s.WorkspaceURIs {
			u, perr := url.Parse(uri)
			if perr != nil || u.Scheme != "file" || !filepath.IsAbs(u.Path) {
				continue
			}
			path := filepath.Clean(u.Path)
			if cwd == "" || (!q.All && path == q.Cwd) {
				cwd = path
			}
		}
		if title == "" || err != nil || cwd == "" || (!q.All && cwd != q.Cwd) {
			continue
		}
		out = append(out, session.Session{
			ID:          id,
			Agent:       "agy",
			Title:       title,
			Cwd:         cwd,
			UpdatedUnix: at.Unix(),
			ResumeArgv:  agyResumeArgv(id),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].UpdatedUnix != out[j].UpdatedUnix {
			return out[i].UpdatedUnix > out[j].UpdatedUnix
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

// Recap is not built for agy yet.
func (Agy) Recap(cwd, id string) (Recap, error) {
	return Recap{}, errors.New("recap is not available for agy conversations")
}
