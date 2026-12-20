package adapters

import (
	"reflect"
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
