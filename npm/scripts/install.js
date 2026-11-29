#!/usr/bin/env node
'use strict';

// postinstall: download the release archive for this platform, verify it
// against checksums.json, then extract the binary into bin/.
//
// checksums.json is written by the release workflow from the archives it just
// built and ships inside this npm package, so it is covered by the package's
// provenance. A GitHub release asset swapped after publishing will not match.

const https = require('node:https');
const crypto = require('node:crypto');
const fs = require('node:fs');
const path = require('node:path');
const { execFileSync } = require('node:child_process');
const os = require('node:os');

const PLATFORM_MAP = { darwin: 'darwin', linux: 'linux', win32: 'windows' };
const ARCH_MAP = { x64: 'amd64', arm64: 'arm64' };

function resolveTarget(platform, arch) {
  const goos = PLATFORM_MAP[platform];
  const goarch = ARCH_MAP[arch];
  if (!goos || !goarch) {
    throw new Error(`Unsupported platform: ${platform}/${arch}`);
  }
  const isWindows = goos === 'windows';
  return {
    isWindows,
    binaryName: isWindows ? 'figma-mcp-go.exe' : 'figma-mcp-go',
    archiveName: `figma-mcp-go_${goos}_${goarch}${isWindows ? '.zip' : '.tar.gz'}`,
  };
}

function sha256File(file) {
  return crypto.createHash('sha256').update(fs.readFileSync(file)).digest('hex');
}

function expectedChecksum(checksums, archiveName) {
  const sum = checksums && checksums[archiveName];
  if (typeof sum !== 'string' || !/^[0-9a-f]{64}$/.test(sum)) {
    throw new Error(`no checksum for ${archiveName} in checksums.json; refusing to install an unverified binary`);
  }
  return sum;
}

function verifyArchive(file, expected) {
  const actual = sha256File(file);
  if (actual !== expected) {
    throw new Error(`checksum mismatch for ${path.basename(file)}: expected ${expected}, got ${actual}`);
  }
}

// A fresh directory only this user can access, so another local user cannot
// pre-create or swap the archive between download and extraction.
function makeDownloadDir() {
  return fs.mkdtempSync(path.join(os.tmpdir(), 'figma-mcp-go-'));
}

function download(url, dest) {
  return new Promise((resolve, reject) => {
    function get(u, redirects) {
      https.get(u, (res) => {
        if ([301, 302, 303, 307, 308].includes(res.statusCode) && res.headers.location) {
          res.resume();
          if (redirects >= 5) return reject(new Error(`too many redirects downloading ${url}`));
          return get(new URL(res.headers.location, u).toString(), redirects + 1);
        }
        if (res.statusCode !== 200) {
          res.resume();
          return reject(new Error(`HTTP ${res.statusCode} downloading ${u}`));
        }
        const file = fs.createWriteStream(dest, { flags: 'wx', mode: 0o600 });
        res.pipe(file);
        file.on('finish', () => file.close(resolve));
        file.on('error', reject);
      }).on('error', reject);
    }
    get(url, 0);
  });
}

function extract(target, archive, binDir) {
  fs.mkdirSync(binDir, { recursive: true });
  if (target.isWindows) {
    execFileSync('powershell', [
      '-NoProfile', '-Command',
      'Expand-Archive -Force -LiteralPath $env:FMG_ARCHIVE -DestinationPath $env:FMG_BINDIR',
    ], { env: { ...process.env, FMG_ARCHIVE: archive, FMG_BINDIR: binDir } });
  } else {
    execFileSync('tar', ['xzf', archive, '-C', binDir, target.binaryName]);
    fs.chmodSync(path.join(binDir, target.binaryName), 0o755);
  }
}

async function install({ target, url, checksums, binDir, download: fetchTo = download }) {
  const expected = expectedChecksum(checksums, target.archiveName);
  const dir = makeDownloadDir();
  try {
    const archive = path.join(dir, target.archiveName);
    await fetchTo(url, archive);
    verifyArchive(archive, expected);
    extract(target, archive, binDir);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

function readChecksums() {
  const file = path.join(__dirname, '..', 'checksums.json');
  try {
    return JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch (err) {
    throw new Error(`cannot read ${file}: ${err.message}`);
  }
}

async function main() {
  try {
    const { version } = require('../package.json');
    const target = resolveTarget(process.platform, process.arch);
    const url = `https://github.com/minhuyen/figma-mcp-go/releases/download/v${version}/${target.archiveName}`;
    console.log(`[figma-mcp-go] Downloading ${target.archiveName}...`);
    await install({ target, url, checksums: readChecksums(), binDir: path.join(__dirname, '..', 'bin') });
    console.log('[figma-mcp-go] Checksum verified. Installed successfully.');
  } catch (err) {
    console.error(`[figma-mcp-go] Install failed: ${err.message}`);
    process.exit(1);
  }
}

if (require.main === module) {
  main();
}

module.exports = { resolveTarget, sha256File, expectedChecksum, verifyArchive, makeDownloadDir, download, install };
