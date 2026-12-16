package cli

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xeind/rex-tracks/internal/adapters"
)

// splitDirections are the values rex split takes for --split.
var splitDirections = map[string]bool{"right": true, "left": true, "above": true, "below": true}

// open reopens one session in a new split: it runs
//
//	rex split -s SESSION -b BLOCK --split DIRECTION --cwd DIR -- <resume argv>
//
// The resume argv comes from the agent's adapter, built from an ID that
// passes the agent's validator again here. Nothing the caller passes
// becomes a program or a flag of the new pane. rex starts with exec, with
// no shell. With --dry-run, open prints the argv, one quoted element each,
// and runs nothing.
func open(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sessionID := fs.String("session", "", "Rex session ID that holds the anchor block")
	block := fs.String("block", "", "Rex block ID to split")
	cwd := fs.String("cwd", "", "absolute folder the session ran in")
	agent := fs.String("agent", "", "agent of the session: claude or pi")
	id := fs.String("id", "", "ID of the session")
	direction := fs.String("split", "right", "where the new pane goes: right, left, above, or below")
	dryRun := fs.Bool("dry-run", false, "print the rex command and run nothing")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return err
		}
		return usageError{err.Error()}
	}
	if fs.NArg() > 0 {
		return usageError{fmt.Sprintf("unexpected argument %q", fs.Arg(0))}
	}
	for name, value := range map[string]string{"--session": *sessionID, "--block": *block, "--cwd": *cwd, "--agent": *agent, "--id": *id} {
		if value == "" {
			return usageError{name + " is required"}
		}
	}
	if !filepath.IsAbs(*cwd) {
		return usageError{"open needs --cwd with an absolute folder"}
	}
	if !splitDirections[*direction] {
		return usageError{"--split must be right, left, above, or below"}
	}
	resume, err := adapters.ResumeArgv(*agent, *id)
	if err != nil {
		return usageError{err.Error()}
	}

	bin := rexBinary()
	argv := append([]string{bin, "split", "-s", *sessionID, "-b", *block,
		"--split", *direction, "--cwd", filepath.Clean(*cwd), "--"}, resume...)
	if *dryRun {
		quoted := make([]string, len(argv))
		for i, a := range argv {
			quoted[i] = strconv.Quote(a)
		}
		_, err := fmt.Fprintln(stdout, strings.Join(quoted, " "))
		return err
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(errb.String()); msg != "" {
			return fmt.Errorf("rex split: %s", msg)
		}
		return fmt.Errorf("rex split: %v", err)
	}
	return nil
}
