package restore

// The report format and the way to find a pane's token follow rex-resume/
// report.lua of raptorpack (github.com/evgeny-golubev/raptorpack), adapted
// to Go. Copyright (c) 2026 Evgeny Golubev, MIT.

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Reporter tells Rex how to resume the program of a pane.
type Reporter interface {
	// Report sends argv as the command that resumes process pid. It reports
	// whether a report was written. Rex may still ignore or reject it.
	Report(pid string, argv []string) bool
}

// TerminalReporter writes an OSC 7577 report (the Program Resume Protocol)
// to the terminal device of the process. Tests replace Token and Write.
type TerminalReporter struct {
	// Token returns the terminal device name and the OSC7577_TOKEN of
	// process pid, or "" for both when the process has none.
	Token func(pid string) (tty, token string)
	// Write sends data to the terminal device.
	Write func(tty, data string) error
	Now   func() time.Time
}

// SystemReporter reads the token with ps and writes to /dev/ttysNNN.
func SystemReporter() TerminalReporter {
	return TerminalReporter{Token: psToken, Write: writeTTY, Now: time.Now}
}

var (
	ttyName    = regexp.MustCompile(`^\s*(ttys\d+)\s`)
	tokenEntry = regexp.MustCompile(`OSC7577_TOKEN=([A-Za-z0-9_-]+)`)
)

// parseTerminal reads the output of ps -E -o tty=,command=. The environment
// follows the command line, so the last token entry is the process's own.
// The token has between 22 and 64 characters.
func parseTerminal(out string) (tty, token string) {
	m := ttyName.FindStringSubmatch(out)
	entries := tokenEntry.FindAllStringSubmatch(out, -1)
	if m == nil || len(entries) == 0 {
		return "", ""
	}
	token = entries[len(entries)-1][1]
	if len(token) < 22 || len(token) > 64 {
		return "", ""
	}
	return m[1], token
}

// psToken reads the environment of process pid. macOS shows it only for
// the user's own programs, not for those in /bin or /usr/bin.
func psToken(pid string) (string, string) {
	out, err := output("/bin/ps", "-E", "-ww", "-o", "tty=,command=", "-p", pid)
	if err != nil {
		return "", ""
	}
	return parseTerminal(string(out))
}

// writeTTY gives up after outsideLimit: a terminal whose output is paused or
// not read takes no data. O_NONBLOCK is what makes the deadline work.
func writeTTY(tty, data string) error {
	f, err := os.OpenFile("/dev/"+tty, os.O_WRONLY|syscall.O_NOCTTY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	if err = f.SetWriteDeadline(time.Now().Add(outsideLimit)); err == nil {
		_, err = f.WriteString(data)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// reportBody is the signed part of a report: the pid, the time, and the argv in
// base64. The mac is the SHA-256 of the body, ":", and the token.
func reportBody(pid string, argv []string, token string, now time.Time) string {
	args := make([]string, len(argv))
	for i, a := range argv {
		args[i] = base64.StdEncoding.EncodeToString([]byte(a))
	}
	body := "pid=" + pid + ":time=" + strconv.FormatInt(now.Unix(), 10) + ":argv=" + strings.Join(args, ",")
	sum := sha256.Sum256([]byte(body + ":" + token))
	return body + ":mac=" + hex.EncodeToString(sum[:])
}

func (r TerminalReporter) Report(pid string, argv []string) bool {
	tty, token := r.Token(pid)
	if tty == "" {
		return false
	}
	return r.Write(tty, "\x1b]7577;"+reportBody(pid, argv, token, r.Now())+"\x1b\\") == nil
}
