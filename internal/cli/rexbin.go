package cli

import (
	"os"
	"os/exec"
	"path/filepath"
)

// rexBinary returns the rex to run. The Rex server starts a config action
// with an environment that has no REX_BIN_DIR and a PATH of
// /usr/bin:/bin:/usr/sbin:/sbin, so rex is often not on the PATH. After
// REX_BIN_DIR, the server's own rex, come the PATH and the places Rex
// installs it. The order matches rexcli.binary in rex-fingers. When no
// candidate exists, it returns "rex" and the run fails with a clear error.
func rexBinary() string {
	candidates := []string{}
	if dir := os.Getenv("REX_BIN_DIR"); dir != "" {
		candidates = append(candidates, filepath.Join(dir, "rex"))
	}
	if path, err := exec.LookPath("rex"); err == nil {
		candidates = append(candidates, path)
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates,
			filepath.Join(home, "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"),
			filepath.Join(home, ".local/bin/rex"))
	}
	candidates = append(candidates, "/usr/local/bin/rex", "/usr/bin/rex")
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			if abs, err := filepath.Abs(c); err == nil {
				return abs
			}
			return c
		}
	}
	return "rex"
}
