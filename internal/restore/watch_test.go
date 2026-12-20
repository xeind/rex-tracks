package restore

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClock is a clock that moves only when a test calls Advance.
type fakeClock struct {
	mu        sync.Mutex
	now       time.Time
	timers    []*fakeTimer
	durations []time.Duration // the duration of every timer made, in order
}

type fakeTimer struct {
	clock    *fakeClock
	deadline time.Time
	ch       chan time.Time
	done     bool
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) NewTimer(d time.Duration) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{clock: c, deadline: c.now.Add(d), ch: make(chan time.Time, 1)}
	c.durations = append(c.durations, d)
	c.timers = append(c.timers, t)
	if d <= 0 {
		t.fire(c.now)
	}
	return t
}

func (t *fakeTimer) C() <-chan time.Time { return t.ch }

func (t *fakeTimer) Stop() {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	t.done = true
}

func (t *fakeTimer) fire(now time.Time) {
	t.done = true
	t.ch <- now
}

// Advance moves the clock and fires the timers that fall due.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	for _, t := range c.timers {
		if !t.done && !t.deadline.After(c.now) {
			t.fire(c.now)
		}
	}
}

func (c *fakeClock) made() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.durations)
}

func (c *fakeClock) madeDurations() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Duration(nil), c.durations...)
}

// eventually waits for cond, which a goroutine of the watcher makes true.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 2000; i++ {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// fakeSource hands out the streams a test queues, and fails each Open when
// none is left.
type fakeSource struct {
	mu      sync.Mutex
	queue   []queued
	opens   int
	writers []*io.PipeWriter
}

type queued struct {
	err error
}

// failOpen queues an Open that fails.
func (s *fakeSource) failOpen() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue = append(s.queue, queued{err: errors.New("server down")})
}

// allowOpen queues an Open that succeeds.
func (s *fakeSource) allowOpen() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue = append(s.queue, queued{})
}

func (s *fakeSource) open(ctx context.Context) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opens++
	if len(s.queue) == 0 {
		return nil, errors.New("server down")
	}
	q := s.queue[0]
	s.queue = s.queue[1:]
	if q.err != nil {
		return nil, q.err
	}
	r, w := io.Pipe()
	s.writers = append(s.writers, w)
	return r, nil
}

func (s *fakeSource) openCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.opens
}

// stream returns the writer of the n-th stream opened, once it exists.
func (s *fakeSource) stream(t *testing.T, n int) *io.PipeWriter {
	t.Helper()
	eventually(t, "stream to open", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return len(s.writers) > n
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writers[n]
}

type syncBuffer struct {
	mu sync.Mutex
	sb strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sb.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.sb.String()
}

type watchRig struct {
	clock  *fakeClock
	source *fakeSource
	log    *syncBuffer
	scans  chan struct{}
	cancel context.CancelFunc
	done   chan struct{}
}

// startWatcher runs a Watcher on fakes and waits for its scan at the start.
// script queues the results of the first Opens: "ok" or "fail". Later
// Opens fail.
func startWatcher(t *testing.T, scanErr error, script ...string) *watchRig {
	t.Helper()
	r := &watchRig{
		clock: newFakeClock(), source: &fakeSource{}, log: &syncBuffer{},
		scans: make(chan struct{}, 100), done: make(chan struct{}),
	}
	for _, step := range script {
		if step == "ok" {
			r.source.allowOpen()
		} else {
			r.source.failOpen()
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	w := Watcher{
		Open:  r.source.open,
		Scan:  func() error { r.scans <- struct{}{}; return scanErr },
		Clock: r.clock, Log: r.log,
	}
	go func() { w.Run(ctx); close(r.done) }()
	t.Cleanup(func() {
		cancel()
		<-r.done
	})
	r.wantScan(t)
	return r
}

// backoffs returns the durations of the timers made so far, except the
// fallback timer's.
func (r *watchRig) backoffs() []time.Duration {
	var out []time.Duration
	for _, d := range r.clock.madeDurations() {
		if d != fallback {
			out = append(out, d)
		}
	}
	return out
}

func (r *watchRig) wantScan(t *testing.T) {
	t.Helper()
	select {
	case <-r.scans:
	case <-time.After(2 * time.Second):
		t.Fatal("no scan")
	}
}

func (r *watchRig) wantNoScan(t *testing.T, when string) {
	t.Helper()
	select {
	case <-r.scans:
		t.Fatalf("scan %s", when)
	default:
	}
}

// event writes one relevant event line to a stream. The watcher has read
// it when the call returns.
func event(t *testing.T, w *io.PipeWriter) {
	t.Helper()
	if _, err := io.WriteString(w, `{"type":"session_event","payload":{"session_id":"session:s","event":{"type":"block_closed","payload":{"block_id":"block:b"}}}}`+"\n"); err != nil {
		t.Fatal(err)
	}
}

func TestWatchScansAtStartThenEveryFiveMinutes(t *testing.T) {
	r := startWatcher(t, nil, "ok")
	eventually(t, "the fallback timer", func() bool { return r.clock.made() >= 1 })

	r.clock.Advance(fallback - time.Second)
	r.wantNoScan(t, "before the fallback time")
	r.clock.Advance(time.Second)
	r.wantScan(t)
	eventually(t, "the next fallback timer", func() bool { return r.clock.made() >= 2 })
	r.clock.Advance(fallback)
	r.wantScan(t)
}

func TestWatchDebouncesABurstToOneScan(t *testing.T) {
	r := startWatcher(t, nil, "ok")
	w := r.source.stream(t, 0)

	// An event every 500 ms: the quiet second never comes until the last.
	for i := 0; i < 4; i++ {
		event(t, w)
		eventually(t, "the debounce timer", func() bool { return r.clock.made() >= 2+i })
		r.clock.Advance(500 * time.Millisecond)
		r.wantNoScan(t, "during the burst")
	}
	r.clock.Advance(500 * time.Millisecond)
	r.wantScan(t)
	r.wantNoScan(t, "twice for one burst")
	eventually(t, "the scan line in the log", func() bool { return strings.Contains(r.log.String(), "scan (events)") })
}

func TestWatchScansWithinMaxWaitOfAnEndlessBurst(t *testing.T) {
	r := startWatcher(t, nil, "ok")
	w := r.source.stream(t, 0)

	// An event every 900 ms never lets the 1 s debounce end.
	for i := 0; i < 5; i++ {
		event(t, w)
		eventually(t, "the debounce timer", func() bool { return r.clock.made() >= 2+i })
		r.clock.Advance(900 * time.Millisecond)
		r.wantNoScan(t, "during the burst")
	}
	// 4.5 s into the burst: the timer lasts 0.5 s, not 1 s.
	event(t, w)
	eventually(t, "the last debounce timer", func() bool { return r.clock.made() >= 7 })
	r.clock.Advance(500 * time.Millisecond)
	r.wantScan(t)
}

func TestWatchLogsAFailedScanAndKeepsWatching(t *testing.T) {
	r := startWatcher(t, errors.New("disk full"), "ok")
	w := r.source.stream(t, 0)
	event(t, w)
	eventually(t, "the debounce timer", func() bool { return r.clock.made() >= 2 })
	r.clock.Advance(debounce)
	r.wantScan(t)
	eventually(t, "the log line", func() bool { return strings.Contains(r.log.String(), "scan (events) failed: disk full") })
}

func TestWatchReconnectsWithGrowingBackoffCappedAtThirtySeconds(t *testing.T) {
	r := startWatcher(t, nil)
	// Every Open fails. The fallback timer and the first backoff timer
	// start in either order, so the test reads the backoff waits only.
	want := []time.Duration{
		time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second,
		16 * time.Second, 30 * time.Second, 30 * time.Second,
	}
	for i, d := range want {
		eventually(t, "a backoff timer", func() bool { return len(r.backoffs()) > i })
		if got := r.backoffs()[i]; got != d {
			t.Fatalf("wait %d = %s, want %s", i, got, d)
		}
		r.clock.Advance(d)
	}
	eventually(t, "the last open", func() bool { return r.source.openCount() >= len(want)+1 })
}

func TestWatchReconnectScansAndResetsBackoffAfterAStreamWithEvents(t *testing.T) {
	// Open 1 fails: wait 1 s. Open 2 gives a stream that sends a line and
	// ends: the wait starts again at 1 s, not 2 s.
	r := startWatcher(t, nil, "fail", "ok")
	eventually(t, "the first backoff timer", func() bool { return len(r.backoffs()) >= 1 })
	r.clock.Advance(time.Second)
	w := r.source.stream(t, 0)

	// The reconnect asks for a scan at once.
	eventually(t, "the debounce timer of the reconnect", func() bool { return r.clock.made() >= 3 })
	r.clock.Advance(debounce)
	r.wantScan(t)
	eventually(t, "the fallback timer after the scan", func() bool { return r.clock.made() >= 4 })

	io.WriteString(w, "{\"type\":\"client_joined\"}\n")
	w.Close()
	eventually(t, "the second backoff timer", func() bool { return r.clock.made() >= 5 })
	durations := r.clock.madeDurations()
	if got := durations[len(durations)-1]; got != time.Second {
		t.Errorf("wait after a stream with events = %s, want 1s", got)
	}
}

func TestWatchDoesNotScanOnTheFirstConnection(t *testing.T) {
	r := startWatcher(t, nil, "ok")
	r.source.stream(t, 0)
	r.clock.Advance(10 * time.Second)
	r.wantNoScan(t, "after the first connection")
}

func TestWatchStopsWhenTheContextEnds(t *testing.T) {
	r := startWatcher(t, nil, "ok")
	r.source.stream(t, 0)
	r.cancel()
	select {
	case <-r.done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return")
	}
}

func TestEventFilter(t *testing.T) {
	block := func(name, id, payload string) string {
		return `{"type":"session_event","payload":{"session_id":"session:s","event":{"type":"block_event","payload":{"block_id":"` + id + `","creator_name":"com.superlogical.terminal","name":"` + name + `","payload":` + payload + `}}}}`
	}
	plain := func(kind, id string) string {
		return `{"type":"session_event","payload":{"session_id":"session:s","event":{"type":"` + kind + `","payload":{"block_id":"` + id + `"}}}}`
	}
	status := func(id, app string) string {
		return block("program_status_changed", id, `{"id":"","record":{"state":"working","app":"`+app+`"},"reason":"report"}`)
	}
	steps := []struct {
		name string
		line string
		want bool
	}{
		{"block created", plain("block_created", "block:a"), true},
		{"block closed", plain("block_closed", "block:a"), true},
		{"foreground changed", block("process_changed", "block:a", `{"generation":2,"foreground":null}`), true},
		{"child exited", block("child_exited", "block:a", `{"exit_code":0}`), true},
		{"resume changed", block("program_resume_changed", "block:a", `{}`), true},
		{"first status of a block", status("block:a", "pi"), true},
		{"same app again", status("block:a", "pi"), false},
		{"app changed", status("block:a", "claude"), true},
		{"other block, same app", status("block:b", "claude"), true},
		{"block closed forgets its app", plain("block_closed", "block:b"), true},
		{"status after the close", status("block:b", "claude"), true},
		{"resized", block("size_changed", "block:a", `{"columns":99}`), false},
		{"title changed", block("title_changed", "block:a", `{"title":"x"}`), false},
		{"client connected", `{"type":"session_event","payload":{"session_id":"session:s","event":{"type":"client_connected","payload":{"client_id":"c"}}}}`, false},
		{"view changed", `{"type":"session_event","payload":{"session_id":"session:s","event":{"type":"session_view_changed","payload":{"revision":1}}}}`, false},
		{"client joined", `{"type":"client_joined","payload":{"client":{"client_id":"c"}}}`, false},
		{"not JSON", `Error: interrupted`, false},
	}
	var f eventFilter
	for _, s := range steps {
		if got := f.wants([]byte(s.line)); got != s.want {
			t.Errorf("%s: wants = %v, want %v", s.name, got, s.want)
		}
	}
}
