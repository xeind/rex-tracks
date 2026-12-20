package restore

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

const (
	cursorCwd = "/Users/u/dev/app"
	chatA     = "1a2b3c4d-1111-4222-8333-444455556666"
	chatB     = "2b3c4d5e-1111-4222-8333-444455556666"
	chatC     = "3c4d5e6f-1111-4222-8333-444455556666"
)

// cursorFixture is a home with Cursor chats for one folder and the probes of
// one process, pid 9, that runs in it.
type cursorFixture struct {
	t       *testing.T
	home    string
	folder  string
	started time.Time
	args    string
	meta    map[string]string // database path to the row's text
	probes  Probes
}

func newCursorFixture(t *testing.T) *cursorFixture {
	sum := md5.Sum([]byte(cursorCwd))
	home := t.TempDir()
	f := &cursorFixture{
		t:       t,
		home:    home,
		folder:  filepath.Join(home, ".cursor/chats", hex.EncodeToString(sum[:])),
		started: time.Date(2026, 12, 20, 10, 0, 0, 0, time.Local),
		meta:    map[string]string{},
	}
	if err := os.MkdirAll(f.folder, 0o755); err != nil {
		t.Fatal(err)
	}
	f.probes = Probes{
		Lsof: func(string) string {
			return "node 9 u cwd DIR 1,18 640 123 " + cursorCwd + "\nnode 9 u txt REG 1,18 10 5 /usr/bin/node\n"
		},
		Started:    func(string) (time.Time, error) { return f.started, nil },
		Args:       func(string) string { return f.args },
		CursorMeta: func(db string) string { return f.meta[db] },
	}
	return f
}

// chat adds a chat created at `created`, last written at `written`.
func (f *cursorFixture) chat(id string, created, written time.Time, extra string) {
	dir := filepath.Join(f.folder, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	db := filepath.Join(dir, "store.db")
	if err := os.WriteFile(db, nil, 0o644); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Chtimes(db, written, written); err != nil {
		f.t.Fatal(err)
	}
	json := fmt.Sprintf(`{"agentId":%q,"createdAt":%d%s}`, id, created.UnixMilli(), extra)
	f.meta[db] = hex.EncodeToString([]byte(json))
}

func (f *cursorFixture) lookup(harness string) []string {
	return HarnessCommand(f.home, "9", harness, f.probes)
}

func TestCursorLookupFollowsResumeFlag(t *testing.T) {
	f := newCursorFixture(t)
	// An old chat the process reopened: no chat began since its start.
	f.chat(chatA, f.started.Add(-48*time.Hour), f.started.Add(-time.Hour), "")
	want := []string{"cursor-agent", "--resume", chatA}
	for _, args := range []string{
		"node index.js --resume " + chatA,
		"/x/cursor-agent --resume=" + chatA + " --yolo",
	} {
		f.args = args
		for _, harness := range []string{"cursor-agent", "agent"} {
			if got := f.lookup(harness); !reflect.DeepEqual(got, want) {
				t.Errorf("%q as %s = %v, want %v", args, harness, got, want)
			}
		}
	}
}

func TestCursorLookupRefusesAnIDThatIsNotAChatID(t *testing.T) {
	f := newCursorFixture(t)
	f.chat(chatA, f.started.Add(time.Second), f.started.Add(time.Second), "")
	for _, id := range []string{
		"../" + chatA,
		"$(touch${IFS}x)",
		"a;b",
		"1A2B3C4D-1111-4222-8333-444455556666", // upper case
		"1a2b3c4d-1111-4222-8333-44445555666",  // one character short
		"1a2b3c4d-1111-4222-8333-4444555566667",
		"latest",
		chatB, // a valid ID with no chat
	} {
		f.args = "cursor-agent --resume " + id
		if got := f.lookup("cursor-agent"); got != nil {
			t.Errorf("--resume %q = %v, want nothing", id, got)
		}
	}
}

func TestCursorLookupFindsTheOneChatBegunSinceStart(t *testing.T) {
	f := newCursorFixture(t)
	f.args = "node index.js"
	late := f.started.Add(30 * time.Second)
	f.chat(chatA, late, late, "")
	// Chats that must not count: older than the process, begun before it but
	// written after, and a subagent's.
	f.chat(chatB, f.started.Add(-time.Hour), late, "")
	f.chat(chatC, late, late, `,"subagentInfo":{"parentAgentId":"`+chatA+`"}`)
	f.chat("not-a-chat-id", late, late, "")
	want := []string{"cursor-agent", "--resume", chatA}
	if got := f.lookup("cursor-agent"); !reflect.DeepEqual(got, want) {
		t.Errorf("one new chat = %v, want %v", got, want)
	}
	f.args = "cursor-agent --resume"
	if got := f.lookup("agent"); !reflect.DeepEqual(got, want) {
		t.Errorf("bare --resume = %v, want %v", got, want)
	}
}

func TestCursorLookupTakesNoChatWhenSeveralAreNew(t *testing.T) {
	f := newCursorFixture(t)
	late := f.started.Add(30 * time.Second)
	f.chat(chatA, late, late, "")
	f.chat(chatB, late.Add(time.Minute), late.Add(time.Minute), "")
	if got := f.lookup("cursor-agent"); got != nil {
		t.Errorf("two new chats = %v, want nothing", got)
	}
}

func TestCursorLookupSkipsAChatWithNoReadableMeta(t *testing.T) {
	f := newCursorFixture(t)
	late := f.started.Add(30 * time.Second)
	f.chat(chatA, late, late, "")
	f.meta[filepath.Join(f.folder, chatA, "store.db")] = "7b22" + "zz" // not hex
	f.chat(chatB, late, late, "")
	f.meta[filepath.Join(f.folder, chatB, "store.db")] = hex.EncodeToString([]byte("not json"))
	f.chat(chatC, late, late, "")
	f.meta[filepath.Join(f.folder, chatC, "store.db")] = ""
	if got := f.lookup("cursor-agent"); got != nil {
		t.Errorf("unreadable meta = %v, want nothing", got)
	}
}

func TestCursorLookupReadsTheWriteAheadLog(t *testing.T) {
	f := newCursorFixture(t)
	late := f.started.Add(30 * time.Second)
	// The database file is old; the new chat's writes sit in the -wal file.
	f.chat(chatA, late, f.started.Add(-time.Hour), "")
	if got := f.lookup("cursor-agent"); got != nil {
		t.Errorf("no recent write = %v, want nothing", got)
	}
	wal := filepath.Join(f.folder, chatA, "store.db-wal")
	if err := os.WriteFile(wal, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(wal, late, late); err != nil {
		t.Fatal(err)
	}
	if got := f.lookup("cursor-agent"); len(got) != 3 || got[2] != chatA {
		t.Errorf("recent -wal write = %v, want chat %s", got, chatA)
	}
}

// A process named agent is Cursor only when a Cursor chat says so.
func TestAgentWithoutACursorChatIsNotCursor(t *testing.T) {
	f := newCursorFixture(t)
	f.args = "/usr/local/bin/agent --serve"
	if got := f.lookup("agent"); got != nil {
		t.Errorf("no chats = %v, want nothing", got)
	}

	// No Cursor on the machine: no probe runs.
	refuse := func(string) string { t.Fatal("a probe ran"); return "" }
	p := Probes{Lsof: refuse, Args: refuse, CursorMeta: refuse,
		Started: func(string) (time.Time, error) { t.Fatal("a probe ran"); return time.Time{}, nil }}
	if got := HarnessCommand(t.TempDir(), "9", "agent", p); got != nil {
		t.Errorf("no ~/.cursor = %v, want nothing", got)
	}

	// A folder with chats of another working folder.
	f.probes.Lsof = func(string) string { return "agent 9 u cwd DIR 1,18 64 1 /Users/u/elsewhere\n" }
	f.chat(chatA, f.started.Add(time.Second), f.started.Add(time.Second), "")
	if got := f.lookup("agent"); got != nil {
		t.Errorf("another folder = %v, want nothing", got)
	}
}

func TestCursorLookupNeedsAWorkingFolder(t *testing.T) {
	f := newCursorFixture(t)
	f.chat(chatA, f.started.Add(time.Second), f.started.Add(time.Second), "")
	f.probes.Lsof = func(string) string { return "" }
	if got := f.lookup("cursor-agent"); got != nil {
		t.Errorf("no lsof output = %v, want nothing", got)
	}
}

func TestCursorLookupKeepsASpaceInTheFolder(t *testing.T) {
	m := lsofCwd.FindStringSubmatch("node 9 u cwd DIR 1,18 640 123 /Users/u/My Projects/app\n")
	if m == nil || m[1] != "/Users/u/My Projects/app" {
		t.Errorf("cwd = %q", m)
	}
}

func TestScanRecordsCursorButNeverReportsIt(t *testing.T) {
	f := newCursorFixture(t)
	f.chat(chatA, f.started.Add(time.Second), f.started.Add(time.Second), "")
	rep := &fakeReporter{ok: true}
	// pane A runs agent in Cursor's folder; pane B runs another agent.
	other := f.probes
	other.Lsof = func(pid string) string {
		if pid == "10" {
			return "agent 10 u cwd DIR 1,18 64 1 /Users/u/elsewhere\n"
		}
		return f.probes.Lsof(pid)
	}
	s := scanner(t, fakeRex{started: "S1", sessions: map[string]string{"session:1": line(blockA, "9", "node", "agent", "") +
		line(blockB, "10", "agent", "agent", "") + "ok\n"}}, f.home, 5000)
	s.Probes = other
	s.Reporter = rep
	if err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.State.Record(blockA); !reflect.DeepEqual(got, []string{"cursor-agent", "--resume", chatA}) {
		t.Errorf("cursor record = %v", got)
	}
	if _, ok := s.State.Record(blockB); ok {
		t.Error("an agent with no Cursor chat got a record")
	}
	if len(rep.sent) != 0 {
		t.Errorf("reports = %v, want none: Rex has no rule for Cursor", rep.sent)
	}
}

func TestSystemCursorMetaReadsARealDatabase(t *testing.T) {
	sqlite, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("no sqlite3")
	}
	db := filepath.Join(t.TempDir(), "store.db")
	text := hex.EncodeToString([]byte(`{"createdAt":1}`))
	script := "CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT); INSERT INTO meta VALUES ('0','" + text + "');"
	if out, err := exec.Command(sqlite, db, script).CombinedOutput(); err != nil {
		t.Fatalf("sqlite3: %v: %s", err, out)
	}
	p := SystemProbes()
	if got := p.CursorMeta(db); got != text {
		t.Errorf("meta = %q, want %q", got, text)
	}
	if meta, ok := readCursorMeta(p, db); !ok || meta.CreatedAt != 1 {
		t.Errorf("readCursorMeta = %+v, %v", meta, ok)
	}
	if got := p.CursorMeta(filepath.Join(t.TempDir(), "none.db")); got != "" {
		t.Errorf("missing database = %q, want empty", got)
	}
}

func TestSystemArgsReadsOwnCommandLine(t *testing.T) {
	if got := SystemProbes().Args(fmt.Sprint(os.Getpid())); got == "" {
		t.Error("no command line")
	}
}
