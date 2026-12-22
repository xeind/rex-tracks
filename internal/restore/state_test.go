package restore

import (
	"path/filepath"
	"testing"
)

func TestStateDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("REX_TRACKS_STATE", "")
	if got, err := StateDir(); err != nil || got != filepath.Join(home, ".local/state/rex-tracks") {
		t.Errorf("default = %q, %v", got, err)
	}
	t.Setenv("REX_TRACKS_STATE", "/elsewhere")
	if got, err := StateDir(); err != nil || got != "/elsewhere" {
		t.Errorf("with REX_TRACKS_STATE = %q, %v", got, err)
	}
}
