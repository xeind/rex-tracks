package restore

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// shortLimit makes outside commands and terminal writes give up quickly.
func shortLimit(t *testing.T) {
	old := outsideLimit
	outsideLimit = 200 * time.Millisecond
	t.Cleanup(func() { outsideLimit = old })
}

// returnsSoon fails the test when fn is still running after 5 s.
func returnsSoon(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { fn(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not return", what)
	}
}

func TestCLIGivesUpOnARexThatNeverAnswers(t *testing.T) {
	shortLimit(t)
	bin := filepath.Join(t.TempDir(), "rex")
	// The child keeps the output open after the script is killed.
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 8\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	returnsSoon(t, "Sessions", func() {
		if _, err := (CLI{Bin: bin}).Sessions(); err == nil || !strings.Contains(err.Error(), "no answer within") {
			t.Errorf("err = %v, want the time limit", err)
		}
	})
}

// openTerminal returns the name and the open device of a terminal whose
// output nobody reads.
func openTerminal(t *testing.T) (name string, device *os.File) {
	t.Helper()
	control, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skip("no terminal available: ", err)
	}
	t.Cleanup(func() { control.Close() })
	var path [128]byte
	for _, request := range []uintptr{syscall.TIOCPTYGRANT, syscall.TIOCPTYUNLK, syscall.TIOCPTYGNAME} {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, control.Fd(), request, uintptr(unsafe.Pointer(&path[0]))); errno != 0 {
			t.Fatal(errno)
		}
	}
	full := string(path[:bytes.IndexByte(path[:], 0)])
	// The agent holds its terminal open while a report is written.
	device, err = os.OpenFile(full, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { device.Close() })
	return strings.TrimPrefix(full, "/dev/"), device
}

func TestWriteTTYGivesUpOnATerminalNobodyReads(t *testing.T) {
	shortLimit(t)
	name, _ := openTerminal(t)
	if err := writeTTY(name, "report"); err != nil {
		t.Fatalf("write to an idle terminal: %v", err)
	}
	returnsSoon(t, "writeTTY", func() {
		if err := writeTTY(name, strings.Repeat("x", 1<<20)); err == nil {
			t.Error("a write to a full terminal succeeded")
		}
	})
}
