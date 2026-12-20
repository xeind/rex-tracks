package adapters

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/xeind/rex-tracks/internal/session"
)

// ListAll runs List of every adapter at the same time and returns their
// sessions, in the order of adapters. An adapter that fails, or does not
// answer within timeout, costs a line on warn and adds no rows; it never
// delays the others past timeout. An adapter that ignores its context
// keeps running in the background until it returns; the program is about
// to exit, so that is harmless.
func ListAll(adapters []Adapter, q session.Query, timeout time.Duration, warn io.Writer) []session.Session {
	type result struct {
		rows []session.Session
		err  error
	}
	errNoAnswer := fmt.Errorf("no answer within %v", timeout)
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// Each channel holds one result, so a late adapter never blocks on send.
	results := make([]chan result, len(adapters))
	for i, a := range adapters {
		results[i] = make(chan result, 1)
		go func() {
			rows, err := a.List(ctx, q)
			results[i] <- result{rows, err}
		}()
	}
	var out []session.Session
	for i, a := range adapters {
		var r result
		select {
		case r = <-results[i]:
		case <-ctx.Done():
			// The deadline passed. Take a result that arrived at the same
			// moment, so a fast adapter is not lost to a slow one.
			select {
			case r = <-results[i]:
			default:
				r.err = errNoAnswer
			}
		}
		if errors.Is(r.err, context.DeadlineExceeded) {
			r.err = errNoAnswer
		}
		if r.err != nil {
			fmt.Fprintf(warn, "rex-tracks: %s: %v\n", a.Name(), r.err)
			continue
		}
		out = append(out, r.rows...)
	}
	return out
}
