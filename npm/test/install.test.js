'use strict';

// Run with: node --test npm/test
const test = require('node:test');
const assert = require('node:assert');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync } = require('node:child_process');

const install = require('../scripts/install.js');

const sha256 = (buf) => crypto.createHash('sha256').update(buf).digest('hex');

function scratch() {
  return fs.mkdtempSync(path.join(os.tmpdir(), 'fmg-install-test-'));
}

test('sha256File hashes the file contents', () => {
  const dir = scratch();
  const file = path.join(dir, 'a');
  fs.writeFileSync(file, 'hello');
  assert.strictEqual(install.sha256File(file), sha256('hello'));
});

test('expectedChecksum returns the entry for the archive', () => {
  const sum = sha256('x');
  assert.strictEqual(install.expectedChecksum({ 'a.tar.gz': sum }, 'a.tar.gz'), sum);
});

test('expectedChecksum refuses a missing or malformed entry', () => {
  assert.throws(() => install.expectedChecksum({}, 'a.tar.gz'), /no checksum/);
  assert.throws(() => install.expectedChecksum(null, 'a.tar.gz'), /no checksum/);
  assert.throws(() => install.expectedChecksum({ 'a.tar.gz': 'abc' }, 'a.tar.gz'), /no checksum/);
});

test('verifyArchive accepts a matching file and rejects a different one', () => {
  const dir = scratch();
  const file = path.join(dir, 'a');
  fs.writeFileSync(file, 'genuine');
  install.verifyArchive(file, sha256('genuine'));
  assert.throws(() => install.verifyArchive(file, sha256('tampered')), /checksum mismatch/);
});

test('makeDownloadDir creates a fresh private directory each time', () => {
  const a = install.makeDownloadDir();
  const b = install.makeDownloadDir();
  try {
    assert.notStrictEqual(a, b);
    assert.ok(a.startsWith(fs.realpathSync(os.tmpdir())) || a.startsWith(os.tmpdir()));
    if (process.platform !== 'win32') {
      assert.strictEqual(fs.statSync(a).mode & 0o777, 0o700);
    }
  } finally {
    fs.rmSync(a, { recursive: true, force: true });
    fs.rmSync(b, { recursive: true, force: true });
  }
});

// End to end with a fake download: the binary is extracted only when the
// archive matches its checksum, and the temp directory is removed either way.
test('install extracts only a verified archive', { skip: process.platform === 'win32' }, async () => {
  const work = scratch();
  const src = path.join(work, 'src');
  fs.mkdirSync(src);
  fs.writeFileSync(path.join(src, 'figma-mcp-go'), '#!/bin/sh\necho fake\n');
  const archive = path.join(work, 'figma-mcp-go_test.tar.gz');
  execFileSync('tar', ['czf', archive, '-C', src, 'figma-mcp-go']);
  const archiveBytes = fs.readFileSync(archive);

  const target = {
    archiveName: 'figma-mcp-go_test.tar.gz',
    binaryName: 'figma-mcp-go',
    isWindows: false,
  };
  let usedDir;
  const fakeDownload = async (url, dest) => {
    usedDir = path.dirname(dest);
    fs.writeFileSync(dest, archiveBytes);
  };

  const badBin = path.join(work, 'bad-bin');
  await assert.rejects(
    install.install({
      target,
      url: 'https://example.invalid/a',
      checksums: { [target.archiveName]: sha256('something else') },
      binDir: badBin,
      download: fakeDownload,
    }),
    /checksum mismatch/,
  );
  assert.ok(!fs.existsSync(path.join(badBin, 'figma-mcp-go')), 'tampered archive must not be extracted');
  assert.ok(!fs.existsSync(usedDir), 'temp dir is removed after a failure');

  const goodBin = path.join(work, 'good-bin');
  await install.install({
    target,
    url: 'https://example.invalid/a',
    checksums: { [target.archiveName]: sha256(archiveBytes) },
    binDir: goodBin,
    download: fakeDownload,
  });
  const bin = path.join(goodBin, 'figma-mcp-go');
  assert.ok(fs.existsSync(bin), 'verified archive is extracted');
  assert.strictEqual(fs.statSync(bin).mode & 0o111, 0o111, 'binary is executable');
  assert.ok(!fs.existsSync(usedDir), 'temp dir is removed after success');
});
