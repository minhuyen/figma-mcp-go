# Changelog

All notable changes to this project are documented here.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Tool names and their arguments are the public API: renaming or removing one is a breaking change.

## [Unreleased]

### Added

- `create_frame` creates a frame with an explicit `width` and `height`, `fills`, `cornerRadius` and `clipsContent` (default true), in `parentId` (a page, frame, section, group or component) or on the current page. `create_shape` creates a `RECTANGLE`, an `ELLIPSE` or a `VECTOR` with `fills`, `strokes` and `strokeWeight`, `cornerRadius` (rectangles only), `opacity` and `effects`. `create_text` creates a text layer: `fontFamily` (default Inter), `fontStyle` (default Regular), `fontSize`, `fills` (default black), `textAlignHorizontal`, `lineHeight` and `letterSpacing` in px; with `width` it is fixed-width and auto-height so it wraps, without it one line of auto width. The font is loaded first, and one that is not installed is refused with the installed styles of that family, as `set_text_style` does. Each returns the layer's id, name, type, parentId and bounds.
- `create_shape` `VECTOR` takes SVG path data in `path` (relative or absolute commands, `H`/`V`, `S`/`T`, arcs) and converts it to the absolute `M`/`L`/`C`/`Q`/`Z` that Figma's `vectorPaths` accepts, arcs as cubic curves. The bounding box (measured on the curves, not their control points) is placed at `x`, `y`; `width` and/or `height` scale the path (one alone keeps the proportions). `windingRule` is `NONZERO` (default) or `EVENODD`. A malformed path is refused with the character where it went wrong.
- `update_node` changes any of `name`, `x`, `y`, `width`, `height`, `scale` (Figma's `rescale`, to shrink an instance such as a device mockup proportionally; not with width or height), `fills`, `strokes`, `strokeWeight`, `cornerRadius`, `opacity`, `effects`, `visible` and `rotation` of one node. A field the node type does not support (fills on a group, a corner radius on an ellipse) refuses the whole call with the node type, and nothing is applied; if Figma refuses a step, the earlier steps are put back.
- `fills` and `strokes` take `SOLID` (`#RRGGBB` or `#RRGGBBAA`, optional `opacity`), `GRADIENT_LINEAR` (`angle` in degrees, 0 = left to right, 90 = top to bottom, measured in pixels so 45 is a true diagonal on a wide frame) and `GRADIENT_RADIAL` (centered) paints; `[]` clears them. `effects` take `DROP_SHADOW` and `INNER_SHADOW` (`color`, `offsetX`, `offsetY`, `radius`, `spread`), `LAYER_BLUR` and `BACKGROUND_BLUR` (`radius`). One parser serves all four tools.
- The server `instructions` describe building a layout from scratch with these tools.

### Notes

- Layers inside an instance can be edited with `update_node`. Paint changes are allowed by Figma; geometry changes (`x`, `y`, size, `scale`, `rotation`) are passed to Figma rather than refused up front. If Figma throws, the call is rolled back and the error is returned.
- Not checked against a live Figma yet: the unit tests run the plugin against a stub of the Plugin API, so how Figma itself treats the gradient transforms, effect objects and text auto-resize order still needs a run in Figma Desktop.

## [0.4.0] - 2026-12-05

### Added

- `import_image` takes `imagePath`, a local PNG, JPEG or GIF that the server reads and sends on, so no image server or pasted base64 is needed. It follows the `save_screenshots` location rule (working directory or the OS temp dir) and is capped at 32 MB. Pass it or `imageData`, not both.
- The server sends `instructions` on initialize: look at a page's top-level nodes before placing new ones, export with `save_screenshots`, import local images with `imagePath`, and the node ID formats.
- `delete_nodes` deletes nodes. Every ID is checked first (it exists, is not a page or the document, and is not a layer inside an instance), so a bad ID deletes nothing, and one Cmd+Z restores them all. Returns the id, name and type of each deleted node; a node listed together with its parent is deleted with the parent.
- `set_text_style` changes the font family, style and/or size of a whole TEXT node. It loads the node's current fonts and the new one first; a font that is not installed is refused with the styles of that family that are. Omitted fields keep their value, and `fontFamily` is required when the node mixes families.
- `create_section` creates a section, either empty (`x`, `y`, `width`, `height`) or around existing nodes (`nodeIds`) like Wrap in section: the nodes move in without changing where they sit on the canvas, and the section fits their bounds plus `padding` (default 80). `parentId` may be a page or another section.
- `move_nodes` moves nodes, sections included, into another parent (`parentId`, keeping their place on the canvas, or their x/y when the parent is on another page), to `x`/`y` (one node only), or by `offsetX`/`offsetY`. A section can only move into a page or section. If Figma refuses a step, the nodes already moved go back; the error names any node that could not, because Figma deleted its old group when the group was emptied. Keeping the canvas place assumes unrotated parents: a node moved into or out of a rotated frame can land elsewhere.

### Fixed

- `duplicate_nodes` loads the target page before copying into a `parentId` on another page, as the plugin's `dynamic-page` document access requires.
- A failed image fetch in `import_image` (and any other error the plugin throws that is not an `Error`) reported `[object Object]`. It now names the URL and says the server must send `Access-Control-Allow-Origin`, which `python3 -m http.server` (the setup the README used to suggest) does not.

### Changed

- `get_screenshot` and `get_document` descriptions say when their output gets too large and what to call instead.

## [0.3.0] - 2026-11-29

### Added

- `duplicate_nodes` duplicates nodes like Cmd+D (same parent, just above the original), optionally into another parent (`parentId`) and shifted by `offsetX`/`offsetY`. Every input is checked before anything is copied, and one Cmd+Z undoes the whole call.
- Node output (`get_node`, `get_nodes_info`, `get_selection`, `get_design_context`, `get_document`) now includes `"visible": false` on hidden nodes (omitted when visible) and keeps image fills as `{type: "IMAGE", scaleMode, imageHash}` instead of dropping them, so an agent can tell which of several stacked layers in a device mockup holds the visible screenshot. No image bytes are sent. Hidden paints also carry `"visible": false`.
- `save_screenshots` items take an optional `overwrite` boolean (default `false`). Set it to re-export over an existing file; without it an existing file is still refused.

### Fixed

- The server exits and releases port 1994 when the MCP client goes away (for example after `/mcp` Reconnect in Claude Code). The npm wrapper (`npm/bin/run.js`) now forwards `SIGINT`, `SIGTERM` and `SIGHUP` to the server instead of dying and leaving it running, and the server also shuts down on `SIGHUP`. Before, a stale server could keep the port as leader for as long as it lived, and the new session became a follower that forwarded every call to it, so it ran old code.
- `save_screenshots` uses an absolute `outputPath` as given when it lies inside the working directory or the OS temp dir (`/tmp`, `/private/tmp` and the `TMPDIR` path count as one place on macOS). Before, `/private/tmp/x/shot.png` was silently rewritten to `<working directory>/private/tmp/x/shot.png`, so scratch exports landed in the project. An absolute path anywhere else is rejected with an error naming the allowed roots.
- Tools accept the ID of a layer inside an instance (`I33:1361;2381:13006`) instead of rejecting it as not in colon format. Filling the screen of a device mockup with `import_image` needs one, because the screen is a layer of the mockup instance.

### Changed

- A CI workflow (`ci.yml`) runs `go vet`, `go test`, a syntax check of `plugin/code.js`, the npm postinstall tests and the tests in `plugin/test/` (once that directory exists) on every pull request and on pushes to `main`, so a pull request no longer merges unchecked.
- The release workflow creates the GitHub release as a draft, publishes to npm, and only then publishes the release. With immutable releases enabled, a failed npm publish can now be re-run instead of requiring a new version. The npm step skips publishing when the version is already on npm, so a re-run after a later failure succeeds.
- The workflow uses the preinstalled `gh` CLI instead of `softprops/action-gh-release`, so no third-party action runs with write access to releases.

## [0.2.2] - 2026-11-29

### Added

- The npm package now includes the README.

### Security

- The npm postinstall verifies the downloaded binary archive against SHA-256 checksums recorded by the release workflow and shipped inside the npm package (covered by its provenance). An archive replaced on the GitHub release after publishing is refused instead of installed.
- The postinstall downloads into a fresh private temp directory instead of a fixed path in the shared temp directory, so another local user cannot swap the archive before it is extracted.
- Release workflow actions are pinned to commit SHAs instead of movable tags, and Dependabot keeps them current.

## [0.2.1] - 2026-11-29

### Changed

- npm releases are published through npm trusted publishing (OIDC from GitHub Actions) instead of a stored npm token, and carry a provenance attestation linking the package to the workflow run that built it.
- The release workflow uses `actions/checkout@v7`, `actions/setup-go@v7`, `actions/setup-node@v7` (Node 24) and `softprops/action-gh-release@v3`, all on the Node 24 Actions runtime.

## [0.2.0] - 2026-11-29

### Added

- Edit tools that change the open Figma file: `set_text`, `find_replace_text` (literal or regex) and `import_image` (base64, or a URL under `http://localhost:8765/`).
- Release archives now include `plugin.zip` with the Figma plugin's `manifest.json`, `code.js` and `ui.html`.
- `figma-mcp-go token` prints the pairing token to paste into the plugin.
- `docs/system-design.md` describes the architecture, limits and security model.

### Changed

- The npm package is now `@uyen.do/figma-mcp-go` and downloads its binary from `minhuyen/figma-mcp-go` releases. Update MCP client configs that use `npx @vkhanhqui/figma-mcp-go`.

### Security

- The server listens on `127.0.0.1:1994` instead of every network interface, so other machines can no longer read or edit the open Figma file through it.
- `/rpc` rejects requests whose `Content-Type` is not `application/json` (HTTP 415). Web pages can no longer trigger tools with a cross-site `text/plain` POST.
- The plugin and follower processes must present a pairing token: on `/ws` as `?token=`, on `/rpc` as `Authorization: Bearer`. A web page can no longer connect to `/ws` and take the plugin's place. **Breaking:** update the Figma plugin, paste the token from `figma-mcp-go token` into it once, and restart every running server process.

## Before this fork

Forked from `vkhanhqui/figma-mcp-go`, which provided the leader/follower server, the WebSocket bridge to the Figma plugin, and 14 read-only tools: `get_document`, `get_metadata`, `get_selection`, `get_node`, `get_nodes_info`, `get_design_context`, `scan_text_nodes`, `scan_nodes_by_types`, `get_styles`, `get_variable_defs`, `get_local_components`, `get_annotations`, `get_screenshot` and `save_screenshots`.

[Unreleased]: https://github.com/minhuyen/figma-mcp-go/compare/v0.4.0...HEAD
[0.4.0]: https://github.com/minhuyen/figma-mcp-go/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/minhuyen/figma-mcp-go/compare/v0.2.2...v0.3.0
[0.2.2]: https://github.com/minhuyen/figma-mcp-go/compare/v0.2.1...v0.2.2
[0.2.1]: https://github.com/minhuyen/figma-mcp-go/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/minhuyen/figma-mcp-go/releases/tag/v0.2.0
