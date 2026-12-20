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
	"time"

	"github.com/xeind/rex-tracks/internal/adapters"
	"github.com/xeind/rex-tracks/internal/session"
)

// defaultLimit is the number of rows list prints without --limit.
const defaultLimit = 20

// adapterTimeout is how long list waits for each agent's sessions. The
// Lua plugin gives the whole program 10 seconds and shows the picker after
// it, so a slow agent costs the user this long and no more.
const adapterTimeout = 1500 * time.Millisecond

// allAgents is every agent list reads, the default of --agents.
const allAgents = "claude,pi,codex,agy,opencode"

// list prints, as a JSON array, the newest sessions of the agents for one
// folder, or for every folder with --all. An empty result is "[]".
func list(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cwd := fs.String("cwd", "", "list the sessions of this absolute folder")
	limit := fs.Int("limit", defaultLimit, "print at most this many sessions")
	all := fs.Bool("all", false, "list the sessions of every folder")
	agents := fs.String("agents", allAgents, "comma-separated agents to read")
	home := fs.String("home", "", "home folder that holds .claude, .pi, .codex and the other agents' folders; for tests")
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
	// A test names its own home, and then opencode is looked up only there,
	// never on the PATH, so that no test reads real OpenCode data.
	system := *home == ""
	if system {
		h, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		*home = h
	}
	selected, err := selectAdapters(*agents, *home, system)
	if err != nil {
		return err
	}

	// One agent that fails or is slow must not hide the others.
	rows := append([]session.Session{}, adapters.ListAll(selected, q, adapterTimeout, stderr)...)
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
// With system false, opencode is looked up only under home.
func selectAdapters(agents, home string, system bool) ([]adapters.Adapter, error) {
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
		case "codex":
			out = append(out, adapters.Codex{Root: filepath.Join(home, ".codex", "sessions")})
		case "agy":
			out = append(out, adapters.Agy{Root: filepath.Join(home, ".gemini", "antigravity-cli")})
		case "opencode":
			out = append(out, adapters.OpenCode{Binary: adapters.FindOpenCode(home, system)})
		default:
			return nil, usageError{fmt.Sprintf("unknown agent %q; this build reads claude, pi, codex, agy and opencode", name)}
		}
	}
	if len(out) == 0 {
		return nil, usageError{"--agents names no agent"}
	}
	return out, nil
}
