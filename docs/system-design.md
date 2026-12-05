# System design

How figma-mcp-go turns an AI tool call into a change or a read in an open Figma file, and why it is built this way.

## Goals and constraints

- **No Figma REST API.** The REST API needs a token and is rate limited (6 calls a month on Starter plans). Everything goes through the Figma Plugin API inside the desktop app instead, so the file must be open and the plugin running.
- **One binary, no setup.** A single Go executable, started by the MCP client over stdio, distributed through npm.
- **Many AI sessions, one Figma.** Several editors or agents may each start their own server process, but there is only one plugin to talk to.

## Components

```mermaid
flowchart LR
  subgraph Client["AI client (Claude, Cursor, Copilot…)"]
    A[MCP client]
  end
  subgraph Leader["figma-mcp-go process (leader)"]
    T1[MCP tools] --> N1[Node] --> B[Bridge]
    H["HTTP 127.0.0.1:1994<br/>/ws /ping /rpc"]
  end
  subgraph Follower["figma-mcp-go process (follower)"]
    T2[MCP tools] --> N2[Node] --> F[Follower client]
  end
  subgraph Figma["Figma Desktop"]
    UI["Plugin UI iframe<br/>ui.html"] <-->|postMessage| C["Plugin main<br/>code.js"]
    C --> API[Figma Plugin API]
  end
  A -->|stdio| T1
  A2[Another MCP client] -->|stdio| T2
  F -->|"POST /rpc"| H
  H --> B
  B <-->|"WebSocket /ws"| UI
```

| Component | Code | Role |
|-----------|------|------|
| Entry point | `cmd/figma-mcp-go/main.go` | Runs the election, registers tools and prompts, serves MCP over stdio. |
| Tools | `internal/tools.go` | MCP tool definitions; turns arguments into a request (`type`, `nodeIds`, `params`). |
| Validation | `internal/schema.go` | `ValidateRPC` checks arguments per tool (node ID format, required fields, enums). |
| Node | `internal/node.go` | Holds the current role and routes each request to the bridge (leader) or the follower client. |
| Election | `internal/election.go` | Picks the initial role and promotes a follower when the leader dies. |
| Leader | `internal/leader.go` | Owns port 1994: the plugin WebSocket, health check and follower RPC. |
| Follower | `internal/follower.go` | Forwards requests to the leader over HTTP. |
| Bridge | `internal/bridge.go` | The single WebSocket to the plugin; matches responses to requests by ID. |
| Plugin UI | `plugin/ui.html` | Holds the WebSocket (plugin main code cannot open sockets) and shows connection status. |
| Plugin main | `plugin/code.js` | Executes each request against the Figma Plugin API and serializes the result. |

## Request lifecycle

```mermaid
sequenceDiagram
  participant AI as MCP client
  participant S as Server (leader)
  participant UI as ui.html
  participant P as code.js
  participant FG as Figma API

  AI->>S: tools/call get_node {nodeId}
  S->>S: assign requestId, start 30s timer
  S->>UI: WS {type, requestId, nodeIds, params}
  UI->>P: postMessage server-request
  P->>FG: getNodeByIdAsync, read properties
  opt long scan
    P-->>UI: progress_update {requestId, progress}
    UI-->>S: WS progress (timer reset to 60s)
  end
  P->>UI: {type, requestId, data | error}
  UI->>S: WS response
  S->>AI: tool result (JSON text, or isError)
```

When the process is a follower, the only difference is the first hop: the follower sends `POST /rpc {tool, nodeIds, params}` to the leader, the leader validates and runs the same bridge call, and returns `{data}` or `{error}` in the HTTP body.

### Wire formats

All messages are JSON (`internal/types.go`).

| Hop | Message |
|-----|---------|
| Plugin connects | `ws://localhost:1994/ws?token=<pairing token>`; a bad token is closed with code 4401 |
| Server → plugin | `{type, requestId, nodeIds?, params?}` |
| Plugin → server | `{type, requestId, data?, error?}`, or a progress message `{requestId, progress, message}` |
| Follower → leader | `POST /rpc {tool, nodeIds?, params?}` with `Content-Type: application/json` and `Authorization: Bearer <token>` → `{data?, error?}` |
| Health | `GET /ping` → `{status: "ok", version}` |

Request IDs look like `req-HHMMSS-N`, with `N` a per-process counter. Node IDs are `\d+:\d+` (`4029:12345`), or `I` followed by `;`-separated IDs for a layer inside an instance (`I33:1361;2381:13006`); never the hyphen form Figma uses in URLs.

## Multi-session coordination

Each MCP client starts its own server process, but the plugin connects to one fixed address, `ws://localhost:1994/ws`. The processes elect a leader through the port itself: whoever binds it wins.

```mermaid
stateDiagram-v2
  [*] --> Unknown
  Unknown --> Leader: bind port 1994 succeeds
  Unknown --> Follower: bind fails and /ping answers
  Unknown --> Unknown: bind fails, no answer (retry next tick)
  Follower --> Leader: /ping fails and bind succeeds
  Leader --> [*]: process exits
```

- **Ticks** run every 3–5 s with random jitter, so followers do not all try to take over at the same moment.
- **Failover.** When the leader exits, the next follower tick fails its ping, binds the port and becomes leader. The plugin UI retries its WebSocket every 1.5 s, so it reconnects to the new leader on its own. Requests in flight on the old leader are lost; their callers see an error.
- **A leader never steps down.** Once bound, a process stays leader until it exits.
- **Version skew.** Processes started from different builds share one leader. A follower can register a tool that the leader's plugin does not know; the call then fails with `Unknown request type`. Restart every server process after changing tools.

## The bridge

- **One plugin at a time.** A new WebSocket connection replaces the old one; the old socket is closed.
- **Correlation.** Each request registers a pending entry (response channel and timer) before it is written, so a fast response cannot arrive before the server is listening for it.
- **Timeouts.** A request fails after 30 s without a response. Any progress message for that request resets the timer to 60 s. The follower's HTTP client waits 35 s, so the leader's timeout fires first and its error reaches the follower.
- **Size.** The read limit is 100 MB per message, since whole-page trees and base64 screenshots are large.

## Plugin side

- **Pairing.** `code.js` keeps the pairing token in `figma.clientStorage` (only plugin main code can reach it) and hands it to `ui.html` when the UI asks on load. Without a token, or after the server closes the socket with 4401, the UI shows a form to paste one instead of reconnecting.
- `ui.html` owns the socket and forwards each frame to `code.js` as a `server-request`. Anything `code.js` posts back with a `requestId` goes straight onto the socket; `plugin-status` messages update the panel (file name, selection count).
- `code.js` handles each request in one `switch` in `handleRequest`. Thrown errors become `{error}` responses, so a failing tool never breaks the connection.
- **Serialization.** `serializeNode` returns `id`, `name`, `type`, `bounds`, `visible: false` when the node is hidden, a style subset (solid fills and strokes as hex, image fills as `scaleMode` and `imageHash` without bytes, corner radius, padding) and, for text, characters, size, font family and alignment. Values that vary within a node come back as `"mixed"`. It recurses through all children.
- **Network access.** `manifest.json` limits the plugin to the bridge (`ws://localhost:1994`), `http://localhost:8765` (image source for `import_image`) and GitHub avatars.

## Tools

The MCP surface is tools plus one prompt, `read_design_strategy`, which tells the AI which tools to prefer and in what order.

| Group | Tools | Notes |
|-------|-------|-------|
| Read | `get_document`, `get_metadata`, `get_selection`, `get_node`, `get_nodes_info`, `get_design_context`, `scan_text_nodes`, `scan_nodes_by_types`, `get_styles`, `get_variable_defs`, `get_local_components`, `get_annotations` | Pure reads of the open file. `get_local_components` loads every page and reports progress per page. |
| Export | `get_screenshot`, `save_screenshots` | `save_screenshots` runs in the calling server process: it requests `get_screenshot` per item and writes the decoded bytes to disk, so large images never pass through the AI. |
| Edit | `set_text`, `set_text_style`, `find_replace_text`, `import_image`, `duplicate_nodes`, `create_section`, `create_frame`, `create_shape`, `create_text`, `update_node`, `move_nodes`, `delete_nodes` | Change the document. Text edits load every font used in the node first, as Figma requires. `create_*` and `update_node` parse `fills`, `strokes` and `effects` with one parser in `code.js` (validated by `internal/paints.go` with the same messages) and check every input before changing anything. |

**Validation.** `ValidateRPC` runs in two places: the leader's `/rpc` handler (every follower call) and `makeEditHandler` (every edit-tool call, on any role). Read tools called on the leader directly skip server-side validation; a malformed node ID then reaches the plugin, which answers `Node not found`.

**`save_screenshots` safety.** A relative output path is resolved against the server's working directory and rejected if it escapes it. An absolute path is used as-is only when it lies inside the working directory or the OS temp dir (symlinks resolved, so a link cannot lead out); any other absolute path is rejected. Files are opened with `O_EXCL`, so an existing file is not overwritten unless the item sets `overwrite: true`. The format must agree with the file extension.

**`import_image` sources.** `imagePath`, a local PNG, JPEG or GIF that the calling server process reads and sends on as base64 (same location rule as `save_screenshots`, 32 MB cap), so large images stay out of the tool call. Or `imageData`: base64 (optionally with a `data:` prefix) or a URL under `http://localhost:8765/`, the only HTTP origin the manifest allows. The plugin fetches that URL cross-origin, so the server must send `Access-Control-Allow-Origin`; plain `python3 -m http.server` does not.

## Limits

| Limit | Value | Where |
|-------|-------|-------|
| Port | 1994 (fixed) | `main.go`, `ui.html`, `manifest.json` |
| Request timeout | 30 s, 60 s after any progress | `bridge.go` |
| Follower HTTP timeout | 35 s | `follower.go` |
| Leader health check | every 3–5 s, 2 s ping timeout | `election.go`, `follower.go` |
| Plugin reconnect delay | 1.5 s | `ui.html` |
| Max message size | 100 MB | `bridge.go` |

## Distribution

```mermaid
flowchart LR
  Tag["git tag vX.Y.Z"] --> CI[release.yml]
  CI --> Bin["6 archives<br/>darwin/linux/windows × amd64/arm64"]
  CI --> Zip[plugin.zip]
  Bin --> Draft["GitHub release (draft)"]
  Zip --> Draft
  Draft --> NPM["npm: @uyen.do/figma-mcp-go@X.Y.Z<br/>(OIDC trusted publishing)"]
  NPM --> GH["GitHub release published<br/>(immutable)"]
  NPM -.->|postinstall downloads and verifies archive| GH
```

npm publishing uses trusted publishing: GitHub Actions proves through OIDC that the run comes from `release.yml` in this repository, so no npm token is stored, and npm attaches a provenance attestation. The trusted publisher is configured on npmjs.com under the package's Settings → Trusted publishing.

The npm package carries no binary. Its `postinstall` script picks the archive for the user's OS and CPU from the GitHub release of the same version, downloads it into a fresh private temp directory, and extracts it only if its SHA-256 matches `checksums.json`. The workflow writes that file from the archives it just built and ships it inside the npm package, so the package's provenance covers it: an archive swapped on the GitHub release later is refused. `bin/run.js` runs the extracted binary. A broken or missing GitHub release therefore breaks `npm install` of that version.

**Order and immutability.** The repository has immutable releases enabled: once published, a release's assets and tag can never change. The workflow therefore creates the release as a draft with all assets, publishes to npm, and publishes the release last. If npm fails, the draft can be re-uploaded by re-running the job; if publishing the release fails after npm succeeded, the re-run skips npm (the version already exists) and retries. For the few seconds between npm publish and release publish, a fresh `npm install` of the new version gets a 404 and must be retried.

The workflow's actions are pinned to commit SHAs, since the job can create releases and publish to npm; Dependabot (`.github/dependabot.yml`) proposes updates. Release creation uses the runner's `gh` CLI with the job's `GITHUB_TOKEN` rather than a third-party action. The version string is injected at build time with `-ldflags "-X main.version=…"`.

## Security considerations

Port 1994 is reachable only from this machine, and every client must prove it holds the **pairing token**.

- **The token** is 32 random bytes, hex-encoded, in `<user config dir>/figma-mcp-go/token` with mode `0600`. The first process to need it creates it; creation writes a temp file and hard-links it into place, so concurrent processes agree on one token and never read a half-written file. It persists across restarts, so the plugin is paired once. `figma-mcp-go token` prints it.
- **Plugin → `/ws`:** browser WebSockets cannot set headers, so the plugin sends `?token=`. The leader checks it before touching the bridge. A client without a valid token gets its handshake completed only to be closed with code 4401, which tells the plugin UI to ask for a new token. The existing plugin connection stays in place.
- **Follower → `/rpc`:** `Authorization: Bearer <token>`, read from the same file. Comparisons are constant time, and a server with an empty token accepts no one.

| Threat | Status |
|--------|--------|
| Another machine on the network calls `/rpc` or `/ws` | **Blocked.** The leader listens on `127.0.0.1:1994` only. |
| A web page triggers a tool through `/rpc` | **Blocked.** `/rpc` requires `Content-Type: application/json`, which forces a CORS preflight the server never approves, and a token the page does not have. |
| A web page connects to `/ws` and takes the plugin's place | **Blocked.** The page has no token; it is closed with 4401 and the plugin keeps its connection. An `Origin` check would not have helped: plugin iframes have a `null` origin, which any page can also get through a sandboxed iframe. |
| Another OS user reads the token | **Blocked.** The token file is readable only by its owner. |
| Another OS user binds port 1994 first | **Open.** Clients authenticate to the server, but the server does not authenticate to them. A process that holds the port and answers `/ping` makes the user's servers become followers, so they send it the token, and the plugin connects to it with the token. Closing this needs the server to prove it knows the token before clients send theirs (for example a challenge-response on `/ping` and on the WebSocket handshake). |
| Another process running as the same user | **Open, by design.** It can read the token file, just as it could read the user's other files. |

`/ping` stays unauthenticated; it returns only `{status, version}`.

**Failing closed.** A server that cannot find or create the token file (no config directory, read-only home, corrupt file) exits at startup instead of running unauthenticated; the reason appears in the MCP client's server log. If the plugin keeps rejecting a pasted token, compare the fingerprint `figma-mcp-go token` prints with the one in the server log: different fingerprints mean the terminal and the MCP client resolve different config directories (for example a different `HOME` or `XDG_CONFIG_HOME`).

## Known limitations

- **Port 1994 is hard-coded** in three places (`main.go`, `ui.html`, `manifest.json`) and cannot be configured.
- **`get_design_context` saves tokens, not work.** `serializeNode` recurses the full subtree before the depth cut is applied, so plugin time on a large page is the same as `get_document`.
- **Edits are not batched.** `find_replace_text` over a large page sends no progress messages and can hit the 30 s timeout.
- **`/ping` reports an empty version.** `Node` never receives the build version, so the leader's health check returns `"version": ""`.
- **Serialization is partial.** Only solid paints are included; gradients, images, effects, auto-layout settings and component properties are not.

## Adding a tool

A tool exists in three places that must agree on its name and argument names:

1. `internal/tools.go`: `s.AddTool(mcp.NewTool(...))`. Use `makeEditHandler` for tools that change the document, so input is validated on every role.
2. `internal/schema.go`: a `case` in `ValidateRPC`.
3. `plugin/code.js`: a `case` in `handleRequest` returning `{type, requestId, data}`; throw to return an error. Long loops should post `progress_update` messages to keep the request alive.

If the plugin needs a new network origin, add it to `manifest.json`. Update the tool tables in `README.md` and the `CHANGELOG.md` `Unreleased` section.
