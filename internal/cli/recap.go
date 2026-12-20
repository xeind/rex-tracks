package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/xeind/rex-tracks/internal/adapters"
)

// recap prints what one session set out to do and where it stopped: its
// goal, last prompt, last reply, and git branch, read from its file.
// The agent does not start.
func recap(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("recap", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cwd := fs.String("cwd", "", "absolute folder the session ran in")
	agent := fs.String("agent", "", "agent of the session: claude or pi (the others have no recap yet)")
	id := fs.String("id", "", "ID of the session")
	home := fs.String("home", "", "home folder that holds .claude and .pi; for tests")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return err
		}
		return usageError{err.Error()}
	}
	if fs.NArg() > 0 {
		return usageError{fmt.Sprintf("unexpected argument %q", fs.Arg(0))}
	}
	if *agent == "" || *id == "" {
		return usageError{"recap needs --agent and --id"}
	}
	// The same check open makes: one known agent, and an ID of its shape.
	if _, err := adapters.ResumeArgv(*agent, *id); err != nil {
		return usageError{err.Error()}
	}
	if !adapters.HasRecap(*agent) {
		return usageError{"recap is not available for " + *agent + " sessions"}
	}
	folder, err := folderPath(*cwd)
	if err != nil {
		return usageError{"recap needs --cwd with an absolute folder"}
	}
	system := *home == ""
	if system {
		if *home, err = os.UserHomeDir(); err != nil {
			return err
		}
	}
	selected, err := selectAdapters(*agent, *home, system)
	if err != nil {
		return err
	}
	r, err := selected[0].Recap(folder, *id)
	if err != nil {
		return err
	}

	head := *agent + " session"
	if r.Branch != "" {
		head += " on branch " + r.Branch
	}
	fmt.Fprintln(stdout, head)
	section(stdout, "Goal", r.Goal)
	if r.LastPrompt != r.Goal {
		section(stdout, "Last prompt", r.LastPrompt)
	}
	section(stdout, "Last reply", r.LastReply)
	fmt.Fprintln(stdout, "\nReopen it with Tracks: Resume a Session.")
	return nil
}

// section prints a heading and text under it, each line indented by two
// spaces.
func section(w io.Writer, heading, text string) {
	if text == "" {
		text = "(none found)"
	}
	fmt.Fprintf(w, "\n%s\n  %s\n", heading, strings.ReplaceAll(text, "\n", "\n  "))
}
