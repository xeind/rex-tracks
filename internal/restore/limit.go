package restore

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// outsideLimit is the longest wait for another program or a terminal. A scan
// runs inside watch, so one that never returns would end every later scan.
var outsideLimit = 10 * time.Second

// output runs a program and returns what it printed. It stops the program
// after outsideLimit. The error holds what the program wrote to stderr.
func output(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), outsideLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	// A child that holds the output open must not outlast the limit.
	cmd.WaitDelay = 100 * time.Millisecond
	out, err := cmd.Output()
	if err != nil && ctx.Err() != nil {
		return out, fmt.Errorf("no answer within %v", outsideLimit)
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if text := strings.TrimSpace(string(exit.Stderr)); text != "" {
			return out, fmt.Errorf("%s: %w", text, err)
		}
	}
	return out, err
}
