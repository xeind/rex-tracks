package restore

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

// Timing of a Watcher.
const (
	// debounce is the quiet time after an event before the scan runs.
	debounce = time.Second
	// maxWait bounds the delay from the first event of a burst to its
	// scan. A working agent sends an event about every second, and
	// without the bound the debounce would never end.
	maxWait = 5 * time.Second
	// fallback is the longest time between scans.
	fallback = 5 * time.Minute
	// minBackoff and maxBackoff bound the wait before a reconnect.
	minBackoff = time.Second
	maxBackoff = 30 * time.Second
)

// Timer is a one-shot timer.
type Timer interface {
	C() <-chan time.Time
	Stop()
}

// Clock is the time source of a Watcher. Tests replace it.
type Clock interface {
	Now() time.Time
	NewTimer(d time.Duration) Timer
}

// SystemClock is the real clock.
type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

func (SystemClock) NewTimer(d time.Duration) Timer { return systemTimer{time.NewTimer(d)} }

type systemTimer struct{ *time.Timer }

func (t systemTimer) C() <-chan time.Time { return t.Timer.C }

func (t systemTimer) Stop() { t.Timer.Stop() }

// Source opens one stream of Rex events: one JSON object per line. Closing
// the stream ends it.
type Source func(ctx context.Context) (io.ReadCloser, error)

// Watcher keeps the restore records fresh. It scans once at the start, a
// moment after each Rex event that can change what runs in a pane, and
// every 5 minutes. When the event stream ends, it waits and reconnects.
type Watcher struct {
	Open  Source
	Scan  func() error
	Clock Clock
	// Log gets one line per scan and per stream change.
	Log io.Writer
}

// Run watches until ctx ends.
func (w Watcher) Run(ctx context.Context) {
	kick := make(chan struct{}, 1)
	go w.follow(ctx, kick)

	w.scan("start")
	fallbackTimer := w.Clock.NewTimer(fallback)
	var pending Timer // set from the first event of a burst to its scan
	var burstStart time.Time
	stop := func() {
		fallbackTimer.Stop()
		if pending != nil {
			pending.Stop()
		}
	}
	for {
		var pendingC <-chan time.Time
		if pending != nil {
			pendingC = pending.C()
		}
		select {
		case <-ctx.Done():
			stop()
			return
		case <-kick:
			now := w.Clock.Now()
			if pending == nil {
				burstStart = now
			} else {
				pending.Stop()
			}
			pending = w.Clock.NewTimer(min(debounce, burstStart.Add(maxWait).Sub(now)))
		case <-pendingC:
			pending = nil
			w.scan("events")
			fallbackTimer.Stop()
			fallbackTimer = w.Clock.NewTimer(fallback)
		case <-fallbackTimer.C():
			if pending != nil {
				pending.Stop()
				pending = nil
			}
			w.scan("timer")
			fallbackTimer = w.Clock.NewTimer(fallback)
		}
	}
}

func (w Watcher) scan(reason string) {
	if err := w.Scan(); err != nil {
		w.logf("scan (%s) failed: %v", reason, err)
		return
	}
	w.logf("scan (%s)", reason)
}

func (w Watcher) logf(format string, args ...any) {
	fmt.Fprintf(w.Log, "%s %s\n", w.Clock.Now().Format(time.RFC3339), fmt.Sprintf(format, args...))
}

// follow reads event streams, one after another, and sends on kick for
// each event that can change what runs in a pane. After a stream ends or
// fails to open, it waits 1 s, then 2 s, doubling up to 30 s, and opens
// the next one. A stream that delivered an event resets the wait.
func (w Watcher) follow(ctx context.Context, kick chan<- struct{}) {
	send := func() {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
	filter := eventFilter{}
	backoff := minBackoff
	for attempt := 0; ctx.Err() == nil; attempt++ {
		got, err := w.read(ctx, &filter, send, attempt > 0)
		if ctx.Err() != nil {
			return
		}
		if got {
			backoff = minBackoff
		}
		if err == nil {
			err = errors.New("stream ended")
		}
		w.logf("events: %v; retry in %s", err, backoff)
		timer := w.Clock.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C():
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

// read follows one stream to its end and reports whether it delivered any
// event. After a reconnect it asks for a scan at once, because the server
// may be new.
func (w Watcher) read(ctx context.Context, filter *eventFilter, send func(), reconnect bool) (got bool, err error) {
	stream, err := w.Open(ctx)
	if err != nil {
		return false, err
	}
	defer func() {
		if cerr := stream.Close(); err == nil {
			err = cerr
		}
	}()
	if reconnect {
		w.logf("events: connected")
		send()
	}
	in := bufio.NewReader(stream)
	for {
		line, err := in.ReadBytes('\n')
		if len(line) > 0 {
			got = true
			if filter.wants(line) {
				send()
			}
		}
		if err == io.EOF {
			return got, nil
		}
		if err != nil {
			return got, err
		}
	}
}

// eventLine is the part of a line of `rex events --all --json` that the
// filter reads.
type eventLine struct {
	Type    string `json:"type"`
	Payload struct {
		Event struct {
			Type    string `json:"type"`
			Payload struct {
				BlockID string `json:"block_id"`
				Name    string `json:"name"`
				Payload struct {
					Record struct {
						App string `json:"app"`
					} `json:"record"`
				} `json:"payload"`
			} `json:"payload"`
		} `json:"event"`
	} `json:"payload"`
}

// eventFilter picks the events after which a pane may run something else.
// Measured on a live server: a block is created or closed (`block_created`,
// `block_closed`), its foreground process changes (`block_event` named
// `process_changed`), its child exits (`child_exited`), an agent reports a
// resume command (`program_resume_changed`), or an agent app appears in
// it (`program_status_changed` with another `app`). The other 95% are
// client joins, resizes, titles, and status updates of the same app.
type eventFilter struct {
	// apps holds the app of each block's last program status.
	apps map[string]string
}

func (f *eventFilter) wants(line []byte) bool {
	var e eventLine
	if json.Unmarshal(line, &e) != nil || e.Type != "session_event" {
		return false
	}
	inner := e.Payload.Event
	switch inner.Type {
	case "block_created":
		return true
	case "block_closed":
		delete(f.apps, inner.Payload.BlockID)
		return true
	case "block_event":
	default:
		return false
	}
	switch inner.Payload.Name {
	case "process_changed", "child_exited", "program_resume_changed":
		return true
	case "program_status_changed":
		app := inner.Payload.Payload.Record.App
		if f.apps == nil {
			f.apps = map[string]string{}
		}
		changed := f.apps[inner.Payload.BlockID] != app
		f.apps[inner.Payload.BlockID] = app
		return changed
	}
	return false
}

// Events follows the server's event stream. It does not start a server.
func (c CLI) Events(ctx context.Context) (io.ReadCloser, error) {
	cmd := exec.CommandContext(ctx, c.Bin, "--autostart=false", "events", "--all", "--json")
	var errs bytes.Buffer
	cmd.Stderr = &errs
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &eventStream{ReadCloser: out, cmd: cmd, errs: &errs}, nil
}

// eventStream is the output of a running `rex events`. Close waits for the
// process, and reports its failure with what it wrote to stderr.
type eventStream struct {
	io.ReadCloser
	cmd  *exec.Cmd
	errs *bytes.Buffer
}

func (s *eventStream) Close() error {
	s.cmd.Process.Kill()
	if err := s.cmd.Wait(); err != nil {
		if msg := strings.TrimSpace(s.errs.String()); msg != "" {
			return fmt.Errorf("%s: %w", msg, err)
		}
		return err
	}
	return nil
}
