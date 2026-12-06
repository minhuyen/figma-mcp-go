# figma-mcp-go

> A **zero-cost, unlimited** Figma MCP server — no API key, no rate limits, just a single Go binary.

Works with Cursor, Claude, GitHub Copilot, and any MCP-compatible AI tool.

---

## Why this exists

Most Figma MCP servers rely on the **Figma REST API**.

That sounds fine… until you hit this:

| Plan | Limit |
|------|-------|
| Starter / View / Collab | **6 tool calls/month** |
| Pro / Org (Dev seat) | 200 tool calls/day |
| Enterprise | 600 tool calls/day |

If you're experimenting with AI tools, you’ll burn through that in minutes.

I didn’t have enough money to pay for higher limits.
So I built something that **doesn’t use the API at all**.

## Setup

Watch the video:

[![Watch the video](https://img.youtube.com/vi/DjqyU0GKv9k/sddefault.jpg)](https://youtu.be/DjqyU0GKv9k)

### 1. Configure your AI tool

.vscode/mcp.json
```json
{
	"servers": {
		"figma-mcp-go": {
			"type": "stdio",
			"command": "npx",
			"args": [
				"-y",
				"@uyen.do/figma-mcp-go"
			]
		}
	}
}
```

.mcp.json
```json
{
  "mcpServers": {
    "figma-mcp-go": {
      "command": "npx",
      "args": ["-y", "@uyen.do/figma-mcp-go"]
    }
  }
}
```

### 2. Install the Figma plugin

1. In Figma Desktop: **Plugins → Development → Import plugin from manifest**
2. Select `manifest.json` in the [plugin.zip](https://github.com/minhuyen/figma-mcp-go/releases)
3. Run the plugin inside any Figma file
4. The first time, the plugin asks for a pairing token. Print it with the command below and paste it in; the plugin remembers it.

```sh
npx -y @uyen.do/figma-mcp-go token
```

The token is created on first run and stored in your user config directory (`~/Library/Application Support/figma-mcp-go/token` on macOS, `~/.config/figma-mcp-go/token` on Linux, `%AppData%\figma-mcp-go\token` on Windows). Only the plugin and your own server processes hold it, so web pages and other users on the machine cannot drive Figma through the server. Delete the file to rotate it, then paste the new token into the plugin. If the plugin rejects a token you just pasted, compare the fingerprint the `token` command prints with the one in your MCP client's server log; if they differ, the two run with different home or config directories.

---

## Available tools

### Document & Selection

| Tool | Description |
|------|-------------|
| `get_document` | Full current page tree |
| `get_metadata` | File name, pages, current page |
| `get_selection` | Currently selected nodes |
| `get_node` | Single node by ID |
| `get_nodes_info` | Multiple nodes by ID |
| `get_design_context` | Depth-limited tree — token-efficient for large files |
| `scan_text_nodes` | All text nodes in a subtree |
| `scan_nodes_by_types` | Nodes matching given type list |

### Styles & Variables

| Tool | Description |
|------|-------------|
| `get_styles` | Paint, text, effect, and grid styles |
| `get_variable_defs` | Variable collections and values |
| `get_local_components` | All components in the file |
| `get_annotations` | Dev-mode annotations |

### Export

| Tool | Description |
|------|-------------|
| `get_screenshot` | Base64 image export of a node, returned inline (use `save_screenshots` for frames and sections) |
| `save_screenshots` | Export images to disk (server-side, no API call). `outputPath` is relative to the server's working directory, or absolute inside it or the OS temp dir (`/tmp`); an existing file is refused unless the item sets `overwrite: true` |

### Edit

These tools change the open Figma file.

| Tool | Description |
|------|-------------|
| `set_text` | Replace the text of one TEXT node, keeping its fonts and styles |
| `find_replace_text` | Find and replace text in every TEXT node under a node or on the current page (literal or regex) |
| `import_image` | Place an image as a new rectangle, or fill an existing shape (a device mockup's screen, for example) with it |
| `duplicate_nodes` | Duplicate nodes like Cmd+D, optionally into another parent and/or shifted by an offset |
| `create_section` | Create a section, empty or wrapped around existing nodes (they keep their place on the canvas) |
| `move_nodes` | Move nodes or sections to a position, by an offset, and/or into another page, frame, group, section or component |
| `delete_nodes` | Delete nodes after checking every ID (no pages, no layers inside instances); one Cmd+Z restores them |
| `set_text_style` | Change the font family, style and/or size of a TEXT node; a font that is not installed is refused with the styles that are |
| `create_frame` | Create a frame with an explicit size, fills (solid or gradient), corner radius and clipping, on the page or inside a frame, section, group or component |
| `create_shape` | Create a rectangle, ellipse or vector (any SVG path data, e.g. an icon's `<path d>`) with fills, strokes, corner radius (rectangle only), opacity and effects |
| `create_text` | Create a text layer: font family and style (a missing font is refused with the installed styles), size, color, alignment, line height, letter spacing; with `width` it wraps, without it it is one line |
| `update_node` | Change name, position, size, `scale` (proportional, for instances such as device mockups), fills, strokes, stroke weight, corner radius, opacity, effects, visibility and rotation of one node; a field the node type does not support refuses the whole call |

`create_frame`, `create_shape`, `create_text` and `update_node` share one format for paints and effects, and check every input before they change anything (one Cmd+Z undoes a call):

```jsonc
// fills / strokes: an array of paints; [] clears them. Colors are "#RRGGBB" or "#RRGGBBAA".
[{ "type": "SOLID", "color": "#FF8000", "opacity": 0.9 }]
// angle: 0 = left to right, 90 = top to bottom (measured in pixels, so 45 is a true diagonal on a wide frame)
[{ "type": "GRADIENT_LINEAR", "angle": 90, "stops": [{ "color": "#0B1020", "position": 0 }, { "color": "#2A3F8F", "position": 1 }] }]
// radial gradients are centered
[{ "type": "GRADIENT_RADIAL", "stops": [{ "color": "#FFFFFF80", "position": 0 }, { "color": "#FFFFFF00", "position": 1 }] }]
// effects
[{ "type": "DROP_SHADOW", "color": "#00000040", "offsetX": 0, "offsetY": 24, "radius": 48, "spread": 0 },
 { "type": "LAYER_BLUR", "radius": 40 }]   // also INNER_SHADOW and BACKGROUND_BLUR
```

A `VECTOR` takes SVG path data in `path`: relative or absolute commands, `H`/`V`, `S`/`T` and arcs are converted to the absolute `M`/`L`/`C`/`Q`/`Z` that Figma stores. The path's bounding box goes at `x`, `y`; `width` and/or `height` scale it (one alone keeps the proportions). `windingRule` `EVENODD` cuts holes where subpaths overlap.

```jsonc
{ "shape": "VECTOR", "path": "M12 2a10 10 0 1 0 0 20a10 10 0 1 0 0-20zM12 7v6l4 2", "width": 48,
  "strokes": [{ "type": "SOLID", "color": "#111111" }], "strokeWeight": 2, "fills": [] }
```

A typical from-scratch build: `create_frame` (3840 x 1646, gradient fill), then `create_shape` and `create_text` into it with `parentId`, then `duplicate_nodes` a device mockup into it and `update_node` with `scale` to shrink it. Positions are relative to the parent.

`import_image` takes a local file as `imagePath` (same location rule as `save_screenshots`); the server reads it, so a large screenshot never passes through the chat. It also accepts base64 `imageData`, or a URL under `http://localhost:8765/`, the only origin the plugin may fetch. The plugin's fetch is cross-origin, so a server there must send `Access-Control-Allow-Origin`; `python3 -m http.server` does not, and the import fails.

---

## Contributing

Issues and PRs are welcome. See [docs/system-design.md](https://github.com/minhuyen/figma-mcp-go/blob/main/docs/system-design.md) for how the server, the leader/follower election and the Figma plugin fit together.

## References

- [magic-spells/figma-mcp-bridge](https://github.com/magic-spells/figma-mcp-bridge)
- [grab/cursor-talk-to-figma-mcp](https://github.com/grab/cursor-talk-to-figma-mcp)
- [gethopp/figma-mcp-bridge](https://github.com/gethopp/figma-mcp-bridge)
