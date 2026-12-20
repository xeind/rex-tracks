package adapters

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xeind/rex-tracks/internal/fixtures"
	"github.com/xeind/rex-tracks/internal/session"
)

func piFor(home string) Pi {
	return Pi{Root: filepath.Join(home, ".pi", "agent", "sessions")}
}

func TestPiListsFolderNewestFirst(t *testing.T) {
	home := fixtures.Home(t)
	got, err := piFor(home).List(context.Background(), session.Query{Cwd: "/work/alpha", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ ID, Title string }
	var rows []row
	for _, s := range got {
		rows = append(rows, row{s.ID, s.Title})
	}
	want := []row{
		// bbbb: no session_info, so the first user message; the system message is skipped.
		{"bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "Explain the build script"},
		// aaaa: the session_info name beats the first user message.
		{"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "Release notes draft"},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows = %#v\nwant %#v", rows, want)
	}
	first := got[0]
	if first.Agent != "pi" || first.Cwd != "/work/alpha" {
		t.Errorf("agent/cwd = %q %q", first.Agent, first.Cwd)
	}
	rel := ".pi/agent/sessions/--work-alpha--/2026-01-10T12-00-00-000Z_bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb.jsonl"
	if first.UpdatedUnix != fixtures.Unix(rel) {
		t.Errorf("updated_unix = %d, want %d", first.UpdatedUnix, fixtures.Unix(rel))
	}
	wantArgv := []string{"pi", "--session", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"}
	if !reflect.DeepEqual(first.ResumeArgv, wantArgv) {
		t.Errorf("resume_argv = %v, want %v", first.ResumeArgv, wantArgv)
	}
}

func TestPiConfirmsCwdInsideFile(t *testing.T) {
	home := fixtures.Home(t)
	for cwd, id := range map[string]string{
		"/work/alpha/beta": "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
		"/work/alpha-beta": "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
	} {
		got, err := piFor(home).List(context.Background(), session.Query{Cwd: cwd, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].ID != id {
			t.Errorf("cwd %s: got %+v, want only %s", cwd, got, id)
		}
	}
}

func TestPiAllAndLimit(t *testing.T) {
	home := fixtures.Home(t)
	got, err := piFor(home).List(context.Background(), session.Query{All: true, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("--all returned %d sessions, want 5", len(got))
	}
	got, _ = piFor(home).List(context.Background(), session.Query{All: true, Limit: 3})
	if len(got) != 3 {
		t.Fatalf("limit 3 returned %d sessions", len(got))
	}
}

// The ID comes from the header line. None of these may reach resume_argv.
func TestPiRejectsUnsafeIDs(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, piDir("/work/alpha"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, id string) {
		quoted, _ := json.Marshal(id)
		body := `{"type":"session","id":` + string(quoted) + `,"cwd":"/work/alpha"}` + "\n" +
			`{"type":"message","message":{"role":"user","content":"hello"}}` + "\n"
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bad := []string{
		"abcd efgh",
		"abcd;touch x",
		"abcd`id`",
		"abcd$HOME",
		"abcd'efgh",
		`abcd"efgh`,
		"-abcd",
		"--session",
		"../abcd",
		"abc",
		"",
		strings.Repeat("a", 129),
	}
	for i, id := range bad {
		write("bad"+string(rune('a'+i)), id)
	}
	write("good", "Good_id.1-2")
	got, err := Pi{Root: root}.List(context.Background(), session.Query{Cwd: "/work/alpha", Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "Good_id.1-2" {
		t.Fatalf("got %+v, want only Good_id.1-2", got)
	}
}

func TestPiIDPattern(t *testing.T) {
	for id, ok := range map[string]bool{
		"01a20c59-dbb8-70a9-8008-d82d34f9be21": true,
		"abcd":                                 true,
		"a.b_c-d":                              true,
		"abc":                                  false,
		"-abcd":                                false,
		".abcd":                                false,
		"ab cd":                                false,
		"abcd\n":                               false,
	} {
		if piID.MatchString(id) != ok {
			t.Errorf("piID.MatchString(%q) = %v, want %v", id, !ok, ok)
		}
	}
}
