package internal

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestRPCRequiresToken(t *testing.T) {
	l := NewLeader(0, "test", testToken)
	cases := []struct {
		name   string
		auth   string
		status int
	}{
		{"no header", "", http.StatusUnauthorized},
		{"wrong token", "Bearer nope", http.StatusUnauthorized},
		{"token without scheme", testToken, http.StatusUnauthorized},
		{"right token", "Bearer " + testToken, http.StatusOK},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodPost, "/rpc", strings.NewReader(`{"tool":"get_metadata"}`))
		req.Header.Set("Content-Type", "application/json")
		if c.auth != "" {
			req.Header.Set("Authorization", c.auth)
		}
		rec := httptest.NewRecorder()
		l.handleRPC(rec, req)
		if rec.Code != c.status {
			t.Errorf("%s: status %d, want %d (body %s)", c.name, rec.Code, c.status, rec.Body)
		}
		// Past auth, the request reaches the bridge, which has no plugin here.
		if c.status == http.StatusOK && !strings.Contains(rec.Body.String(), "plugin not connected") {
			t.Errorf("%s: request did not reach the bridge: %s", c.name, rec.Body)
		}
	}
}

func TestEmptyServerTokenAuthorizesNothing(t *testing.T) {
	l := NewLeader(0, "test", "")
	req := httptest.NewRequest(http.MethodPost, "/rpc", strings.NewReader(`{"tool":"get_metadata"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer ")
	rec := httptest.NewRecorder()
	l.handleRPC(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", rec.Code)
	}
}

func startLeader(t *testing.T) (*Leader, int) {
	t.Helper()
	port := freePort(t)
	l := NewLeader(port, "test", testToken)
	if err := l.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Stop)
	return l, port
}

func dialWS(t *testing.T, port int, query string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, fmt.Sprintf("ws://127.0.0.1:%d/ws%s", port, query), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	return c
}

// expectClosedUnauthorized reads until the server closes the socket and checks the code.
func expectClosedUnauthorized(t *testing.T, c *websocket.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _, err := c.Read(ctx)
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != StatusUnauthorized {
		t.Fatalf("want close code %d, got %v", StatusUnauthorized, err)
	}
}

// fakePlugin answers every request on c with {data: "ok-<type>"}.
func fakePlugin(c *websocket.Conn) {
	ctx := context.Background()
	for {
		var req BridgeRequest
		if err := wsjson.Read(ctx, c, &req); err != nil {
			return
		}
		_ = wsjson.Write(ctx, c, BridgeResponse{Type: req.Type, RequestID: req.RequestID, Data: "ok-" + req.Type})
	}
}

func waitConnected(t *testing.T, l *Leader) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if l.bridge.IsConnected() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("plugin connection was never registered")
}

func TestWSWithoutValidTokenIsClosedAndDoesNotReplacePlugin(t *testing.T) {
	l, port := startLeader(t)

	plugin := dialWS(t, port, "?token="+testToken)
	defer plugin.CloseNow()
	go fakePlugin(plugin)
	waitConnected(t, l)

	for _, q := range []string{"", "?token=", "?token=wrong"} {
		intruder := dialWS(t, port, q)
		expectClosedUnauthorized(t, intruder)
		intruder.CloseNow()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	resp, err := l.bridge.Send(ctx, "get_metadata", nil, nil)
	if err != nil {
		t.Fatalf("send after intruders: %v", err)
	}
	if resp.Data != "ok-get_metadata" {
		t.Fatalf("request did not reach the real plugin: %+v", resp)
	}
}

func TestWSWithValidTokenConnects(t *testing.T) {
	l, port := startLeader(t)
	c := dialWS(t, port, "?token="+testToken)
	defer c.CloseNow()
	go fakePlugin(c)
	waitConnected(t, l)
}
