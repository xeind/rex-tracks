package adapters

import "fmt"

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
	}
	return nil, fmt.Errorf("unknown agent %q; this build reads claude and pi", agent)
}

// claudeResumeArgv and piResumeArgv are the one place each agent's resume
// command is written. They take an ID that passed the validator.
func claudeResumeArgv(id string) []string { return []string{"claude", "--resume", id} }

func piResumeArgv(id string) []string { return []string{"pi", "--session", id} }
