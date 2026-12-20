package restore

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const token = "abcdefghijklmnopqrstuvwxyz012345"

func TestParseTerminal(t *testing.T) {
	cases := []struct {
		name, out, tty, token string
	}{
		{"own program", "ttys004  agy --conversation x TERM=xterm OSC7577_TOKEN=" + token + " HOME=/Users/u", "ttys004", token},
		{"last entry wins", "ttys004  echo OSC7577_TOKEN=fake_fake_fake_fake_fake_ TERM=x OSC7577_TOKEN=" + token, "ttys004", token},
		{"no environment", "ttys004  /usr/bin/true", "", ""},
		{"no terminal", "??  agy OSC7577_TOKEN=" + token, "", ""},
		{"token too short", "ttys004  agy OSC7577_TOKEN=short", "", ""},
		{"token too long", "ttys004  agy OSC7577_TOKEN=" + strings.Repeat("a", 65), "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tty, tok := parseTerminal(c.out)
			if tty != c.tty || tok != c.token {
				t.Errorf("got %q, %q; want %q, %q", tty, tok, c.tty, c.token)
			}
		})
	}
}

func TestTerminalReporterWritesSignedReport(t *testing.T) {
	var gotTTY, gotData string
	r := TerminalReporter{
		Token: func(pid string) (string, string) {
			if pid != "77" {
				t.Errorf("token asked for pid %q", pid)
			}
			return "ttys004", token
		},
		Write: func(tty, data string) error { gotTTY, gotData = tty, data; return nil },
		Now:   func() time.Time { return time.Unix(1795543200, 0) },
	}
	if !r.Report("77", []string{"agy", "--conversation", convID}) {
		t.Fatal("Report = false")
	}
	if gotTTY != "ttys004" {
		t.Errorf("tty = %q", gotTTY)
	}
	// "agy", "--conversation" and the ID in base64.
	body := "pid=77:time=1795543200:argv=YWd5,LS1jb252ZXJzYXRpb24=," + base64.StdEncoding.EncodeToString([]byte(convID))
	sum := sha256.Sum256([]byte(body + ":" + token))
	want := "\x1b]7577;" + body + ":mac=" + hex.EncodeToString(sum[:]) + "\x1b\\"
	if gotData != want {
		t.Errorf("data = %q\nwant   %q", gotData, want)
	}
	if strings.Contains(gotData, token) {
		t.Error("the report holds the token")
	}
}

func TestTerminalReporterWritesNothingWithoutToken(t *testing.T) {
	wrote := false
	r := TerminalReporter{
		Token: func(string) (string, string) { return "", "" },
		Write: func(string, string) error { wrote = true; return nil },
		Now:   time.Now,
	}
	if r.Report("77", []string{"agy"}) || wrote {
		t.Errorf("report without token: wrote = %v", wrote)
	}
	r.Token = func(string) (string, string) { return "ttys004", token }
	r.Write = func(string, string) error { return errors.New("no such device") }
	if r.Report("77", []string{"agy"}) {
		t.Error("Report = true after a failed write")
	}
}

// fakeReporter records the reports a scan sends.
type fakeReporter struct {
	sent [][]string // pid, then argv
	ok   bool
}

func (f *fakeReporter) Report(pid string, argv []string) bool {
	f.sent = append(f.sent, append([]string{pid}, argv...))
	return f.ok
}

func agyHome() map[string]string {
	return map[string]string{"7": "agy 7 u REG /Users/u/.gemini/antigravity-cli/brain/" + convID + "/log"}
}

func reportScanner(t *testing.T, f *fakeReporter, report string) Scanner {
	s := scanner(t, fakeRex{started: "S1", sessions: map[string]string{"session:1": report}}, t.TempDir(), 5000)
	s.Probes = probes(agyHome())
	s.Reporter = f
	return s
}

func TestScanReportsAnAgentFoundFromOutsideOnce(t *testing.T) {
	f := &fakeReporter{ok: true}
	s := reportScanner(t, f, line(blockA, "7", "agy", "agy", "")+"ok\n")
	for i := 0; i < 3; i++ {
		if err := s.Scan(); err != nil {
			t.Fatal(err)
		}
	}
	want := [][]string{{"7", "agy", "--conversation", convID}}
	if !reflect.DeepEqual(f.sent, want) {
		t.Errorf("reports = %v, want %v", f.sent, want)
	}
	if got, _ := s.State.Record(blockA); !reflect.DeepEqual(got, []string{"agy", "--conversation", convID}) {
		t.Errorf("record = %v", got)
	}
	if !s.State.hasReported(blockA, "7", []string{"agy", "--conversation", convID}) {
		t.Error("the report is not remembered")
	}
}

func TestScanReportsAgainForAnotherCommand(t *testing.T) {
	f := &fakeReporter{ok: true}
	s := reportScanner(t, f, line(blockA, "7", "agy", "agy", "")+"ok\n")
	s.State.MarkReported(blockA, "7", []string{"agy", "--conversation", "another"})
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 1 {
		t.Errorf("reports = %v, want one", f.sent)
	}
}

// Rex keeps a record only while its process runs, so the same conversation
// in a new process, as after Rex resumes it, is reported again.
func TestScanReportsAgainForANewProcess(t *testing.T) {
	f := &fakeReporter{ok: true}
	s := reportScanner(t, f, line(blockA, "7", "agy", "agy", "")+"ok\n")
	s.State.MarkReported(blockA, "6", []string{"agy", "--conversation", convID})
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"7", "agy", "--conversation", convID}}
	if !reflect.DeepEqual(f.sent, want) {
		t.Errorf("reports = %v, want %v", f.sent, want)
	}
}

func TestScanSendsNoReportWhenRexHasATrustedRecord(t *testing.T) {
	f := &fakeReporter{ok: true}
	s := reportScanner(t, f, line(blockA, "7", "agy", "agy", "agy\x1f--conversation\x1f"+convID)+"ok\n")
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 0 {
		t.Errorf("reports = %v, want none", f.sent)
	}
}

func TestScanSendsNoReportForClaudeOrAShell(t *testing.T) {
	f := &fakeReporter{ok: true}
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/sessions/55.json"), `{"sessionId":"`+convID+`"}`)
	s := reportScanner(t, f, line(blockA, "55", "node", "claude", "")+line(blockB, "8", "zsh", "-zsh", "")+"ok\n")
	s.Home = home
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 0 {
		t.Errorf("reports = %v, want none", f.sent)
	}
}

func TestScanTriesAgainWhenNoReportWentOut(t *testing.T) {
	f := &fakeReporter{ok: false}
	s := reportScanner(t, f, line(blockA, "7", "agy", "agy", "")+"ok\n")
	for i := 0; i < 2; i++ {
		if err := s.Scan(); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.sent) != 2 {
		t.Errorf("tries = %d, want 2", len(f.sent))
	}
	if exists(filepath.Join(s.State.Dir, blockA+".reported")) {
		t.Error("an unsent report is marked as reported")
	}
}

func TestScanWithoutReporterOnlyRecords(t *testing.T) {
	s := reportScanner(t, nil, line(blockA, "7", "agy", "agy", "")+"ok\n")
	s.Reporter = nil
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.State.Record(blockA); !ok {
		t.Error("no record")
	}
}

func TestPruneRemovesReportedMarkOfAGonePane(t *testing.T) {
	s := newState(t)
	s.WriteRecord(blockA, []string{"agy"})
	s.MarkReported(blockA, "7", []string{"agy"})
	s.WriteRecord(blockB, []string{"agy"})
	s.MarkReported(blockB, "7", []string{"agy"})
	if err := s.Prune(map[string]bool{blockA: true}); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(s.Dir, blockA+".reported")) || exists(filepath.Join(s.Dir, blockB+".reported")) {
		t.Error("Prune did not remove exactly the mark of the gone pane")
	}
}
