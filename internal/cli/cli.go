// Package cli is the rex-tracks program: its subcommands and their flags.
// The main package at the module root only calls Main, so that go install
// of the module path builds the program while the code stays out of the
// root.
//
// rex-tracks lists the recent coding-agent sessions of a folder, newest
// first, as JSON. The Lua plugin runs it and shows the rows in a picker.
// Usage:
//
//	rex-tracks list --cwd DIR [--limit N] [--all] [--agents claude,pi,codex,agy,opencode]
//	rex-tracks open --session S --block B --cwd DIR --agent AGENT --id ID
//	    [--split right|left|above|below] [--recap] [--dry-run]
//	rex-tracks recap --cwd DIR --agent AGENT --id ID
//	rex-tracks scan
//	rex-tracks watch
//	rex-tracks command
//	rex-tracks record --pid PID -- COMMAND...
//	rex-tracks status
//	rex-tracks protocol
//	rex-tracks version
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
)

// protocol numbers the flags and replies the Lua plugin relies on. The
// plugin carries the number it needs and warns when the binary prints a
// lower one, or none. Raise it with every flag or reply field the plugin
// starts to use.
//
//	1  the list command: --cwd (a path or a file:// URL), --limit, --all,
//	   --agents; rows with id, agent, title, cwd, updated_unix,
//	   resume_argv
//	2  the open command, which reopens a session in a split
//	3  the recap command, and open --recap
//	4  list and open read codex, agy, and opencode
const protocol = 4

// usageError marks a mistake in the command line, which exits with 2.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

// version returns the version Go stamped into the binary: the git tag for
// a build from a tagged commit or go install module@tag, a pseudo-version
// for any other commit, and "(devel)" for a build outside a repository.
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "(devel)"
	}
	return info.Main.Version
}

// Main runs the subcommand named by os.Args and exits the process with 1
// on an error and 2 on a usage error.
func Main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	var err error
	switch args[0] {
	case "protocol":
		fmt.Fprintln(stdout, protocol)
	case "version":
		fmt.Fprintln(stdout, version())
	case "list":
		err = list(args[1:], stdout, stderr)
	case "open":
		err = open(args[1:], stdout, stderr)
	case "recap":
		err = recap(args[1:], stdout, stderr)
	case "scan":
		err = scan(args[1:], stderr)
	case "watch":
		err = watch(args[1:], stderr)
	case "command":
		err = command(args[1:], stdout, stderr)
	case "record":
		err = record(args[1:], stderr)
	case "status":
		err = status(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		usage(stdout)
	default:
		err = usageError{fmt.Sprintf("unknown command %q", args[0])}
	}
	var ue usageError
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errNothingToResume):
		return 1
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.As(err, &ue):
		fmt.Fprintf(stderr, "rex-tracks: %v\n", err)
		return 2
	default:
		fmt.Fprintf(stderr, "rex-tracks: %v\n", err)
		return 1
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `usage:
  rex-tracks list --cwd DIR [--limit N] [--all] [--agents claude,pi,codex,agy,opencode]
  rex-tracks open --session S --block B --cwd DIR --agent AGENT --id ID
                  [--split right|left|above|below] [--recap] [--dry-run]
  rex-tracks recap --cwd DIR --agent AGENT --id ID
  rex-tracks scan
  rex-tracks watch
  rex-tracks command
  rex-tracks record --pid PID -- COMMAND...
  rex-tracks status
  rex-tracks protocol
  rex-tracks version
`)
}
