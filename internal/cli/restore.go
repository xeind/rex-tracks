package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/xeind/rex-tracks/internal/restore"
)

// errNothingToResume makes the program exit with 1 and print nothing: the
// pane resumes nothing.
var errNothingToResume = errors.New("nothing to resume")

// noArgs parses a command that takes no flags and no arguments.
func noArgs(name string, args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return err
		}
		return usageError{err.Error()}
	}
	if fs.NArg() > 0 {
		return usageError{fmt.Sprintf("unexpected argument %q", fs.Arg(0))}
	}
	return nil
}

func openState() (restore.State, error) {
	dir, err := restore.StateDir()
	return restore.State{Dir: dir}, err
}

func newScanner() (restore.Scanner, error) {
	state, err := openState()
	if err != nil {
		return restore.Scanner{}, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return restore.Scanner{}, err
	}
	return restore.Scanner{
		Rex: restore.CLI{Bin: rexBinary()}, State: state, Home: home,
		Probes: restore.SystemProbes(), Now: time.Now,
		Reporter: restore.SystemReporter(),
	}, nil
}

// scan records what runs in every pane of the running Rex server, so that
// command can reopen it after a restart.
func scan(args []string, stderr io.Writer) error {
	if err := noArgs("scan", args, stderr); err != nil {
		return err
	}
	scanner, err := newScanner()
	if err != nil {
		return err
	}
	return scanner.Scan()
}

// watch scans at the start, after each Rex event that can change what runs
// in a pane, and every 5 minutes, until SIGINT or SIGTERM. It waits and
// reconnects when the server is down, so it never exits on its own.
func watch(args []string, stderr io.Writer) error {
	if err := noArgs("watch", args, stderr); err != nil {
		return err
	}
	scanner, err := newScanner()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	restore.Watcher{
		Open: restore.CLI{Bin: rexBinary()}.Events, Scan: scanner.Scan,
		Clock: restore.SystemClock{}, Log: stderr,
	}.Run(ctx)
	return nil
}

// command prints the command that reopens the agent of the pane in
// REX_BLOCK, one argument per line. It exits with 1 when the pane resumes
// nothing.
func command(args []string, stdout, stderr io.Writer) error {
	if err := noArgs("command", args, stderr); err != nil {
		return err
	}
	block, err := restore.BlockName(os.Getenv("REX_BLOCK"))
	if err != nil {
		return errNothingToResume
	}
	state, err := openState()
	if err != nil {
		return err
	}
	argv, err := state.Command(block, restore.CLI{Bin: rexBinary()}.Started)
	if errors.Is(err, restore.ErrNoRecord) {
		return errNothingToResume
	}
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, strings.Join(argv, "\n"))
	return err
}

// record saves the command of the pane in REX_BLOCK, for an agent that
// cannot be seen from outside: OpenCode runs one server for every pane, so
// its plugin reports.
func record(args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("record", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pid := fs.Int("pid", 0, "pid of the agent")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return err
		}
		return usageError{err.Error()}
	}
	if *pid < 1 || fs.NArg() == 0 {
		return usageError{"record needs --pid PID -- COMMAND..."}
	}
	block, err := restore.BlockName(os.Getenv("REX_BLOCK"))
	if err != nil {
		return errNothingToResume
	}
	state, err := openState()
	if err != nil {
		return err
	}
	return state.WriteRecord(block, fs.Args())
}

// status prints the recorded panes.
func status(args []string, stdout, stderr io.Writer) error {
	if err := noArgs("status", args, stderr); err != nil {
		return err
	}
	state, err := openState()
	if err != nil {
		return err
	}
	lines, err := state.Status()
	for _, line := range lines {
		fmt.Fprintln(stdout, line)
	}
	return err
}
