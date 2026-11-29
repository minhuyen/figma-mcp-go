package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/mark3labs/mcp-go/server"

	"github.com/vkhanhqui/figma-mcp-go/internal"
)

// version is injected at build time:
// go build -ldflags "-X main.version=1.0.0" ./cmd/figma-mcp-go
var version = "dev"

var logger = log.New(os.Stderr, "", 0)

const port = 1994

func main() {
	tokenDir, err := internal.DefaultTokenDir()
	if err != nil {
		logger.Fatalf("config dir: %v", err)
	}
	token, err := internal.LoadOrCreateToken(tokenDir)
	if err != nil {
		logger.Fatalf("pairing token: %v", err)
	}

	// `figma-mcp-go token` prints the token to paste into the Figma plugin.
	if len(os.Args) > 1 && os.Args[1] == "token" {
		fmt.Println(token)
		logger.Printf("from %s (fingerprint %s; the server log shows the fingerprint it uses)", internal.TokenPath(tokenDir), internal.TokenFingerprint(token))
		return
	}

	// SIGHUP too: it is what a terminal or a parent sends when it goes away.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	logger.Printf("Pairing token for the Figma plugin: run `figma-mcp-go token` (file %s, fingerprint %s)", internal.TokenPath(tokenDir), internal.TokenFingerprint(token))

	if err := run(ctx, port, token, os.Stdin, os.Stdout); err != nil {
		logger.Fatalf("mcp serve: %v", err)
	}
	logger.Printf("Shutting down...")
}

// run starts the leader/follower node on port and serves MCP over stdin/stdout.
// It returns nil once stdin reaches EOF (the MCP client went away) or ctx is
// cancelled (a shutdown signal). The deferred stops release the port before the
// process exits, so a successor can take over as leader.
func run(ctx context.Context, port int, token string, stdin io.Reader, stdout io.Writer) error {
	node := internal.NewNode(port, token)
	election := internal.NewElection(port, node)

	if err := election.Start(ctx); err != nil {
		return fmt.Errorf("election start: %w", err)
	}
	defer node.Stop()
	defer election.Stop()

	logger.Printf("Starting figma-mcp-go %s (role: %s)", version, node.RoleName())

	s := server.NewMCPServer("figma-mcp-go", version)
	internal.RegisterTools(s, node)
	internal.RegisterPrompts(s)

	stdio := server.NewStdioServer(s)
	stdio.SetErrorLogger(log.New(os.Stderr, "", log.LstdFlags))
	if err := stdio.Listen(ctx, stdin, stdout); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}
