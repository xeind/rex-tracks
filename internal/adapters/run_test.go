package adapters

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/xeind/rex-tracks/internal/session"
)

// fakeAdapter answers with rows and err after wait, or when block closes.
type fakeAdapter struct {
	name  string
	rows  []session.Session
	err   error
	wait  time.Duration
	block chan struct{}
}

func (f fakeAdapter) Name() string { return f.name }

func (f fakeAdapter) List(ctx context.Context, q session.Query) ([]session.Session, error) {
	if f.block != nil {
		<-f.block
	}
	time.Sleep(f.wait)
	return f.rows, f.err
}

func (fakeAdapter) Recap(cwd, id string) (Recap, error) { return Recap{}, nil }

func row(agent string) session.Session { return session.Session{ID: agent, Agent: agent} }

func TestListAllKeepsAdapterOrderAndRunsThemTogether(t *testing.T) {
	var warn bytes.Buffer
	start := time.Now()
	got := ListAll([]Adapter{
		fakeAdapter{name: "a", rows: []session.Session{row("a")}, wait: 300 * time.Millisecond},
		fakeAdapter{name: "b", rows: []session.Session{row("b")}, wait: 300 * time.Millisecond},
		fakeAdapter{name: "c", rows: []session.Session{row("c")}, wait: 300 * time.Millisecond},
	}, session.Query{Limit: 5}, 2*time.Second, &warn)
	if d := time.Since(start); d > 800*time.Millisecond {
		t.Errorf("three 300 ms adapters took %v; they did not run together", d)
	}
	if len(got) != 3 || got[0].ID != "a" || got[1].ID != "b" || got[2].ID != "c" {
		t.Errorf("rows = %+v", got)
	}
	if warn.Len() != 0 {
		t.Errorf("warnings = %q", warn.String())
	}
}

// A slow adapter loses its rows and costs one warning; the others answer,
// and the call returns when the deadline passes, not when the slow
// adapter ends.
func TestListAllDoesNotWaitForASlowAdapter(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	var warn bytes.Buffer
	start := time.Now()
	got := ListAll([]Adapter{
		fakeAdapter{name: "first", rows: []session.Session{row("first")}},
		fakeAdapter{name: "slow", rows: []session.Session{row("slow")}, block: release},
		fakeAdapter{name: "last", rows: []session.Session{row("last")}},
	}, session.Query{Limit: 5}, 200*time.Millisecond, &warn)
	if d := time.Since(start); d < 150*time.Millisecond || d > time.Second {
		t.Errorf("call took %v, want about the 200 ms deadline", d)
	}
	if len(got) != 2 || got[0].ID != "first" || got[1].ID != "last" {
		t.Errorf("rows = %+v, want first and last", got)
	}
	if w := warn.String(); !strings.Contains(w, "slow: no answer within 200ms") || strings.Count(w, "\n") != 1 {
		t.Errorf("warnings = %q, want one line for slow", w)
	}
}

func TestListAllReportsAFailingAdapterAndKeepsTheOthers(t *testing.T) {
	var warn bytes.Buffer
	got := ListAll([]Adapter{
		fakeAdapter{name: "broken", err: errors.New("cannot read the store")},
		fakeAdapter{name: "fine", rows: []session.Session{row("fine")}},
	}, session.Query{Limit: 5}, time.Second, &warn)
	if len(got) != 1 || got[0].ID != "fine" {
		t.Errorf("rows = %+v", got)
	}
	if want := "rex-tracks: broken: cannot read the store\n"; warn.String() != want {
		t.Errorf("warnings = %q, want %q", warn.String(), want)
	}
}

// An adapter whose command the deadline killed reports the time-out.
func TestListAllNamesTheDeadlineForAnAdapterItStopped(t *testing.T) {
	var warn bytes.Buffer
	ListAll([]Adapter{ctxAdapter{}}, session.Query{Limit: 5}, 100*time.Millisecond, &warn)
	if !strings.Contains(warn.String(), "ctx: no answer within 100ms") {
		t.Errorf("warnings = %q", warn.String())
	}
}

type ctxAdapter struct{ fakeAdapter }

func (ctxAdapter) Name() string { return "ctx" }

func (ctxAdapter) List(ctx context.Context, q session.Query) ([]session.Session, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
