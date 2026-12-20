package adapters

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xeind/rex-tracks/internal/fixtures"
	"github.com/xeind/rex-tracks/internal/session"
)

// fakeOpenCode writes an executable script that stands for opencode, so
// that no test runs the real program or reads its data.
func fakeOpenCode(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "opencode")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

const openCodePrefix = "ses_0a1b2c3d4e5f6g7h8i9j0k1l"

func TestOpenCodeListsFolderFromItsOwnCommand(t *testing.T) {
	home := fixtures.Home(t)
	bin := FindOpenCode(home, false)
	if bin == "" {
		t.Fatal("the fixture home holds no opencode")
	}
	cwd := t.TempDir()
	got, err := OpenCode{Binary: bin}.List(context.Background(), session.Query{Cwd: cwd, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	// 2b is a subfolder's, the hostile and flag-like IDs fail the check,
	// and the last row has no title.
	type row struct{ ID, Title string }
	var rows []row
	for _, s := range got {
		rows = append(rows, row{s.ID, s.Title})
	}
	want := []row{{openCodePrefix + "2a", "Fix the login redirect"}, {openCodePrefix + "2c", "Older session"}}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows = %#v\nwant %#v", rows, want)
	}
	first := got[0]
	if first.Agent != "opencode" || first.Cwd != cwd || first.UpdatedUnix != 1768037400 {
		t.Errorf("row = %+v", first)
	}
	if want := []string{"opencode", "--session", first.ID}; !reflect.DeepEqual(first.ResumeArgv, want) {
		t.Errorf("resume_argv = %v, want %v", first.ResumeArgv, want)
	}
	if got, _ := (OpenCode{Binary: bin}).List(context.Background(), session.Query{Cwd: cwd, Limit: 1}); len(got) != 1 {
		t.Errorf("limit 1 gave %d rows", len(got))
	}
}

func TestOpenCodeFailures(t *testing.T) {
	cwd := t.TempDir()
	q := session.Query{Cwd: cwd, Limit: 10}
	ctx := context.Background()
	for name, c := range map[string]struct {
		o    OpenCode
		q    session.Query
		want string
	}{
		"no binary":       {OpenCode{}, q, "not found"},
		"all folders":     {OpenCode{Binary: fakeOpenCode(t, "echo '[]'")}, session.Query{All: true, Limit: 10}, "--all"},
		"exit with error": {OpenCode{Binary: fakeOpenCode(t, "echo 'database is locked' >&2; exit 3")}, q, "database is locked"},
		"not json":        {OpenCode{Binary: fakeOpenCode(t, "echo 'hello'")}, q, "not a JSON array"},
	} {
		if _, err := c.o.List(ctx, c.q); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want one containing %q", name, err, c.want)
		}
	}
}

func TestOpenCodeFolderThatIsGoneIsEmpty(t *testing.T) {
	bin := fakeOpenCode(t, "echo 'must not run' >&2; exit 1")
	got, err := OpenCode{Binary: bin}.List(context.Background(), session.Query{Cwd: filepath.Join(t.TempDir(), "gone"), Limit: 10})
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v; want no rows and no error", got, err)
	}
}

// The deadline kills the command, and List returns the deadline, so that
// ListAll can report a time-out and not a failure of opencode.
func TestOpenCodeStopsAtTheDeadline(t *testing.T) {
	bin := fakeOpenCode(t, "exec sleep 10")
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := OpenCode{Binary: bin}.List(ctx, session.Query{Cwd: t.TempDir(), Limit: 10})
	if err != context.DeadlineExceeded {
		t.Errorf("error = %v, want the deadline", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("List took %v after a 150 ms deadline", d)
	}
}

func TestFindOpenCodeLooksOnlyUnderHomeWhenAsked(t *testing.T) {
	if got := FindOpenCode(t.TempDir(), false); got != "" {
		t.Errorf("empty home found %q", got)
	}
	home := fixtures.Home(t)
	if got, want := FindOpenCode(home, false), filepath.Join(home, ".opencode", "bin", "opencode"); got != want {
		t.Errorf("FindOpenCode = %q, want %q", got, want)
	}
	// A file that is not executable is not a program.
	plain := t.TempDir()
	if err := os.MkdirAll(filepath.Join(plain, ".opencode", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plain, ".opencode", "bin", "opencode"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := FindOpenCode(plain, false); got != "" {
		t.Errorf("non-executable file found as %q", got)
	}
}
