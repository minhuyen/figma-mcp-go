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
| Server → plugin | `{type, requestId, nodeIds?, params?}` |
| Plugin → server | `{type, requestId, data?, error?}`, or a progress message `{requestId, progress, message}` |
| Follower → leader | `POST /rpc {tool, nodeIds?, params?}` → `{data?, error?}` |
| Health | `GET /ping` → `{status: "ok", version}` |

Request IDs look like `req-HHMMSS-N`, with `N` a per-process counter. Node IDs are always `\d+:\d+` (`4029:12345`), never the hyphen form Figma uses in URLs.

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

- `ui.html` owns the socket and forwards each frame to `code.js` as a `server-request`. Anything `code.js` posts back with a `requestId` goes straight onto the socket; `plugin-status` messages update the panel (file name, selection count).
- `code.js` handles each request in one `switch` in `handleRequest`. Thrown errors become `{error}` responses, so a failing tool never breaks the connection.
- **Serialization.** `serializeNode` returns `id`, `name`, `type`, `bounds`, a style subset (solid fills and strokes as hex, corner radius, padding) and, for text, characters, size, font family and alignment. Values that vary within a node come back as `"mixed"`. It recurses through all children.
- **Network access.** `manifest.json` limits the plugin to the bridge (`ws://localhost:1994`), `http://localhost:8765` (image source for `import_image`) and GitHub avatars.

## Tools

The MCP surface is tools plus one prompt, `read_design_strategy`, which tells the AI which tools to prefer and in what order.

| Group | Tools | Notes |
|-------|-------|-------|
| Read | `get_document`, `get_metadata`, `get_selection`, `get_node`, `get_nodes_info`, `get_design_context`, `scan_text_nodes`, `scan_nodes_by_types`, `get_styles`, `get_variable_defs`, `get_local_components`, `get_annotations` | Pure reads of the open file. `get_local_components` loads every page and reports progress per page. |
| Export | `get_screenshot`, `save_screenshots` | `save_screenshots` runs in the calling server process: it requests `get_screenshot` per item and writes the decoded bytes to disk, so large images never pass through the AI. |
| Edit | `set_text`, `find_replace_text`, `import_image` | Change the document. Text edits load every font used in the node first, as Figma requires. |

**Validation.** `ValidateRPC` runs in two places: the leader's `/rpc` handler (every follower call) and `makeEditHandler` (every edit-tool call, on any role). Read tools called on the leader directly skip server-side validation; a malformed node ID then reaches the plugin, which answers `Node not found`.

**`save_screenshots` safety.** Output paths are resolved against the server's working directory and rejected if they escape it. Files are opened with `O_EXCL`, so an existing file is never overwritten. The format must agree with the file extension.

**`import_image` sources.** Base64 (optionally with a `data:` prefix) or a URL under `http://localhost:8765/`, the only HTTP origin the manifest allows. Serving a folder there (`python3 -m http.server 8765 --bind 127.0.0.1`) keeps large images out of the tool call.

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
  Bin --> GH[GitHub release]
  Zip --> GH
  CI --> NPM["npm: @uyen.do/figma-mcp-go@X.Y.Z"]
  NPM -->|postinstall downloads matching archive| GH
```

The npm package carries no binary. Its `postinstall` script picks the archive for the user's OS and CPU from the GitHub release of the same version, and `bin/run.js` runs it. A broken or missing GitHub release therefore breaks `npm install` of that version. The version string is injected at build time with `-ldflags "-X main.version=…"`.

## Security considerations

None of the endpoints (`/ws`, `/rpc`, `/ping`) are authenticated; the server relies on who can reach the port. Since the edit tools exist, reaching it means being able to change the open file.

| Threat | Status |
|--------|--------|
| Another machine on the network calls `/rpc` or `/ws` | **Blocked.** The leader listens on `127.0.0.1:1994` only. |
| A web page triggers a tool through `/rpc` | **Blocked.** `/rpc` returns 415 unless `Content-Type` is `application/json`. That content type forces a CORS preflight, which the server never approves, and browsers only send `text/plain` or form POSTs cross-site without one. |
| A web page connects to `/ws` | **Open.** The WebSocket accepts any origin (`InsecureSkipVerify: true`). Because a new connection replaces the old one, a page open in a browser on the same machine could take the plugin's place and receive the requests meant for it. |
| Another local process or user calls the endpoints | **Open.** Anything running on the machine can reach loopback. |

Checking the `Origin` header on `/ws` would not close the open web-page case. Figma plugin iframes have a `null` origin, and any web page can also get a `null` origin through a sandboxed iframe. Closing it needs a shared secret: the server generates a token, the plugin presents it when connecting, and followers present it on `/rpc`.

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
