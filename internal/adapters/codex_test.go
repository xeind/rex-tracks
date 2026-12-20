package adapters

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xeind/rex-tracks/internal/fixtures"
	"github.com/xeind/rex-tracks/internal/session"
)

func codexFor(home string) Codex {
	return Codex{Root: filepath.Join(home, ".codex", "sessions")}
}

const codexFixtureID = "0199aaaa-0000-7000-8000-00000000000"

func TestCodexListsFolder(t *testing.T) {
	home := fixtures.Home(t)
	got, err := codexFor(home).List(context.Background(), session.Query{Cwd: "/work/alpha", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	// 2 is a subagent's file and 4 holds no prompt; the first prompt of 1
	// beats its later one, and Codex's own AGENTS.md message is no prompt.
	if len(got) != 1 {
		t.Fatalf("got %d rows, want 1: %+v", len(got), got)
	}
	s := got[0]
	id := codexFixtureID + "1"
	if s.ID != id || s.Agent != "codex" || s.Title != "Port the parser to the new API" || s.Cwd != "/work/alpha" {
		t.Errorf("row = %+v", s)
	}
	rel := ".codex/sessions/2026/01/10/rollout-2026-01-10T13-00-00-" + id + ".jsonl"
	if s.UpdatedUnix != fixtures.Unix(rel) {
		t.Errorf("updated_unix = %d, want %d", s.UpdatedUnix, fixtures.Unix(rel))
	}
	if want := []string{"codex", "resume", id}; !reflect.DeepEqual(s.ResumeArgv, want) {
		t.Errorf("resume_argv = %v, want %v", s.ResumeArgv, want)
	}
}

func TestCodexConfirmsCwdInsideFile(t *testing.T) {
	home := fixtures.Home(t)
	got, err := codexFor(home).List(context.Background(), session.Query{Cwd: "/work/alpha-beta", Limit: 10})
	if err != nil || len(got) != 1 || got[0].ID != codexFixtureID+"3" {
		t.Errorf("/work/alpha-beta = %+v, %v; want only session 3", got, err)
	}
}

func TestCodexAllAndLimit(t *testing.T) {
	home := fixtures.Home(t)
	got, err := codexFor(home).List(context.Background(), session.Query{All: true, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range got {
		ids = append(ids, s.ID[len(s.ID)-1:])
	}
	// Newest first; no subagent, no empty session.
	if want := []string{"1", "3", "5"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("--all ids = %v, want %v", ids, want)
	}
	got, _ = codexFor(home).List(context.Background(), session.Query{All: true, Limit: 2})
	if len(got) != 2 {
		t.Errorf("limit 2 gave %d rows", len(got))
	}
}

func TestCodexMissingRootIsEmpty(t *testing.T) {
	got, err := Codex{Root: filepath.Join(t.TempDir(), "none")}.List(context.Background(), session.Query{Cwd: "/work/alpha", Limit: 5})
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v; want no rows and no error", got, err)
	}
}

func rolloutLines(id, cwd string, filler, prompt string) string {
	return fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":%q,"source":"cli","thread_source":"user"}}`, id, cwd) + "\n" +
		filler +
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"` + prompt + `"}]}}` + "\n"
}

// Codex puts 220 KB or more of its own instructions before the first
// prompt. The adapter finds a prompt there and gives up past its limit.
func TestCodexReadsThePromptPastTheInstructions(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "2026", "01", "10")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"` + strings.Repeat("x", 9000) + `"}]}}` + "\n"
	files := map[string]string{
		"0199bbbb-0000-7000-8000-000000000001": rolloutLines("0199bbbb-0000-7000-8000-000000000001", "/work/big", strings.Repeat(line, 30), "Prompt after 270 KB"),
		"0199bbbb-0000-7000-8000-000000000002": rolloutLines("0199bbbb-0000-7000-8000-000000000002", "/work/big", strings.Repeat(line, 130), "Prompt after 1.1 MB"),
	}
	for id, body := range files {
		if err := os.WriteFile(filepath.Join(dir, "rollout-2026-01-10T10-00-00-"+id+".jsonl"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if len(files["0199bbbb-0000-7000-8000-000000000001"]) < 4*windowSize || len(files["0199bbbb-0000-7000-8000-000000000002"]) <= codexScanLimit {
		t.Fatal("test files are too small")
	}
	got, err := Codex{Root: root}.List(context.Background(), session.Query{Cwd: "/work/big", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "0199bbbb-0000-7000-8000-000000000001" || got[0].Title != "Prompt after 270 KB" {
		t.Errorf("rows = %+v; want only the file whose prompt lies inside the limit", got)
	}
}

// An ID that is no lower-case UUID, or that differs between the file name
// and the first line, never reaches resume_argv.
func TestCodexRejectsBadIDs(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "2026", "01", "10")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	good := "0199cccc-0000-7000-8000-000000000001"
	write := func(name, id string) {
		body := rolloutLines(id, "/work/alpha", "", "hello")
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("rollout-2026-01-10T10-00-00-"+good, good)
	// The name holds an ID that the first line contradicts.
	write("rollout-2026-01-10T10-00-01-0199cccc-0000-7000-8000-000000000002", good)
	// Upper case, a shell word, a flag, and a short ID in the name and the line.
	for i, bad := range []string{
		"0199CCCC-0000-7000-8000-000000000003",
		"0199cccc-0000-7000-8000-00000000000;x",
		"--last",
		"0199cccc-0000-7000-8000-00000000004",
	} {
		write(fmt.Sprintf("rollout-2026-01-10T10-00-1%d-%s", i, bad), bad)
	}
	// An ID in the line of a file named with a good ID.
	write("rollout-2026-01-10T10-00-20-0199cccc-0000-7000-8000-000000000005", "$(touch x)")
	got, err := Codex{Root: root}.List(context.Background(), session.Query{Cwd: "/work/alpha", Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != good {
		t.Errorf("rows = %+v; want only %s", got, good)
	}
}
