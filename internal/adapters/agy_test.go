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

func agyFor(home string) Agy {
	return Agy{Root: filepath.Join(home, ".gemini", "antigravity-cli")}
}

const agyFixtureID = "bbbb0000-0000-4000-8000-00000000000"

func TestAgyListsFolderNewestFirst(t *testing.T) {
	home := fixtures.Home(t)
	got, err := agyFor(home).List(context.Background(), session.Query{Cwd: "/work/alpha", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ ID, Title string }
	var rows []row
	for _, s := range got {
		rows = append(rows, row{s.ID[len(s.ID)-1:], s.Title})
	}
	// 1: title. 8: names two folders, /work/alpha the second. 2: no title,
	// so the preview. Not listed: 3 internal, 4 archived, 5 and 6 other
	// folders, 7 no folder, 9 no title and no preview.
	want := []row{{"1", "Refactor the parser"}, {"8", "Two folders"}, {"2", "Draft the release notes"}}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows = %#v\nwant %#v", rows, want)
	}
	first := got[0]
	if first.Agent != "agy" || first.Cwd != "/work/alpha" || first.ID != agyFixtureID+"1" {
		t.Errorf("row = %+v", first)
	}
	if want := fixtures.Base.Add(630 * time.Minute).Unix(); first.UpdatedUnix != want {
		t.Errorf("updated_unix = %d, want %d", first.UpdatedUnix, want)
	}
	if want := []string{"agy", "--conversation", first.ID}; !reflect.DeepEqual(first.ResumeArgv, want) {
		t.Errorf("resume_argv = %v, want %v", first.ResumeArgv, want)
	}
	if got[1].Cwd != "/work/alpha" {
		t.Errorf("a conversation of two folders reports %q, want the folder asked for", got[1].Cwd)
	}
}

func TestAgyConfirmsFolderExactly(t *testing.T) {
	home := fixtures.Home(t)
	got, err := agyFor(home).List(context.Background(), session.Query{Cwd: "/work/alpha-beta", Limit: 10})
	if err != nil || len(got) != 1 || got[0].ID != agyFixtureID+"5" {
		t.Errorf("/work/alpha-beta = %+v, %v; want only conversation 5", got, err)
	}
}

func TestAgyAllAndLimit(t *testing.T) {
	home := fixtures.Home(t)
	got, err := agyFor(home).List(context.Background(), session.Query{All: true, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	// 1, 5, 8, 6, 2 by time: alpha, alpha-beta, other.
	var ids []string
	for _, s := range got {
		ids = append(ids, s.ID[len(s.ID)-1:])
	}
	if want := []string{"1", "5", "8", "6", "2"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("--all ids = %v, want %v", ids, want)
	}
	if got, _ = agyFor(home).List(context.Background(), session.Query{All: true, Limit: 2}); len(got) != 2 {
		t.Errorf("limit 2 gave %d rows", len(got))
	}
}

func TestAgyMissingFileIsEmpty(t *testing.T) {
	got, err := agyFor(t.TempDir()).List(context.Background(), session.Query{Cwd: "/work/alpha", Limit: 5})
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v; want no rows and no error", got, err)
	}
}

func TestAgyBrokenFileIsAnError(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "cache", "conversation_metadata.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (Agy{Root: root}).List(context.Background(), session.Query{Cwd: "/work/alpha", Limit: 5}); err == nil {
		t.Error("a broken metadata file gave no error")
	}
}

// A conversation ID is a key of the metadata file, and a key can hold any
// text; one that is no lower-case UUID never reaches resume_argv.
func TestAgyRejectsBadIDs(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	entry := func(id string) string {
		return `"` + id + `":{"last_modified_time":"2026-01-10T10:00:00Z","summary":{"Title":"t","WorkspaceURIs":["file:///work/alpha"]}}`
	}
	good := "bbbb0000-0000-4000-8000-000000000001"
	var entries []string
	for _, id := range []string{
		good, "BBBB0000-0000-4000-8000-000000000002", "--continue", "$(touch x)", "a b",
		"bbbb0000-0000-4000-8000-000000000003 --dangerously-skip-permissions",
	} {
		entries = append(entries, entry(id))
	}
	body := `{"conversations":{` + strings.Join(entries, ",") + `}}`
	if err := os.WriteFile(filepath.Join(root, "cache", "conversation_metadata.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Agy{Root: root}.List(context.Background(), session.Query{Cwd: "/work/alpha", Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != good {
		t.Errorf("rows = %+v; want only %s", got, good)
	}
}
