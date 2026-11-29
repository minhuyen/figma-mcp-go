package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// freePort asks the OS for an unused port. A real server is often running on
// 1994, so tests never bind it.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func waitForPing(t *testing.T, port int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/ping", port))
		if err == nil {
			resp.Body.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("leader never answered /ping on port %d", port)
}

func assertPortReleased(t *testing.T, port int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			ln.Close()
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("port %d still held after run returned: %v", port, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// startRun runs the server on a free port with a stdin pipe the test controls.
func startRun(t *testing.T, ctx context.Context) (port int, stdin *io.PipeWriter, done <-chan error) {
	t.Helper()
	port = freePort(t)
	pr, pw := io.Pipe()
	// The pipe is not closed on cleanup: after a cancelled run, mcp-go's stdio
	// reader panics (send on closed channel) if its pending read later sees EOF.
	// The process exits right after run returns, so that never happens outside tests.
	ch := make(chan error, 1)
	go func() { ch <- run(ctx, port, testToken, pr, io.Discard) }()
	waitForPing(t, port)
	return port, pw, ch
}

func waitDone(t *testing.T, done <-chan error, what string) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(3 * time.Second):
		t.Fatalf("run did not return within 3s of %s", what)
		return nil
	}
}

func TestRunExitsAndReleasesPortWhenStdinCloses(t *testing.T) {
	port, stdin, done := startRun(t, context.Background())

	stdin.Close() // the MCP client went away

	if err := waitDone(t, done, "stdin EOF"); err != nil {
		t.Fatalf("run returned %v, want nil on stdin EOF", err)
	}
	assertPortReleased(t, port)
}

func TestRunExitsAndReleasesPortWhenContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	port, _, done := startRun(t, ctx)

	cancel() // SIGTERM / SIGINT / SIGHUP

	if err := waitDone(t, done, "cancellation"); err != nil {
		t.Fatalf("run returned %v, want nil on shutdown signal", err)
	}
	assertPortReleased(t, port)
}
