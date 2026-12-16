package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/xeind/rex-tracks/internal/adapters"
	"github.com/xeind/rex-tracks/internal/session"
)

// defaultLimit is the number of rows list prints without --limit.
const defaultLimit = 20

// list prints, as a JSON array, the newest sessions of the agents for one
// folder, or for every folder with --all. An empty result is "[]".
func list(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cwd := fs.String("cwd", "", "list the sessions of this absolute folder")
	limit := fs.Int("limit", defaultLimit, "print at most this many sessions")
	all := fs.Bool("all", false, "list the sessions of every folder")
	agents := fs.String("agents", "claude,pi", "comma-separated agents to read")
	home := fs.String("home", "", "home folder that holds .claude and .pi; for tests")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return err
		}
		return usageError{err.Error()}
	}
	if fs.NArg() > 0 {
		return usageError{fmt.Sprintf("unexpected argument %q", fs.Arg(0))}
	}
	if *limit < 1 {
		return usageError{"--limit must be at least 1"}
	}
	q := session.Query{All: *all, Limit: *limit}
	if !*all {
		path, err := folderPath(*cwd)
		if err != nil {
			return usageError{err.Error()}
		}
		q.Cwd = path
	}
	if *home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		*home = h
	}
	selected, err := selectAdapters(*agents, *home)
	if err != nil {
		return err
	}

	rows := []session.Session{}
	for _, a := range selected {
		found, err := a.List(q)
		if err != nil {
			// One agent that cannot be read must not hide the others.
			fmt.Fprintf(stderr, "rex-tracks: %s: %v\n", a.Name(), err)
			continue
		}
		rows = append(rows, found...)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].UpdatedUnix > rows[j].UpdatedUnix })
	if len(rows) > q.Limit {
		rows = rows[:q.Limit]
	}
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(rows)
}

// folderPath turns the value of --cwd into a clean absolute path. Rex
// reports a pane's folder as a file:// URL or as a plain path; both work.
func folderPath(cwd string) (string, error) {
	if strings.HasPrefix(cwd, "file://") {
		u, err := url.Parse(cwd)
		if err != nil {
			return "", fmt.Errorf("--cwd is not a valid URL: %v", err)
		}
		cwd = u.Path
	}
	if !filepath.IsAbs(cwd) {
		return "", errors.New("list needs --cwd with an absolute folder, or --all")
	}
	return filepath.Clean(cwd), nil
}

// selectAdapters returns the adapters named in the comma-separated agents.
func selectAdapters(agents, home string) ([]adapters.Adapter, error) {
	var out []adapters.Adapter
	seen := map[string]bool{}
	for _, name := range strings.Split(agents, ",") {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		switch name {
		case "claude":
			out = append(out, adapters.Claude{Root: filepath.Join(home, ".claude", "projects")})
		case "pi":
			out = append(out, adapters.Pi{Root: filepath.Join(home, ".pi", "agent", "sessions")})
		default:
			return nil, usageError{fmt.Sprintf("unknown agent %q; this build reads claude and pi", name)}
		}
	}
	if len(out) == 0 {
		return nil, usageError{"--agents names no agent"}
	}
	return out, nil
}
