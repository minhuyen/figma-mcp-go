package internal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

var leaderLogger = log.New(os.Stderr, "[leader] ", 0)

// Leader owns the WebSocket bridge to the Figma plugin and exposes
// HTTP endpoints for health checks and follower RPC proxying.
//
// Endpoints:
//   /ws   — WebSocket upgrade for the Figma plugin
//   /ping — Health check (GET)
//   /rpc  — JSON RPC for follower tool calls (POST)
type Leader struct {
	port    int
	bridge  *Bridge
	server  *http.Server
	version string
	token   string
}

// NewLeader creates a Leader. Call Start() to bind the port.
func NewLeader(port int, version, token string) *Leader {
	return &Leader{
		token:   token,
		port:    port,
		bridge:  NewBridge(),
		version: version,
	}
}

// GetBridge returns the underlying Bridge so Node can use it directly.
func (l *Leader) GetBridge() *Bridge {
	return l.bridge
}

// Start binds the port and begins serving. Returns an error immediately
// if the port is already in use (EADDRINUSE → caller detects another leader).
func (l *Leader) Start() error {
	// Loopback only: the plugin and followers run on this machine, and the
	// endpoints have no authentication, so other hosts must not reach them.
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", l.port))
	if err != nil {
		return err // includes EADDRINUSE
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/ping", l.handlePing)
	mux.HandleFunc("/rpc", l.handleRPC)
	mux.HandleFunc("/ws", l.handleWS)

	l.server = &http.Server{Handler: mux}

	go func() {
		if err := l.server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			leaderLogger.Printf("serve error: %v", err)
		}
	}()

	leaderLogger.Printf("listening on :%d", l.port)
	return nil
}

// Stop shuts down the HTTP server and closes the bridge.
func (l *Leader) Stop() {
	if l.server != nil {
		// Bounded: an in-flight /rpc call can wait up to 30s for the plugin, and
		// the port must be released promptly when the MCP client goes away.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := l.server.Shutdown(ctx); err != nil {
			l.server.Close()
		}
		l.server = nil
	}
	l.bridge.Close()
}

// handlePing responds to health checks from followers.
func (l *Leader) handlePing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"version": l.version,
	})
}

// handleWS upgrades the connection to WebSocket for the Figma plugin.
// The plugin passes the pairing token as a query parameter, since browser
// WebSockets cannot set headers. A client without it is closed before it can
// replace the plugin's connection.
func (l *Leader) handleWS(w http.ResponseWriter, r *http.Request) {
	if !tokenMatches(r.URL.Query().Get("token"), l.token) {
		l.bridge.Reject(w, r)
		return
	}
	l.bridge.HandleUpgrade(w, r)
}

// handleRPC handles JSON RPC calls from follower processes.
func (l *Leader) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Browsers send text/plain and form POSTs cross-site without a CORS
	// preflight. Requiring JSON forces a preflight, which this server never
	// approves, so web pages cannot trigger tools through /rpc.
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		l.sendJSON(w, http.StatusUnsupportedMediaType, RPCResponse{Error: "Content-Type must be application/json"})
		return
	}
	if tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); !ok || !tokenMatches(tok, l.token) {
		l.sendJSON(w, http.StatusUnauthorized, RPCResponse{Error: "invalid pairing token"})
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		l.sendJSON(w, http.StatusBadRequest, RPCResponse{Error: "failed to read body"})
		return
	}

	var req RPCRequest
	if err := json.Unmarshal(body, &req); err != nil {
		l.sendJSON(w, http.StatusBadRequest, RPCResponse{Error: "invalid JSON"})
		return
	}

	leaderLogger.Printf("rpc %s nodeIDs=%v from %s", req.Tool, req.NodeIDs, r.RemoteAddr)

	if validationErr := ValidateRPC(req.Tool, req.NodeIDs, req.Params); validationErr != "" {
		leaderLogger.Printf("rpc %s validation error: %s", req.Tool, validationErr)
		l.sendJSON(w, http.StatusBadRequest, RPCResponse{Error: validationErr})
		return
	}

	resp, err := l.bridge.Send(r.Context(), req.Tool, req.NodeIDs, req.Params)
	if err != nil {
		leaderLogger.Printf("rpc %s bridge error: %v", req.Tool, err)
		l.sendJSON(w, http.StatusOK, RPCResponse{Error: err.Error()})
		return
	}

	if resp.Error != "" {
		leaderLogger.Printf("rpc %s plugin error: %s", req.Tool, resp.Error)
		l.sendJSON(w, http.StatusOK, RPCResponse{Error: resp.Error})
		return
	}

	l.sendJSON(w, http.StatusOK, RPCResponse{Data: resp.Data})
}

func (l *Leader) sendJSON(w http.ResponseWriter, status int, body RPCResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
