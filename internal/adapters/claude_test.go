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

func claudeFor(home string) Claude {
	return Claude{Root: filepath.Join(home, ".claude", "projects")}
}

func TestClaudeListsFolderNewestFirst(t *testing.T) {
	home := fixtures.Home(t)
	got, err := claudeFor(home).List(context.Background(), session.Query{Cwd: "/work/alpha", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ ID, Title string }
	var rows []row
	for _, s := range got {
		rows = append(rows, row{s.ID, s.Title})
	}
	want := []row{
		// 2222: the isMeta line and the bad line are skipped; whitespace collapses.
		{"22222222-2222-4222-8222-222222222222", "Write synthetic tests for the parser"},
		// 1111: the last-prompt of the tail beats the first user message.
		{"11111111-1111-4111-8111-111111111111", "Make the retry delay configurable"},
		// 5555: no last-prompt, so the ai-title wins.
		{"55555555-5555-4555-8555-555555555555", "Refactor config loader"},
	}
	// 3333 is a sidechain, and 6666 has no cwd and no prompt: both absent.
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows = %#v\nwant %#v", rows, want)
	}
	first := got[0]
	if first.Agent != "claude" || first.Cwd != "/work/alpha" {
		t.Errorf("agent/cwd = %q %q", first.Agent, first.Cwd)
	}
	if rel := ".claude/projects/-work-alpha/22222222-2222-4222-8222-222222222222.jsonl"; first.UpdatedUnix != fixtures.Unix(rel) {
		t.Errorf("updated_unix = %d, want %d", first.UpdatedUnix, fixtures.Unix(rel))
	}
	wantArgv := []string{"claude", "--resume", "22222222-2222-4222-8222-222222222222"}
	if !reflect.DeepEqual(first.ResumeArgv, wantArgv) {
		t.Errorf("resume_argv = %v, want %v", first.ResumeArgv, wantArgv)
	}
}

// Two folders can share one encoded directory name; the cwd field in the
// file tells them apart.
func TestClaudeConfirmsCwdInsideFile(t *testing.T) {
	home := fixtures.Home(t)
	for cwd, id := range map[string]string{
		"/work/alpha/beta": "77777777-7777-4777-8777-777777777777",
		"/work/alpha-beta": "88888888-8888-4888-8888-888888888888",
	} {
		got, err := claudeFor(home).List(context.Background(), session.Query{Cwd: cwd, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].ID != id {
			t.Errorf("cwd %s: got %+v, want only %s", cwd, got, id)
		}
	}
}

func TestClaudeAllAndLimit(t *testing.T) {
	home := fixtures.Home(t)
	got, err := claudeFor(home).List(context.Background(), session.Query{All: true, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	// alpha: 3, alpha-beta: 2, other: 1.
	if len(got) != 6 {
		t.Fatalf("--all returned %d sessions, want 6", len(got))
	}
	got, _ = claudeFor(home).List(context.Background(), session.Query{All: true, Limit: 2})
	if len(got) != 2 {
		t.Fatalf("limit 2 returned %d sessions", len(got))
	}
}

func TestClaudeMissingRootIsEmpty(t *testing.T) {
	got, err := Claude{Root: filepath.Join(t.TempDir(), "none")}.List(context.Background(), session.Query{Cwd: "/work/alpha", Limit: 5})
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v; want no sessions and no error", got, err)
	}
}

// A file name is the ID, and a name can hold any character. None of these
// may reach resume_argv.
func TestClaudeRejectsUnsafeIDs(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, claudeDir("/work/alpha"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"user","cwd":"/work/alpha","message":{"role":"user","content":"hello"}}` + "\n"
	bad := []string{
		"11111111-1111-4111-8111-111111111111 extra",
		"11111111-1111-4111-8111-111111111111;touch x",
		"11111111-1111-4111-8111-11111111111`id`",
		"11111111-1111-4111-8111-11111111$HOME",
		"'11111111-1111-4111-8111-111111111111'",
		`"11111111-1111-4111-8111-111111111111"`,
		"--resume",
		"-1111111-1111-4111-8111-111111111111",
		"11111111-1111-4111-8111-111111111111\n",
		"AAAAAAAA-1111-4111-8111-111111111111",
		"not-a-uuid",
	}
	for _, id := range bad {
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(line), 0o644); err != nil {
			t.Fatalf("write %q: %v", id, err)
		}
	}
	good := "bbbbbbbb-1111-4111-8111-111111111111"
	if err := os.WriteFile(filepath.Join(dir, good+".jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Claude{Root: root}.List(context.Background(), session.Query{Cwd: "/work/alpha", Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != good {
		t.Fatalf("got %+v, want only %s", got, good)
	}
	for _, s := range got {
		for _, arg := range s.ResumeArgv {
			if strings.ContainsAny(arg, " ;`$'\"\n") {
				t.Errorf("unsafe argv element %q", arg)
			}
		}
	}
}

func TestClaudeIDPattern(t *testing.T) {
	for id, ok := range map[string]bool{
		"11111111-1111-4111-8111-111111111111":  true,
		"abcdef01-2345-6789-abcd-ef0123456789":  true,
		"ABCDEF01-2345-6789-ABCD-EF0123456789":  false,
		"11111111-1111-4111-8111-11111111111":   false,
		"11111111-1111-4111-8111-1111111111111": false,
		"":                                      false,
	} {
		if claudeID.MatchString(id) != ok {
			t.Errorf("claudeID.MatchString(%q) = %v, want %v", id, !ok, ok)
		}
	}
}

// Only the first and the last 64 KB of a file are read: a title in the
// middle of a big file is never seen.
func TestClaudeReadsOnlyHeadAndTail(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, claudeDir("/work/big"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	filler := strings.Repeat(fmt.Sprintf(`{"type":"assistant","cwd":"/work/big","message":{"role":"assistant","content":"%s"}}`+"\n", strings.Repeat("x", 900)), 400)
	head := `{"type":"user","cwd":"/work/big","message":{"role":"user","content":"First prompt in the head"}}` + "\n"
	middle := `{"type":"last-prompt","lastPrompt":"Title hidden in the middle"}` + "\n"
	tail := `{"type":"last-prompt","lastPrompt":"Title at the tail"}` + "\n"

	withTail := head + filler + middle + filler + tail
	withoutTail := head + filler + middle + filler
	files := map[string]string{
		"aaaaaaaa-0000-4000-8000-000000000001": withTail,
		"aaaaaaaa-0000-4000-8000-000000000002": withoutTail,
	}
	for id, body := range files {
		if len(body) < 4*windowSize {
			t.Fatalf("test file is %d bytes; it must be over four windows", len(body))
		}
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Claude{Root: root}.List(context.Background(), session.Query{Cwd: "/work/big", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]string{}
	for _, s := range got {
		titles[s.ID] = s.Title
	}
	want := map[string]string{
		"aaaaaaaa-0000-4000-8000-000000000001": "Title at the tail",
		"aaaaaaaa-0000-4000-8000-000000000002": "First prompt in the head",
	}
	if !reflect.DeepEqual(titles, want) {
		t.Fatalf("titles = %v, want %v", titles, want)
	}
}

func TestCleanTitle(t *testing.T) {
	if got := cleanTitle("  a\n\tb   c "); got != "a b c" {
		t.Errorf("cleanTitle = %q", got)
	}
	long := strings.Repeat("é", 500)
	if got := []rune(cleanTitle(long)); len(got) != maxTitleRunes {
		t.Errorf("long title has %d runes, want %d", len(got), maxTitleRunes)
	}
}
