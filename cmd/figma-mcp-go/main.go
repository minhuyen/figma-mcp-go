package main

import (
	"context"
	"fmt"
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	node := internal.NewNode(port, token)
	election := internal.NewElection(port, node)

	if err := election.Start(ctx); err != nil {
		logger.Fatalf("election start: %v", err)
	}

	logger.Printf("Starting figma-mcp-go %s (role: %s)", version, node.RoleName())
	logger.Printf("Pairing token for the Figma plugin: run `figma-mcp-go token` (file %s, fingerprint %s)", internal.TokenPath(tokenDir), internal.TokenFingerprint(token))

	s := server.NewMCPServer("figma-mcp-go", version)
	internal.RegisterTools(s, node)
	internal.RegisterPrompts(s)

	go func() {
		<-ctx.Done()
		logger.Printf("Shutting down...")
		election.Stop()
		node.Stop()
	}()

	if err := server.ServeStdio(s); err != nil {
		logger.Fatalf("mcp serve: %v", err)
	}
}
