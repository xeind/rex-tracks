package cli

import (
	"os"
	"path/filepath"
	"testing"
)

const paneBlock = "01a28920-131c-7deb-866c-389d5d7701c2"

func restoreEnv(t *testing.T, block string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state")
	t.Setenv("RESUME_REX_HARNESSES_STATE", dir)
	t.Setenv("REX_BLOCK", block)
	return dir
}

func TestRecordThenCommandPrintsOneArgumentPerLine(t *testing.T) {
	dir := restoreEnv(t, "block:"+paneBlock)
	if code, out, errs := runCLI("record", "--pid", "123", "--", "opencode", "--session", "ses_x"); code != 0 || out != "" {
		t.Fatalf("record = %d %q %q", code, out, errs)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, paneBlock)); string(raw) != "opencode\n--session\nses_x\n" {
		t.Errorf("record file = %q", raw)
	}
	if code, out, _ := runCLI("command"); code != 0 || out != "opencode\n--session\nses_x\n" {
		t.Errorf("command = %d %q", code, out)
	}
	if code, out, _ := runCLI("status"); code != 0 || out != paneBlock+"  opencode --session ses_x\n" {
		t.Errorf("status = %d %q", code, out)
	}
}

func TestCommandExitsOneWithoutRecordOrBlock(t *testing.T) {
	restoreEnv(t, "block:"+paneBlock)
	if code, out, errs := runCLI("command"); code != 1 || out != "" || errs != "" {
		t.Errorf("no record = %d %q %q, want 1 and no output", code, out, errs)
	}
	t.Setenv("REX_BLOCK", "")
	if code, out, errs := runCLI("command"); code != 1 || out != "" || errs != "" {
		t.Errorf("no REX_BLOCK = %d %q %q, want 1 and no output", code, out, errs)
	}
	if code, _, _ := runCLI("record", "--pid", "1", "--", "x"); code != 1 {
		t.Errorf("record with no REX_BLOCK = %d, want 1", code)
	}
}

func TestRecordUsage(t *testing.T) {
	restoreEnv(t, "block:"+paneBlock)
	for _, args := range [][]string{{"record"}, {"record", "--pid", "1"}, {"record", "--", "x"}, {"scan", "extra"}} {
		if code, _, _ := runCLI(args...); code != 2 {
			t.Errorf("%v = %d, want 2", args, code)
		}
	}
}
