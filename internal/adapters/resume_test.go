package adapters

import (
	"reflect"
	"strings"
	"testing"
)

func TestResumeArgvForCursorTakesOnlyAChatID(t *testing.T) {
	id := "cf560696-e87c-4a1b-9d2e-0123456789ab"
	got, err := ResumeArgv("cursor", id)
	if want := []string{"cursor-agent", "--resume", id}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("ResumeArgv = %v, %v; want %v", got, err, want)
	}
	for _, bad := range []string{
		"", "latest", "../" + id, id + " --yolo", id + "\n", "$(x)", "a;b",
		"CF560696-E87C-4A1B-9D2E-0123456789AB",
		"cf560696-e87c-4a1b-9d2e-0123456789a",
	} {
		if got, err := ResumeArgv("cursor", bad); err == nil || got != nil {
			t.Errorf("ResumeArgv(%q) = %v, %v; want an error", bad, got, err)
		}
	}
}

// Each agent's resume command is built from an ID of the shape its files
// have, and from no other text.
func TestResumeArgvForCodexAgyAndOpenCode(t *testing.T) {
	uuid := "0199aaaa-0000-7000-8000-000000000001"
	opencode := "ses_0a1b2c3d4e5f6g7h8i9j0k1l2a"
	for _, c := range []struct {
		agent, id string
		want      []string
		bad       []string
	}{
		{"codex", uuid, []string{"codex", "resume", uuid}, []string{"", "--last", "last", uuid + " --yolo", uuid + "\n", "$(x)", "a;b", strings.ToUpper(uuid), uuid[1:], "../" + uuid}},
		{"agy", uuid, []string{"agy", "--conversation", uuid}, []string{"", "--continue", uuid + " --dangerously-skip-permissions", uuid + "\n", "`x`", strings.ToUpper(uuid), uuid + "0"}},
		{"opencode", opencode, []string{"opencode", "--session", opencode}, []string{"", "-s", "--continue", "ses_", "ses_a b", "ses_x;y", "ses_$(x)", opencode + "\n", "ses_" + strings.Repeat("a", 65), "SES_" + opencode[4:], uuid}},
	} {
		got, err := ResumeArgv(c.agent, c.id)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("ResumeArgv(%s, %q) = %v, %v; want %v", c.agent, c.id, got, err, c.want)
		}
		for _, bad := range c.bad {
			if got, err := ResumeArgv(c.agent, bad); err == nil || got != nil {
				t.Errorf("ResumeArgv(%s, %q) = %v, %v; want an error", c.agent, bad, got, err)
			}
		}
	}
}
