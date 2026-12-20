package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	testClaudeID = "00000000-0000-4000-8000-000000000000"
	testSession  = "session:S1"
	testBlock    = "block:B1"
)

// fakeRex puts a script named rex in a temp folder, names the folder in
// REX_BIN_DIR, and returns the file the script writes its argv to, one
// element per line. The file exists only when the script ran.
func fakeRex(t *testing.T, exitCode int, stderrText string) string {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "argv.txt")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> \"$FAKE_REX_RECORD\"; done\n"
	if stderrText != "" {
		script += "echo '" + stderrText + "' >&2\n"
	}
	script += "exit " + string(rune('0'+exitCode)) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REX_BIN_DIR", dir)
	t.Setenv("FAKE_REX_RECORD", record)
	return record
}

func openArgs(agent, id string, extra ...string) []string {
	return append([]string{"open", "--session", testSession, "--block", testBlock,
		"--cwd", "/work/alpha", "--agent", agent, "--id", id}, extra...)
}

func recordedArgv(t *testing.T, record string) []string {
	t.Helper()
	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("rex did not run: %v", err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestOpenRunsRexSplitWithTheAdapterArgv(t *testing.T) {
	cases := []struct {
		name  string
		args  []string
		split string
		want  []string
	}{
		{"claude", openArgs("claude", testClaudeID), "right", []string{"claude", "--resume", testClaudeID}},
		{"pi below", openArgs("pi", "abcd-1234", "--split", "below"), "below", []string{"pi", "--session", "abcd-1234"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			record := fakeRex(t, 0, "")
			code, _, errs := runCLI(c.args...)
			if code != 0 {
				t.Fatalf("exit %d: %s", code, errs)
			}
			want := append([]string{"split", "-s", testSession, "-b", testBlock,
				"--split", c.split, "--cwd", "/work/alpha", "--"}, c.want...)
			if got := recordedArgv(t, record); !reflect.DeepEqual(got, want) {
				t.Errorf("rex argv = %q, want %q", got, want)
			}
		})
	}
}

func TestOpenReportsRexFailure(t *testing.T) {
	fakeRex(t, 1, "no such block")
	code, _, errs := runCLI(openArgs("claude", testClaudeID)...)
	if code != 1 || !strings.Contains(errs, "no such block") {
		t.Errorf("exit %d, stderr %q; want 1 with the rex message", code, errs)
	}
}

// A refused open exits 2 and never runs rex: the fake would leave a record.
func TestOpenRefusesBadInputWithoutRunningRex(t *testing.T) {
	cases := map[string][]string{
		"unknown agent":        openArgs("gemini", testClaudeID),
		"codex id as a flag":   openArgs("codex", "--last"),
		"codex id upper case":  openArgs("codex", "0199AAAA-0000-7000-8000-000000000001"),
		"agy id as a flag":     openArgs("agy", "--continue"),
		"agy id with space":    openArgs("agy", testClaudeID+" --dangerously-skip-permissions"),
		"opencode id no ses_":  openArgs("opencode", testClaudeID),
		"opencode id flag":     openArgs("opencode", "-s"),
		"opencode id shell":    openArgs("opencode", "ses_abc;touch x;def"),
		"recap of codex":       openArgs("codex", "0199aaaa-0000-7000-8000-000000000001", "--recap"),
		"recap of opencode":    openArgs("opencode", "ses_0a1b2c3d4e5f6g7h8i9j0k1l2a", "--recap"),
		"agent with a path":    openArgs("/bin/sh", testClaudeID),
		"claude id with space": openArgs("claude", "00000000-0000-4000-8000-00000000000 "),
		"claude id upper case": openArgs("claude", "ABCDEF00-0000-4000-8000-000000000000"),
		"pi id as a flag":      openArgs("pi", "--help"),
		"pi id too short":      openArgs("pi", "ab"),
		"relative cwd":         {"open", "--session", testSession, "--block", testBlock, "--cwd", "rel", "--agent", "claude", "--id", testClaudeID},
		"bad direction":        openArgs("claude", testClaudeID, "--split", "diagonal"),
		"missing id":           {"open", "--session", testSession, "--block", testBlock, "--cwd", "/work/alpha", "--agent", "claude"},
		"extra argument":       openArgs("claude", testClaudeID, "extra"),
	}
	for _, id := range []string{"a;b", "a b", "a`b`", "a$b", "a'b", `a"b`, "a\tb", "a\nb", "$(id)", "x;rm -rf /"} {
		cases["claude id "+id] = openArgs("claude", "00000000-0000-4000-8000-0000000000"+id)
		cases["pi id "+id] = openArgs("pi", "pi-1234"+id)
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			record := fakeRex(t, 0, "")
			code, _, errs := runCLI(args...)
			if code != 2 || errs == "" {
				t.Errorf("exit %d (stderr %q), want 2 with a message", code, errs)
			}
			if _, err := os.Stat(record); err == nil {
				t.Errorf("rex ran: %q", recordedArgv(t, record))
			}
		})
	}
}

func TestOpenDryRunPrintsTheArgvAndRunsNothing(t *testing.T) {
	record := fakeRex(t, 0, "")
	code, out, errs := runCLI(openArgs("claude", testClaudeID, "--dry-run")...)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	bin := filepath.Join(os.Getenv("REX_BIN_DIR"), "rex")
	want := `"` + bin + `" "split" "-s" "session:S1" "-b" "block:B1" "--split" "right" "--cwd" "/work/alpha" "--" "claude" "--resume" "` + testClaudeID + `"` + "\n"
	if out != want {
		t.Errorf("dry run printed %q, want %q", out, want)
	}
	if _, err := os.Stat(record); err == nil {
		t.Error("rex ran under --dry-run")
	}
}

func TestOpenDryRunBuildsEachAgentsResumeCommand(t *testing.T) {
	fakeRex(t, 0, "")
	bin := filepath.Join(os.Getenv("REX_BIN_DIR"), "rex")
	for agent, resume := range map[string][]string{
		"codex":    {"codex", "resume", "0199aaaa-0000-7000-8000-000000000001"},
		"agy":      {"agy", "--conversation", "bbbb0000-0000-4000-8000-000000000001"},
		"opencode": {"opencode", "--session", "ses_0a1b2c3d4e5f6g7h8i9j0k1l2a"},
	} {
		code, out, errs := runCLI(openArgs(agent, resume[2], "--dry-run")...)
		if code != 0 {
			t.Fatalf("%s: exit %d: %s", agent, code, errs)
		}
		want := `"` + bin + `" "split" "-s" "session:S1" "-b" "block:B1" "--split" "right" "--cwd" "/work/alpha" "--"`
		for _, a := range resume {
			want += ` "` + a + `"`
		}
		if out != want+"\n" {
			t.Errorf("%s: dry run printed %q, want %q", agent, out, want+"\n")
		}
	}
}

func TestRexBinaryOrder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REX_BIN_DIR", dir)
	if got := rexBinary(); got != filepath.Join(dir, "rex") {
		t.Errorf("rexBinary = %q with REX_BIN_DIR set, want %q", got, filepath.Join(dir, "rex"))
	}
}
