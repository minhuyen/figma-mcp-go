package internal

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// nonLoopbackIPv4 returns an address of this machine that other hosts could reach.
func nonLoopbackIPv4(t *testing.T) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() && ipn.IP.To4() != nil {
			return ipn.IP.String()
		}
	}
	t.Skip("no non-loopback IPv4 address on this machine")
	return ""
}

func TestLeaderIsReachableOnlyFromLoopback(t *testing.T) {
	port := freePort(t)
	l := NewLeader(port, "test", testToken)
	if err := l.Start(); err != nil {
		t.Fatal(err)
	}
	defer l.Stop()

	if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second); err != nil {
		t.Fatalf("loopback dial failed: %v", err)
	} else {
		c.Close()
	}

	ip := nonLoopbackIPv4(t)
	if c, err := net.DialTimeout("tcp", fmt.Sprintf("%s:%d", ip, port), time.Second); err == nil {
		c.Close()
		t.Fatalf("leader accepted a connection on %s; it must listen on loopback only", ip)
	}
}

func TestRPCRequiresJSONContentType(t *testing.T) {
	l := NewLeader(0, "test", testToken)
	body := `{"tool":"get_metadata"}`
	cases := []struct {
		contentType string
		rejected    bool
	}{
		{"text/plain", true}, // a browser sends this cross-site without a CORS preflight
		{"", true},
		{"application/x-www-form-urlencoded", true},
		{"application/json", false},
		{"application/json; charset=utf-8", false},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodPost, "/rpc", strings.NewReader(body))
		if c.contentType != "" {
			req.Header.Set("Content-Type", c.contentType)
		}
		rec := httptest.NewRecorder()
		l.handleRPC(rec, req)
		got := rec.Code == http.StatusUnsupportedMediaType
		if got != c.rejected {
			t.Errorf("Content-Type %q: rejected=%v (status %d), want rejected=%v", c.contentType, got, rec.Code, c.rejected)
		}
	}
}

// Followers address the leader as "localhost", which may resolve to ::1 first;
// they must still reach a leader bound to 127.0.0.1, and their /rpc calls must
// pass the Content-Type check.
func TestFollowerReachesLoopbackLeaderViaLocalhost(t *testing.T) {
	port := freePort(t)
	l := NewLeader(port, "test", testToken)
	if err := l.Start(); err != nil {
		t.Fatal(err)
	}
	defer l.Stop()

	f := NewFollower(fmt.Sprintf("http://localhost:%d", port), testToken)
	ctx := context.Background()
	if !f.Ping(ctx) {
		t.Fatal("follower could not ping the leader via localhost")
	}
	resp, err := f.Send(ctx, "get_metadata", nil, nil)
	if err != nil {
		t.Fatalf("follower send: %v", err)
	}
	if resp.Error != "plugin not connected" {
		t.Fatalf("want the leader's bridge error, got %q", resp.Error)
	}
}
