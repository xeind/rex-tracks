package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/xeind/rex-tracks/internal/session"
)

// openCodeID is an OpenCode session ID. It goes after --session, so it
// starts with a letter, never a "-".
//
// Measured on this Mac (opencode v2.6.5, 30 sessions, 2026-12-20): "ses_"
// and 26 letters and digits, 30 characters in all. The pattern allows a
// wider range so that a longer ID of a later version still lists.
var openCodeID = regexp.MustCompile(`^ses_[0-9A-Za-z]{8,64}$`)

// OpenCode lists OpenCode sessions through its own command.
//
// Measured on this Mac (opencode v2.6.5, 2026-12-20): `opencode session
// list --format json` prints the top-level sessions of the project of its
// working folder (a git repository, or the folder), newest first, 100 at
// most, as an array of
//
//	{"id": "ses_...", "title": "...", "updated": <ms>, "created": <ms>,
//	 "projectId": "...", "directory": "/path"}
//
// "directory" is the folder the session ran in, which can lie below the
// project's root. The command lists one project at a time, so it cannot
// serve --all. It needs 50 to 110 ms when OpenCode's background service
// (`opencode serve --service`) runs. Without --standalone the command may
// start that service when it is down, and the service would outlive this
// program; that is unproven, because the service runs here. --standalone
// uses a private server instead (184 ms), so the adapter passes it.
type OpenCode struct {
	// Binary is the absolute path of opencode, or "" when there is none.
	Binary string
}

func (OpenCode) Name() string { return "opencode" }

// FindOpenCode returns the path of opencode, or "". The Rex server runs an
// action with a PATH of /usr/bin:/bin:/usr/sbin:/sbin, which holds no
// opencode, so after the PATH it tries the places OpenCode installs to.
// With system false it looks only under home, so a test finds no program
// outside its fixture home.
func FindOpenCode(home string, system bool) string {
	candidates := []string{
		filepath.Join(home, ".opencode", "bin", "opencode"),
	}
	if system {
		if path, err := exec.LookPath("opencode"); err == nil {
			candidates = append([]string{path}, candidates...)
		}
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin", "opencode"),
			"/opt/homebrew/bin/opencode", "/usr/local/bin/opencode")
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			if abs, err := filepath.Abs(c); err == nil {
				return abs
			}
			return c
		}
	}
	return ""
}

func (o OpenCode) List(ctx context.Context, q session.Query) ([]session.Session, error) {
	if q.All {
		return nil, errors.New("opencode lists one project at a time; --all is not supported")
	}
	if o.Binary == "" {
		return nil, errors.New("opencode not found")
	}
	if info, err := os.Stat(q.Cwd); err != nil || !info.IsDir() {
		return nil, nil
	}
	cmd := exec.CommandContext(ctx, o.Binary, "session", "list", "--format", "json", "--standalone")
	cmd.Dir = q.Cwd
	// A child of the command that holds its output open must not outlast
	// the deadline.
	cmd.WaitDelay = 100 * time.Millisecond
	data, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			// The deadline killed the command; report the deadline.
			return nil, ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return nil, fmt.Errorf("opencode session list: %s", strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("opencode session list: %v", err)
	}
	var rows []struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		Updated   int64  `json:"updated"`
		Directory string `json:"directory"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("opencode session list: output is not a JSON array: %v", err)
	}
	var out []session.Session
	for _, r := range rows {
		if len(out) >= q.Limit {
			break
		}
		title := cleanTitle(r.Title)
		if !openCodeID.MatchString(r.ID) || title == "" || r.Directory == "" || filepath.Clean(r.Directory) != q.Cwd {
			continue
		}
		out = append(out, session.Session{
			ID:          r.ID,
			Agent:       "opencode",
			Title:       title,
			Cwd:         filepath.Clean(r.Directory),
			UpdatedUnix: r.Updated / 1000,
			ResumeArgv:  openCodeResumeArgv(r.ID),
		})
	}
	return out, nil
}

// Recap is not built for OpenCode yet.
func (OpenCode) Recap(cwd, id string) (Recap, error) {
	return Recap{}, errors.New("recap is not available for opencode sessions")
}
