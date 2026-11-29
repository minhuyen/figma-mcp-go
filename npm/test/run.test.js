'use strict';

// Run with: node --test npm/test/run.test.js
// bin/run.js is copied next to a fake "figma-mcp-go" binary (a node script that
// behaves like the Go server: exits on stdin EOF or SIGTERM/SIGHUP) so the
// wrapper's process handling can be tested without the real binary.
const test = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { spawn } = require('node:child_process');

const skip = process.platform === 'win32' && 'POSIX signals and shebang scripts';

function setup(fakeSource) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'fmg-run-test-'));
  fs.copyFileSync(path.join(__dirname, '..', 'bin', 'run.js'), path.join(dir, 'run.js'));
  const bin = path.join(dir, 'figma-mcp-go');
  fs.writeFileSync(bin, `#!/usr/bin/env node\n${fakeSource}`);
  fs.chmodSync(bin, 0o755);
  const pidFile = path.join(dir, 'child.pid');
  return { dir, pidFile, runJs: path.join(dir, 'run.js') };
}

// Fake server: records its pid, then runs until stdin closes or it is told to stop.
const SERVER = (pidFile) => `
require('node:fs').writeFileSync(${JSON.stringify(pidFile)}, String(process.pid));
process.on('SIGTERM', () => process.exit(0));
process.on('SIGHUP', () => process.exit(0));
process.stdin.resume();
process.stdin.on('end', () => process.exit(0));
setInterval(() => {}, 1000);
`;

async function until(fn, what, ms = 4000) {
  const deadline = Date.now() + ms;
  while (Date.now() < deadline) {
    const v = fn();
    if (v) return v;
    await new Promise((r) => setTimeout(r, 25));
  }
  assert.fail(`timed out waiting for ${what}`);
}

const alive = (pid) => {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
};

async function start(fakeSource) {
  const s = setup('');
  fs.writeFileSync(path.join(s.dir, 'figma-mcp-go'), `#!/usr/bin/env node\n${fakeSource(s.pidFile)}`);
  const wrapper = spawn(process.execPath, [s.runJs], { stdio: ['pipe', 'ignore', 'ignore'] });
  const exited = new Promise((resolve) => wrapper.on('exit', (code, signal) => resolve({ code, signal })));
  const childPid = Number(await until(() => fs.existsSync(s.pidFile) && fs.readFileSync(s.pidFile, 'utf8'), 'child to start'));
  return { wrapper, exited, childPid };
}

test('the server exits and so does the wrapper when stdin closes', { skip }, async () => {
  const { wrapper, exited, childPid } = await start(SERVER);
  wrapper.stdin.end();
  const r = await Promise.race([exited, new Promise((res) => setTimeout(() => res('timeout'), 4000))]);
  assert.notStrictEqual(r, 'timeout', 'wrapper still running 4s after stdin closed');
  assert.strictEqual(r.code, 0);
  await until(() => !alive(childPid), 'child to exit');
});

for (const signal of ['SIGTERM', 'SIGINT', 'SIGHUP']) {
  test(`${signal} to the wrapper reaches the server and does not orphan it`, { skip }, async () => {
    // A server that only stops on a signal, as when stdin is held open elsewhere.
    const { wrapper, exited, childPid } = await start((pidFile) => `
require('node:fs').writeFileSync(${JSON.stringify(pidFile)}, String(process.pid));
for (const s of ['SIGTERM', 'SIGINT', 'SIGHUP']) process.on(s, () => process.exit(0));
process.stdin.resume();
setInterval(() => {}, 1000);
`);
    wrapper.kill(signal);
    const r = await Promise.race([exited, new Promise((res) => setTimeout(() => res('timeout'), 4000))]);
    assert.notStrictEqual(r, 'timeout', `wrapper still running 4s after ${signal}`);
    await until(() => !alive(childPid), `server to exit after ${signal}`);
  });
}

test('the wrapper exits with the server exit code', { skip }, async () => {
  const s = setup('process.exit(7);');
  const wrapper = spawn(process.execPath, [s.runJs], { stdio: 'ignore' });
  const code = await new Promise((resolve) => wrapper.on('exit', resolve));
  assert.strictEqual(code, 7);
});
