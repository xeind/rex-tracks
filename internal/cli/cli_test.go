package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xeind/rex-tracks/internal/fixtures"
	"github.com/xeind/rex-tracks/internal/session"
)

func runCLI(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func listRows(t *testing.T, args ...string) []session.Session {
	t.Helper()
	code, out, errs := runCLI(append([]string{"list"}, args...)...)
	if code != 0 {
		t.Fatalf("list %v exited %d: %s", args, code, errs)
	}
	var rows []session.Session
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("output is not a JSON array of rows: %v\n%s", err, out)
	}
	return rows
}

func TestProtocolAndVersion(t *testing.T) {
	if code, out, _ := runCLI("protocol"); code != 0 || out != "4\n" {
		t.Errorf("protocol = %d %q", code, out)
	}
	if code, out, _ := runCLI("version"); code != 0 || strings.TrimSpace(out) == "" {
		t.Errorf("version = %d %q", code, out)
	}
}

func TestListMergesAgentsNewestFirst(t *testing.T) {
	home := fixtures.Home(t)
	rows := listRows(t, "--home", home, "--cwd", "/work/alpha")
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.Agent+":"+r.ID[:4])
	}
	// codex 690 and agy 630 sit between the claude and pi rows. opencode
	// has no row: /work/alpha is no folder on this machine.
	want := []string{"pi:bbbb", "codex:0199", "claude:2222", "agy:bbbb", "claude:1111", "pi:aaaa", "claude:5555", "agy:bbbb", "agy:bbbb"}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("rows = %v, want %v", ids, want)
	}
	for _, r := range rows {
		if r.Title == "" || r.Cwd != "/work/alpha" || r.UpdatedUnix == 0 || len(r.ResumeArgv) != 3 {
			t.Errorf("incomplete row %+v", r)
		}
	}
}

func TestListLimitAllAndAgents(t *testing.T) {
	home := fixtures.Home(t)
	if rows := listRows(t, "--home", home, "--cwd", "/work/alpha", "--limit", "2"); len(rows) != 2 {
		t.Errorf("--limit 2 gave %d rows", len(rows))
	}
	// 11 of claude and pi, 3 of codex, 5 of agy; opencode cannot list every folder.
	if rows := listRows(t, "--home", home, "--all", "--limit", "100"); len(rows) != 19 {
		t.Errorf("--all gave %d rows, want 19", len(rows))
	}
	rows := listRows(t, "--home", home, "--cwd", "/work/alpha", "--agents", "pi")
	if len(rows) != 2 || rows[0].Agent != "pi" || rows[1].Agent != "pi" {
		t.Errorf("--agents pi gave %+v", rows)
	}
	// A trailing slash and a file:// URL, as Rex reports a pane's folder,
	// name the same folder.
	for _, cwd := range []string{"/work/alpha/", "file://host.local/work/alpha"} {
		if rows := listRows(t, "--home", home, "--cwd", cwd); len(rows) != 9 {
			t.Errorf("--cwd %s gave %d rows, want 9", cwd, len(rows))
		}
	}
	spaced := "file://host.local/work/alpha%20beta"
	if path, err := folderPath(spaced); err != nil || path != "/work/alpha beta" {
		t.Errorf("folderPath(%q) = %q, %v", spaced, path, err)
	}
}

func TestListEmptyIsAnArray(t *testing.T) {
	home := fixtures.Home(t)
	code, out, _ := runCLI("list", "--home", home, "--cwd", "/work/nothing")
	if code != 0 || out != "[]\n" {
		t.Errorf("empty list = %d %q, want 0 and []", code, out)
	}
}

func TestListUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"nonsense"},
		{"list"},
		{"list", "--cwd", "relative/dir"},
		{"list", "--cwd", "/work/alpha", "--limit", "0"},
		{"list", "--cwd", "/work/alpha", "--agents", "claude,gemini"},
		{"list", "--cwd", "/work/alpha", "--agents", ","},
		{"list", "--cwd", "/work/alpha", "extra"},
		{"list", "--bogus"},
	} {
		if code, _, errs := runCLI(args...); code != 2 || errs == "" {
			t.Errorf("%v exited %d (stderr %q), want 2 with a message", args, code, errs)
		}
	}
}

// An ID with a shell character must not appear anywhere in the output, and
// so cannot reach resume_argv: a session file with such an ID is dropped.
func TestListRejectsIDsWithShellCharacters(t *testing.T) {
	home := t.TempDir()
	cwd := "/work/alpha"
	claudeDir := filepath.Join(home, ".claude", "projects", "-work-alpha")
	piDir := filepath.Join(home, ".pi", "agent", "sessions", "--work-alpha--")
	for _, d := range []string{claudeDir, piDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	claudeLine := `{"type":"user","cwd":"` + cwd + `","message":{"role":"user","content":"hello"}}` + "\n"
	hostile := []string{"a b", "a;b", "a`b`", "a$b", "a'b", `a"b`, "a\tb"}
	for i, h := range hostile {
		// Claude takes the ID from the file name, with the UUID shape around it.
		name := "11111111-1111-4111-8111-1111111111" + string(rune('0'+i)) + h
		if err := os.WriteFile(filepath.Join(claudeDir, name+".jsonl"), []byte(claudeLine), 0o644); err != nil {
			t.Fatal(err)
		}
		// Pi takes the ID from the header line.
		id, _ := json.Marshal("pi" + string(rune('0'+i)) + "xx" + h)
		piBody := `{"type":"session","id":` + string(id) + `,"cwd":"` + cwd + `"}` + "\n" +
			`{"type":"message","message":{"role":"user","content":"hello"}}` + "\n"
		if err := os.WriteFile(filepath.Join(piDir, "s"+string(rune('0'+i))+".jsonl"), []byte(piBody), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// One valid session of each agent proves the list is not just empty.
	okClaude := "cccccccc-1111-4111-8111-111111111111"
	if err := os.WriteFile(filepath.Join(claudeDir, okClaude+".jsonl"), []byte(claudeLine), 0o644); err != nil {
		t.Fatal(err)
	}
	okPi := `{"type":"session","id":"okpi-1234","cwd":"` + cwd + `"}` + "\n" +
		`{"type":"message","message":{"role":"user","content":"hello"}}` + "\n"
	if err := os.WriteFile(filepath.Join(piDir, "ok.jsonl"), []byte(okPi), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, errs := runCLI("list", "--home", home, "--cwd", cwd, "--limit", "100")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	var rows []session.Session
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range rows {
		got[r.ID] = true
		for _, arg := range r.ResumeArgv {
			if strings.ContainsAny(arg, " ;`$'\"\t\n") {
				t.Errorf("shell character in argv element %q of %+v", arg, r)
			}
		}
	}
	if !reflect.DeepEqual(got, map[string]bool{okClaude: true, "okpi-1234": true}) {
		t.Errorf("rows = %v, want only the two valid sessions", got)
	}
}

// opencode lists the sessions of the folder it runs in, so this test uses a
// folder that exists. The fixture home holds the stand-in program, and with
// --home nothing outside it is looked up.
func TestListReadsOpenCodeFromTheFixtureHome(t *testing.T) {
	home := fixtures.Home(t)
	cwd := t.TempDir()
	rows := listRows(t, "--home", home, "--cwd", cwd, "--agents", "opencode")
	if len(rows) != 2 || rows[0].Agent != "opencode" || rows[0].Cwd != cwd ||
		!reflect.DeepEqual(rows[0].ResumeArgv, []string{"opencode", "--session", rows[0].ID}) {
		t.Errorf("rows = %+v", rows)
	}
}

// A home with no opencode costs one warning, and the other agents answer.
func TestListWarnsAboutAnAgentThatCannotRun(t *testing.T) {
	home := fixtures.Home(t)
	if err := os.RemoveAll(filepath.Join(home, ".opencode")); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runCLI("list", "--home", home, "--cwd", t.TempDir(), "--agents", "opencode,pi")
	if code != 0 || out != "[]\n" || !strings.Contains(errs, "rex-tracks: opencode: opencode not found") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errs)
	}
	code, out, errs = runCLI("list", "--home", home, "--cwd", "/work/alpha", "--agents", "opencode,pi")
	if code != 0 || !strings.Contains(out, `"agent":"pi"`) || !strings.Contains(errs, "opencode") {
		t.Errorf("exit %d, stdout %q, stderr %q; want the pi rows and a warning", code, out, errs)
	}
}
