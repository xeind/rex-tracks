package restore

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	blockA = "01a28920-131c-7deb-866c-389d5d7701c2"
	blockB = "01a289c8-922b-71ca-8336-59aa2b764e82"
	blockC = "01a289de-74a0-7eb4-8f84-a60f4bcf13af"
	convID = "0c4d5e6f-1a2b-4c3d-8e4f-5a6b7c8d9e0f"
)

func newState(t *testing.T) State { return State{Dir: filepath.Join(t.TempDir(), "state")} }

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func TestRecordRoundTrip(t *testing.T) {
	s := newState(t)
	argv := []string{"claude", "--resume", convID}
	if err := s.WriteRecord(blockA, argv); err != nil {
		t.Fatal(err)
	}
	got, ok := s.Record(blockA)
	if !ok || !reflect.DeepEqual(got, argv) {
		t.Fatalf("Record = %v, %v; want %v", got, ok, argv)
	}
	raw, _ := os.ReadFile(filepath.Join(s.Dir, blockA))
	if string(raw) != "claude\n--resume\n"+convID+"\n" {
		t.Errorf("file = %q, want one argument per line", raw)
	}
	if exists(filepath.Join(s.Dir, blockA+".new")) {
		t.Error("temporary file left behind")
	}
	if info, _ := os.Stat(filepath.Join(s.Dir, blockA)); info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	if _, ok := s.Record(blockB); ok {
		t.Error("Record found a pane that has none")
	}
}

func TestWriteRecordClearsExitedMark(t *testing.T) {
	s := newState(t)
	s.WriteRecord(blockA, []string{"agy"})
	s.MarkExited(blockA, time.Unix(1000, 0))
	s.WriteRecord(blockA, []string{"agy"})
	if exists(filepath.Join(s.Dir, blockA+".exited")) {
		t.Error("exited mark survived a new record")
	}
}

func TestBlockNameRefusesPaths(t *testing.T) {
	if name, err := BlockName("block:" + blockA); err != nil || name != blockA {
		t.Errorf("BlockName = %q, %v", name, err)
	}
	for _, bad := range []string{"", "block:", "../x", "block:../" + blockA, blockA + "/x"} {
		if _, err := BlockName(bad); err == nil {
			t.Errorf("BlockName(%q) accepted", bad)
		}
	}
}

func probes(lsof map[string]string) Probes {
	return Probes{
		Lsof:    func(pid string) string { return lsof[pid] },
		Started: func(string) (time.Time, error) { return time.Time{}, errors.New("no ps") },
	}
}

func TestClaudeLookup(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/sessions/4242.json"), `{"pid":4242,"sessionId":"`+convID+`"}`)
	writeFile(t, filepath.Join(home, ".claude/sessions/4343.json"), `{"sessionId":"not an id"}`)
	got := HarnessCommand(home, "4242", "claude", probes(nil))
	if want := []string{"claude", "--resume", convID}; !reflect.DeepEqual(got, want) {
		t.Errorf("claude = %v, want %v", got, want)
	}
	for _, pid := range []string{"4343", "9999"} {
		if got := HarnessCommand(home, pid, "claude", probes(nil)); got != nil {
			t.Errorf("claude pid %s = %v, want nothing", pid, got)
		}
	}
}

func TestAgyLookup(t *testing.T) {
	other := "11111111-2222-4333-8444-555555555555"
	lsof := map[string]string{
		"1": "agy 1 u REG /Users/u/.gemini/antigravity-cli/brain/" + convID + "/log\nagy 1 u REG /Users/u/.gemini/antigravity-cli/brain/" + convID + "/x",
		"2": "agy 2 u REG /Users/u/.gemini/antigravity-cli/brain/" + convID + "/a\nagy 2 u REG /Users/u/.gemini/antigravity-cli/brain/" + other + "/b",
		"3": "agy 3 u REG /tmp/other",
	}
	got := HarnessCommand("/h", "1", "agy", probes(lsof))
	if want := []string{"agy", "--conversation", convID}; !reflect.DeepEqual(got, want) {
		t.Errorf("one conversation = %v, want %v", got, want)
	}
	for _, pid := range []string{"2", "3"} {
		if got := HarnessCommand("/h", pid, "agy", probes(lsof)); got != nil {
			t.Errorf("pid %s = %v, want nothing", pid, got)
		}
	}
}

func TestCodexLookup(t *testing.T) {
	home := t.TempDir()
	started := time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local)
	p := probes(nil)
	p.Started = func(string) (time.Time, error) { return started, nil }
	day := filepath.Join(home, ".codex/sessions/2026/12/20")
	late := "22222222-3333-4444-8555-666666666666"
	writeFile(t, filepath.Join(day, "rollout-2026-12-20T09-00-00-"+late+".jsonl"), "")
	writeFile(t, filepath.Join(day, "rollout-2026-12-20T10-02-30-"+late+".jsonl"), "")
	if got := HarnessCommand(home, "7", "codex", p); got != nil {
		t.Errorf("no rollout near the start = %v, want nothing", got)
	}
	writeFile(t, filepath.Join(day, "rollout-2026-12-20T10-00-04-"+convID+".jsonl"), "")
	got := HarnessCommand(home, "7", "codex", p)
	if want := []string{"codex", "resume", convID}; !reflect.DeepEqual(got, want) {
		t.Errorf("start-time match = %v, want %v", got, want)
	}

	// A rollout the process holds open wins, without a look at start times.
	open := filepath.Join(home, ".codex/sessions/2026/12/19/rollout-2026-12-19T08-00-00-"+late+".jsonl")
	p = probes(map[string]string{"8": "codex 8 u REG 1,18 0 1 " + open + "\n"})
	got = HarnessCommand(home, "8", "codex", p)
	if want := []string{"codex", "resume", late}; !reflect.DeepEqual(got, want) {
		t.Errorf("open rollout = %v, want %v", got, want)
	}
}

// fakeRex answers a scan from a table.
type fakeRex struct {
	started  string
	sessions map[string]string // session ID to report
	failList bool
	failDo   map[string]bool
}

func (f fakeRex) Started() string { return f.started }
func (f fakeRex) Sessions() ([]string, error) {
	if f.failList {
		return nil, errors.New("rex ls failed")
	}
	var ids []string
	for id := range f.sessions {
		ids = append(ids, id)
	}
	return ids, nil
}
func (f fakeRex) Report(session string) (string, error) {
	if f.failDo[session] {
		return "", errors.New("rex do failed")
	}
	return f.sessions[session], nil
}

func line(block, pid, name, argv0, reported string) string {
	return "block:" + block + "\t" + pid + "\t" + name + "\t" + argv0 + "\t" + reported + "\n"
}

func scanner(t *testing.T, rex Rex, home string, now int64) Scanner {
	return Scanner{Rex: rex, State: newState(t), Home: home, Probes: probes(nil),
		Now: func() time.Time { return time.Unix(now, 0) }}
}

func TestScanRecordsAndMarksExit(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".claude/sessions/55.json"), `{"sessionId":"`+convID+`"}`)
	report := line(blockA, "55", "node", "claude", "") + // seen from outside
		line(blockB, "66", "pi", "pi", "pi\x1f--session\x1fabc") + // Rex's own record
		line(blockC, "77", "nu", "/bin/nu", "") + // shell, no record
		"ok\n"
	s := scanner(t, fakeRex{started: "S1", sessions: map[string]string{"session:1": report}}, home, 5000)
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.State.Record(blockA); !reflect.DeepEqual(got, []string{"claude", "--resume", convID}) {
		t.Errorf("claude record = %v", got)
	}
	if got, _ := s.State.Record(blockB); !reflect.DeepEqual(got, []string{"pi", "--session", "abc"}) {
		t.Errorf("reported record = %v", got)
	}
	if _, ok := s.State.Record(blockC); ok {
		t.Error("a shell pane got a record")
	}
	if server, _ := os.ReadFile(filepath.Join(s.State.Dir, "server")); string(server) != "S1\n5000\n" {
		t.Errorf("server file = %q", server)
	}

	// Pane A's shell is back in front: marked left. Pane B shows a tool: no mark.
	report = line(blockA, "56", "zsh", "-zsh", "") + line(blockB, "67", "git", "git", "") + "ok\n"
	s.Rex = fakeRex{started: "S1", sessions: map[string]string{"session:1": report}}
	s.Now = func() time.Time { return time.Unix(5300, 0) }
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(s.State.Dir, blockA+".exited")); string(got) != "5300\n" {
		t.Errorf("exited mark = %q, want 5300", got)
	}
	if exists(filepath.Join(s.State.Dir, blockB+".exited")) {
		t.Error("a tool in front marked the agent as left")
	}
}

func TestScanNewServerMovesServerEndToPreviousEnd(t *testing.T) {
	s := scanner(t, fakeRex{started: "S2", sessions: map[string]string{}}, t.TempDir(), 9000)
	writeFile(t, filepath.Join(s.State.Dir, "server"), "S1\n8000\n")
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(s.State.Dir, "previous_end")); string(got) != "8000\n" {
		t.Errorf("previous_end = %q, want 8000", got)
	}
}

func TestScanDoesNothingWithoutServer(t *testing.T) {
	s := scanner(t, fakeRex{}, t.TempDir(), 1)
	if err := s.Scan(); err == nil {
		t.Error("a scan with no server reported success")
	}
	if exists(s.State.Dir) {
		t.Error("scan wrote state with no server")
	}
}

// One session that fails must not cost the panes of the others.
func TestScanRecordsTheOtherSessionsWhenOneFails(t *testing.T) {
	good := line(blockA, "1", "pi", "pi", "pi\x1f--session\x1fabc") + "ok\n"
	s := scanner(t, fakeRex{started: "S1", sessions: map[string]string{"session:1": good, "session:2": ""},
		failDo: map[string]bool{"session:2": true}}, t.TempDir(), 1)
	if err := s.Scan(); err == nil {
		t.Error("the failed session was not reported")
	}
	if _, ok := s.State.Record(blockA); !ok {
		t.Error("the pane of the good session has no record")
	}
}

// A report holds one line per pane and a record one argument per line, so a
// line break inside an argument must not reach either.
func TestPaneReportKeepsAnArgumentWithTwoLinesWhole(t *testing.T) {
	if os.Getenv("REX_BLOCK") == "" {
		t.Skip("needs a Rex pane: rex do runs the script")
	}
	const server = `rex = { session = {}, block = {} }
function rex.session.list_blocks() return { blocks = { { block_id = "block:` + blockA + `", flavor = "terminal" } } } end
function rex.block.call(_, method)
  if method == "process" then return { foreground = { pid = 7, name = "pi", argv0 = "pi" } } end
  return { records = { { chosen = true, trusted = true,
    command = { "pi", "--session", "abc", "--append-system-prompt", "two\nlines\r\nor three" } } } }
end
`
	script := filepath.Join(t.TempDir(), "report.lua")
	writeFile(t, script, server+paneReport)
	out, err := exec.Command("rex", "--autostart=false", "do", script).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	s := scanner(t, fakeRex{started: "S1", sessions: map[string]string{"session:1": string(out)}}, t.TempDir(), 1)
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	want := []string{"pi", "--session", "abc", "--append-system-prompt", "two lines or three"}
	if got, _ := s.State.Record(blockA); !slices.Equal(got, want) {
		t.Errorf("record = %q, want %q", got, want)
	}
}

func command(t *testing.T, s State, block, started string) ([]string, error) {
	t.Helper()
	return s.Command(block, func() string { return started })
}

// The user quit the agent an hour before the server ended: the pane stays
// closed and the record goes.
func TestCommandAfterQuitLongAgo(t *testing.T) {
	s := newState(t)
	s.WriteRecord(blockA, []string{"claude", "--resume", convID})
	s.MarkExited(blockA, time.Unix(10000-3600, 0))
	writeFile(t, filepath.Join(s.Dir, "server"), "S1\n10000\n") // no scan has seen S2 yet
	if _, err := command(t, s, blockA, "S2"); !errors.Is(err, ErrNoRecord) {
		t.Fatalf("err = %v, want ErrNoRecord", err)
	}
	for _, name := range []string{blockA, blockA + ".exited"} {
		if exists(filepath.Join(s.Dir, name)) {
			t.Errorf("%s not removed", name)
		}
	}
}

// macOS ended the agent 10 s before the server: the pane resumes it.
func TestCommandAfterKillAtShutdown(t *testing.T) {
	want := []string{"agy", "--conversation", convID}
	for name, setup := range map[string]func(dir string){
		"before a scan saw the new server": func(dir string) { writeFile(t, filepath.Join(dir, "server"), "S1\n10000\n") },
		"after a scan saw it": func(dir string) {
			writeFile(t, filepath.Join(dir, "server"), "S2\n10400\n")
			writeFile(t, filepath.Join(dir, "previous_end"), "10000\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newState(t)
			s.WriteRecord(blockA, want)
			s.MarkExited(blockA, time.Unix(10000-10, 0))
			setup(s.Dir)
			got, err := command(t, s, blockA, "S2")
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("Command = %v, %v; want %v", got, err, want)
			}
			if exists(filepath.Join(s.Dir, blockA+".exited")) {
				t.Error("exited mark kept after resuming")
			}
		})
	}
}

func TestCommandUnknownServerEndCountsAsLongAgo(t *testing.T) {
	s := newState(t)
	s.WriteRecord(blockA, []string{"codex", "resume", convID})
	s.MarkExited(blockA, time.Unix(10, 0))
	if _, err := command(t, s, blockA, "S2"); !errors.Is(err, ErrNoRecord) {
		t.Fatalf("err = %v, want ErrNoRecord", err)
	}
}

func TestCommandWithoutExitMarkNeverAsksRex(t *testing.T) {
	s := newState(t)
	s.WriteRecord(blockA, []string{"pi"})
	got, err := s.Command(blockA, func() string { t.Fatal("asked the server"); return "" })
	if err != nil || !reflect.DeepEqual(got, []string{"pi"}) {
		t.Fatalf("Command = %v, %v", got, err)
	}
	if _, err := s.Command(blockB, nil); !errors.Is(err, ErrNoRecord) {
		t.Errorf("pane without record: err = %v", err)
	}
}

func TestStatus(t *testing.T) {
	s := newState(t)
	s.WriteRecord(blockB, []string{"pi", "--session", "x"})
	s.WriteRecord(blockA, []string{"agy"})
	s.MarkExited(blockA, time.Unix(1, 0))
	writeFile(t, filepath.Join(s.Dir, "server"), "S\n1\n")
	got, _ := s.Status()
	want := []string{blockA + "  agy  (left the pane)", blockB + "  pi --session x"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Status = %q, want %q", got, want)
	}
}

// pruneFixture holds records for three panes and a few other files. The
// server has panes A and B.
func pruneFixture(t *testing.T, rex fakeRex) Scanner {
	s := scanner(t, rex, t.TempDir(), 2000)
	for _, b := range []string{blockA, blockB, blockC} {
		s.State.WriteRecord(b, []string{"agy"})
	}
	s.State.MarkExited(blockC, time.Unix(1, 0))
	writeFile(t, filepath.Join(s.State.Dir, "server"), rex.started+"\n1000\n")
	writeFile(t, filepath.Join(s.State.Dir, "notes"), "keep")
	return s
}

func remaining(s Scanner) []string {
	entries, _ := os.ReadDir(s.State.Dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestScanPrunesPanesTheServerNoLongerHas(t *testing.T) {
	report := line(blockA, "1", "agy", "agy", "agy\x1f--conversation\x1f"+convID) + "block:" + blockB + "\t\t\t\t\nok\n"
	s := pruneFixture(t, fakeRex{started: "1970-01-01T00:00:00Z", sessions: map[string]string{"session:1": report}})
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	want := []string{blockA, blockB, "notes", "server"}
	if got := remaining(s); !reflect.DeepEqual(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
}

// The watcher scans again seconds after the first scan of a new server, when
// Rex may still be opening the panes it restores.
func TestScanKeepsRecordsUntilANewServerHasSettled(t *testing.T) {
	start := time.Date(2026, 12, 20, 11, 29, 28, 206828000, time.UTC)
	report := line(blockA, "1", "pi", "pi", "pi\x1f--session\x1fabc") + "ok\n"
	s := pruneFixture(t, fakeRex{started: start.Format(time.RFC3339Nano), sessions: map[string]string{"session:1": report}})
	for _, step := range []struct {
		age  time.Duration
		kept bool
	}{{14 * time.Second, true}, {16 * time.Second, true}, {settleTime - time.Second, true}, {settleTime, false}} {
		s.Now = func() time.Time { return start.Add(step.age) }
		if err := s.Scan(); err != nil {
			t.Fatal(err)
		}
		if got := exists(filepath.Join(s.State.Dir, blockB)); got != step.kept {
			t.Errorf("server up for %v: record of an unlisted pane kept = %v, want %v", step.age, got, step.kept)
		}
	}
}

func TestScanKeepsRecordsWhenTheStartTimeIsUnreadable(t *testing.T) {
	report := line(blockA, "1", "pi", "pi", "pi\x1f--session\x1fabc") + "ok\n"
	s := pruneFixture(t, fakeRex{started: "S1", sessions: map[string]string{"session:1": report}})
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(s.State.Dir, blockB)) {
		t.Error("a record was removed with the server's age unknown")
	}
}

func TestScanKeepsRecordsWhenTheQueryIsNotWhole(t *testing.T) {
	good := line(blockA, "1", "agy", "agy", "") + "ok\n"
	cases := map[string]fakeRex{
		"ls fails":                   {started: "S1", failList: true},
		"no sessions":                {started: "S1", sessions: map[string]string{}},
		"do fails":                   {started: "S1", sessions: map[string]string{"session:1": good, "session:2": ""}, failDo: map[string]bool{"session:2": true}},
		"report cut short":           {started: "S1", sessions: map[string]string{"session:1": good, "session:2": "block:" + blockB + "\t\t\t\t\n"}},
		"empty report":               {started: "S1", sessions: map[string]string{"session:1": ""}},
		"report lists no block":      {started: "S1", sessions: map[string]string{"session:1": "ok\n"}},
		"first scan of a new server": {started: "S1", sessions: map[string]string{"session:1": good}},
	}
	wantErr := map[string]string{
		"ls fails":         "rex ls failed",
		"do fails":         "session:2: rex do failed",
		"report cut short": "session:2: pane report cut short",
		"empty report":     "session:1: pane report cut short",
	}
	for name, rex := range cases {
		t.Run(name, func(t *testing.T) {
			s := pruneFixture(t, rex)
			if name == "first scan of a new server" {
				writeFile(t, filepath.Join(s.State.Dir, "server"), "S0\n1000\n")
			}
			err := s.Scan()
			if want := wantErr[name]; want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Errorf("err = %v, want %q", err, want)
			}
			for _, b := range []string{blockA, blockB, blockC, blockC + ".exited"} {
				if !exists(filepath.Join(s.State.Dir, b)) {
					t.Errorf("%s was pruned", b)
				}
			}
		})
	}
}

func TestSecondsReadsDamagedFileAsZero(t *testing.T) {
	for in, want := range map[string]int64{"12\n": 12, "": 0, "x": 0, " 7 ": 7} {
		if got := seconds(in); got != want {
			t.Errorf("seconds(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestSystemProbeReadsOwnStartTime(t *testing.T) {
	got, err := SystemProbes().Started(strconv.Itoa(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	if age := time.Since(got); age < 0 || age > time.Hour {
		t.Errorf("start time %v is %v old", got, age)
	}
}
