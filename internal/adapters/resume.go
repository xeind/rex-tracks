package adapters

import (
	"fmt"
	"regexp"
)

// cursorID is the ID of a Cursor chat: a UUID in lower case, the name of
// the chat's folder. restore finds it from a running cursor-agent, and it
// goes into a command that Rex or a shell runs.
var cursorID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ResumeArgv returns the command that reopens the session id of agent. It
// checks id against the agent's validator again, so a caller that got the
// id from outside the program (the plugin, a command line) cannot put
// anything into the argv but an ID of the shape the agent's files have.
// Only this package names the agent's program and flags.
func ResumeArgv(agent, id string) ([]string, error) {
	switch agent {
	case "claude":
		if !claudeID.MatchString(id) {
			return nil, fmt.Errorf("%q is not a claude session ID", id)
		}
		return claudeResumeArgv(id), nil
	case "pi":
		if !piID.MatchString(id) {
			return nil, fmt.Errorf("%q is not a pi session ID", id)
		}
		return piResumeArgv(id), nil
	case "cursor":
		if !cursorID.MatchString(id) {
			return nil, fmt.Errorf("%q is not a cursor chat ID", id)
		}
		return cursorResumeArgv(id), nil
	}
	return nil, fmt.Errorf("unknown agent %q; this build reads claude, pi and cursor", agent)
}

// claudeResumeArgv, piResumeArgv and cursorResumeArgv are the one place each agent's resume
// command is written. They take an ID that passed the validator.
func claudeResumeArgv(id string) []string { return []string{"claude", "--resume", id} }

func piResumeArgv(id string) []string { return []string{"pi", "--session", id} }

func cursorResumeArgv(id string) []string { return []string{"cursor-agent", "--resume", id} }
