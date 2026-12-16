// Package fixtures gives tests a copy of the synthetic home folder in
// testdata/home, with the file times the tests expect. The files hold
// made-up text only; no test reads a real session.
package fixtures

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// Base is the time that the offsets in Minutes count from.
var Base = time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)

// Minutes maps a fixture path under the home folder to its age after Base,
// in minutes. Newer files sort first in a list.
var Minutes = map[string]int{
	".claude/projects/-work-alpha/11111111-1111-4111-8111-111111111111.jsonl":      600,
	".claude/projects/-work-alpha/22222222-2222-4222-8222-222222222222.jsonl":      660,
	".claude/projects/-work-alpha/33333333-3333-4333-8333-333333333333.jsonl":      650,
	".claude/projects/-work-alpha/55555555-5555-4555-8555-555555555555.jsonl":      510,
	".claude/projects/-work-alpha/66666666-6666-4666-8666-666666666666.jsonl":      700,
	".claude/projects/-work-alpha-beta/77777777-7777-4777-8777-777777777777.jsonl": 300,
	".claude/projects/-work-alpha-beta/88888888-8888-4888-8888-888888888888.jsonl": 310,
	".claude/projects/-work-other/99999999-9999-4999-8999-999999999999.jsonl":      100,

	".pi/agent/sessions/--work-alpha--/2026-01-10T09-00-00-000Z_aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa.jsonl":      540,
	".pi/agent/sessions/--work-alpha--/2026-01-10T12-00-00-000Z_bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb.jsonl":      720,
	".pi/agent/sessions/--work-alpha-beta--/2026-01-10T08-00-00-000Z_cccccccc-cccc-4ccc-8ccc-cccccccccccc.jsonl": 480,
	".pi/agent/sessions/--work-alpha-beta--/2026-01-10T07-00-00-000Z_dddddddd-dddd-4ddd-8ddd-dddddddddddd.jsonl": 420,
	".pi/agent/sessions/--work-other--/2026-01-10T06-00-00-000Z_eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee.jsonl":      90,
}

// Home copies testdata/home to a temporary folder, sets the file times, and
// returns the folder. The copy lets a test change files without touching
// the checked-in fixtures.
func Home(t *testing.T) string {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	src := filepath.Join(filepath.Dir(here), "..", "..", "testdata", "home")
	dst := t.TempDir()
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	for rel, minutes := range Minutes {
		at := Base.Add(time.Duration(minutes) * time.Minute)
		if err := os.Chtimes(filepath.Join(dst, rel), at, at); err != nil {
			t.Fatal(err)
		}
	}
	return dst
}

// Unix returns the Unix time of a fixture file, for a test to compare.
func Unix(rel string) int64 {
	return Base.Add(time.Duration(Minutes[rel]) * time.Minute).Unix()
}
