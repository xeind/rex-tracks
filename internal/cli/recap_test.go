package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/xeind/rex-tracks/internal/fixtures"
)

func TestRecapPrintsTheSession(t *testing.T) {
	home := fixtures.Home(t)
	code, out, errs := runCLI("recap", "--home", home, "--cwd", "/work/alpha",
		"--agent", "claude", "--id", "22222222-2222-4222-8222-222222222222")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	for _, want := range []string{"Goal\n  Write synthetic tests\n     for the   parser\n", "Last reply\n  Done.\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("recap lacks %q:\n%s", want, out)
		}
	}
	// One prompt only: the last prompt is the goal, printed once.
	if strings.Contains(out, "Last prompt") {
		t.Errorf("recap repeats the goal as the last prompt:\n%s", out)
	}
}

func TestRecapRefusesBadInput(t *testing.T) {
	home := fixtures.Home(t)
	cases := map[string][]string{
		"unknown agent":    {"recap", "--home", home, "--cwd", "/work/alpha", "--agent", "gemini", "--id", testClaudeID},
		"agy has no recap": {"recap", "--home", home, "--cwd", "/work/alpha", "--agent", "agy", "--id", "bbbb0000-0000-4000-8000-000000000001"},
		"bad id":           {"recap", "--home", home, "--cwd", "/work/alpha", "--agent", "claude", "--id", "../x"},
		"relative cwd":     {"recap", "--home", home, "--cwd", "rel", "--agent", "claude", "--id", testClaudeID},
		"missing id":       {"recap", "--home", home, "--cwd", "/work/alpha", "--agent", "claude"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if code, _, errs := runCLI(args...); code != 2 || errs == "" {
				t.Errorf("exit %d (stderr %q), want 2 with a message", code, errs)
			}
		})
	}
}

func TestOpenRecapSplitsAKeptPaneThatRunsRecap(t *testing.T) {
	record := fakeRex(t, 0, "")
	code, _, errs := runCLI(openArgs("claude", testClaudeID, "--recap")...)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"split", "-s", testSession, "-b", testBlock, "--split", "right", "--cwd", "/work/alpha",
		"--keep-open", "--", filepath.Clean(self), "recap", "--cwd", "/work/alpha", "--agent", "claude", "--id", testClaudeID}
	if got := recordedArgv(t, record); !reflect.DeepEqual(got, want) {
		t.Errorf("rex argv = %q, want %q", got, want)
	}
}
