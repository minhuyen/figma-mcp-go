#!/usr/bin/env node
'use strict';

const { spawn } = require('node:child_process');
const { existsSync } = require('node:fs');
const path = require('node:path');

const binaryName = process.platform === 'win32' ? 'figma-mcp-go.exe' : 'figma-mcp-go';
const binaryPath = path.join(__dirname, binaryName);

if (!existsSync(binaryPath)) {
  process.stderr.write(
    '[figma-mcp-go] Binary not found. Try reinstalling: npm install @uyen.do/figma-mcp-go\n'
  );
  process.exit(1);
}

// Async spawn, not spawnSync: spawnSync blocks the event loop, so this wrapper
// could not forward a signal, and when the MCP client killed it the server was
// left running as an orphan, still holding port 1994. stdin is inherited, so the
// server sees EOF itself when the client closes the pipe.
const child = spawn(binaryPath, process.argv.slice(2), { stdio: 'inherit' });

const forwarded = ['SIGINT', 'SIGTERM', 'SIGHUP'];
for (const signal of forwarded) {
  process.on(signal, () => {
    child.kill(signal);
  });
}

child.on('error', (err) => {
  process.stderr.write(`[figma-mcp-go] Failed to start the server: ${err.message}\n`);
  process.exit(1);
});

child.on('exit', (code, signal) => {
  if (signal) {
    // Die the way the server did, so the parent sees the same signal.
    for (const s of forwarded) process.removeAllListeners(s);
    process.kill(process.pid, signal);
    return;
  }
  process.exit(code ?? 1);
});
