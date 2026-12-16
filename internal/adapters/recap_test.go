package adapters

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeRecap(t *testing.T) {
	root := t.TempDir()
	id := "77777777-7777-4777-8777-777777777777"
	writeFile(t, filepath.Join(root, "-work-alpha", id+".jsonl"), strings.Join([]string{
		`{"type":"user","cwd":"/work/alpha","isMeta":true,"message":{"role":"user","content":"Caveat: synthetic notice"}}`,
		`{"type":"user","cwd":"/work/alpha","gitBranch":"main","message":{"role":"user","content":"<command-name>/clear</command-name>"}}`,
		`{"type":"user","cwd":"/work/alpha","gitBranch":"main","message":{"role":"user","content":"Add a synthetic parser"}}`,
		`{"type":"assistant","cwd":"/work/alpha","gitBranch":"main","message":{"role":"assistant","content":[{"type":"text","text":"Parser added."}]}}`,
		`{"type":"user","cwd":"/work/alpha","gitBranch":"feature/x","message":{"role":"user","content":"Now test it"}}`,
		`{"type":"assistant","cwd":"/work/alpha","gitBranch":"feature/x","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{}}]}}`,
		`{"type":"user","cwd":"/work/alpha","gitBranch":"feature/x","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}`,
		`{"type":"assistant","cwd":"/work/alpha","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"Side reply"}]}}`,
		`{"type":"assistant","cwd":"/work/alpha","gitBranch":"HEAD","message":{"role":"assistant","content":[{"type":"text","text":"Tests pass.\nAll 3."}]}}`,
		`{"type":"last-prompt","lastPrompt":"Now test it"}`,
	}, "\n")+"\n")

	got, err := Claude{Root: root}.Recap("/work/alpha", id)
	if err != nil {
		t.Fatal(err)
	}
	want := Recap{Goal: "Add a synthetic parser", LastPrompt: "Now test it", LastReply: "Tests pass.\nAll 3.", Branch: "feature/x"}
	if got != want {
		t.Errorf("recap = %+v, want %+v", got, want)
	}
}

func TestPiRecap(t *testing.T) {
	root := t.TempDir()
	id := "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	writeFile(t, filepath.Join(root, "--work-alpha--", "2026-01-10T12-00-00-000Z_"+id+".jsonl"), strings.Join([]string{
		`{"type":"session","id":"` + id + `","cwd":"/work/alpha"}`,
		`{"type":"message","message":{"role":"user","content":"Explain the build"}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"It runs make."}]}}`,
		`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"And the tests?"}]}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"go test ./..."}]}}`,
	}, "\n")+"\n")

	got, err := Pi{Root: root}.Recap("/work/alpha", id)
	if err != nil {
		t.Fatal(err)
	}
	want := Recap{Goal: "Explain the build", LastPrompt: "And the tests?", LastReply: "go test ./..."}
	if got != want {
		t.Errorf("recap = %+v, want %+v", got, want)
	}
}

func TestRecapRejectsBadIDAndMissingFile(t *testing.T) {
	root := t.TempDir()
	if _, err := (Claude{Root: root}).Recap("/work/alpha", "../../etc/passwd"); err == nil {
		t.Error("claude accepted a path as an ID")
	}
	if _, err := (Pi{Root: root}).Recap("/work/alpha", "*"); err == nil {
		t.Error("pi accepted a glob as an ID")
	}
	if _, err := (Claude{Root: root}).Recap("/work/alpha", "77777777-7777-4777-8777-777777777777"); err == nil {
		t.Error("claude found a recap for a file that does not exist")
	}
}

// The recap prints to a terminal, so text from the file must not carry
// escape sequences: OSC 52 could set the clipboard, OSC 7577 a resume
// command.
func TestRecapDropsControlCharacters(t *testing.T) {
	in := "a\x1b]52;c;ZXZpbA==\x07b\x1b[31mc\r\x9b\u009bd\n\te"
	want := "a]52;c;ZXZpbA==b[31mcd\n\te"
	if got := cutText(in); got != want {
		t.Errorf("cutText(%q) = %q, want %q", in, got, want)
	}
}

func TestRecapCutsLongText(t *testing.T) {
	long := strings.Repeat("é", maxRecapRunes+50)
	if got := []rune(cutText(long)); len(got) != maxRecapRunes+1 || got[len(got)-1] != '…' {
		t.Errorf("cut text has %d runes", len(got))
	}
}
