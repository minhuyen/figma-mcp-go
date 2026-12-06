package internal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// paintHelp and effectHelp describe the shapes that fills, strokes and effects take
// (validated by validatePaints and validateEffects, built by plugin/code.js).
const paintHelp = "Paints (fills, strokes): {type:'SOLID', color:'#RRGGBB' or '#RRGGBBAA', opacity?} or {type:'GRADIENT_LINEAR', angle (degrees, 0 = left to right, 90 = top to bottom; default 0), stops:[{color, position 0..1}] (2 or more)} or {type:'GRADIENT_RADIAL', stops} (centered)."
const effectHelp = "Effects: {type:'DROP_SHADOW' or 'INNER_SHADOW', color, offsetX?, offsetY?, radius, spread?} or {type:'LAYER_BLUR' or 'BACKGROUND_BLUR', radius}."

// RegisterTools registers all MCP tools on the server: 14 read-only tools and
// 3 edit tools (set_text, find_replace_text, import_image) that change the document.
func RegisterTools(s *server.MCPServer, node *Node) {
	// ── Document & Selection ─────────────────────────────────────────────

	s.AddTool(mcp.NewTool("get_document",
		mcp.WithDescription("Get the whole tree of the current page. On a large page this runs to megabytes; use get_design_context (top levels) or get_node on a subtree instead, and call this only when you need every node."),
	), makeHandler(node, "get_document", nil, nil))

	s.AddTool(mcp.NewTool("get_metadata",
		mcp.WithDescription("Get metadata about the current Figma document: file name, pages, current page"),
	), makeHandler(node, "get_metadata", nil, nil))

	s.AddTool(mcp.NewTool("get_selection",
		mcp.WithDescription("Get the currently selected nodes in Figma"),
	), makeHandler(node, "get_selection", nil, nil))

	s.AddTool(mcp.NewTool("get_node",
		mcp.WithDescription("Get a specific Figma node by ID. Must use colon format e.g. '4029:12345', never hyphens."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("Node ID in colon format e.g. '4029:12345'"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nodeID, _ := req.Params.Arguments["nodeId"].(string)
		resp, err := node.Send(ctx, "get_node", []string{nodeID}, nil)
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("get_nodes_info",
		mcp.WithDescription("Get detailed information about multiple Figma nodes by ID in a single call."),
		mcp.WithArray("nodeIds",
			mcp.Required(),
			mcp.Description("List of node IDs in colon format e.g. ['4029:12345', '4029:67890']"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		raw, _ := req.Params.Arguments["nodeIds"].([]interface{})
		nodeIDs := toStringSlice(raw)
		resp, err := node.Send(ctx, "get_nodes_info", nodeIDs, nil)
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("get_design_context",
		mcp.WithDescription("Get a depth-limited tree of the current selection or page. More token-efficient than get_document for large files."),
		mcp.WithNumber("depth",
			mcp.Description("How many levels deep to traverse (default 2)"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		params := map[string]interface{}{}
		if d, ok := req.Params.Arguments["depth"].(float64); ok && d > 0 {
			params["depth"] = d
		}
		resp, err := node.Send(ctx, "get_design_context", nil, params)
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("scan_text_nodes",
		mcp.WithDescription("Scan all TEXT nodes in a subtree. Useful for extracting all copy from a component or frame."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("Root node ID to scan from, colon format e.g. '4029:12345'"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nodeID, _ := req.Params.Arguments["nodeId"].(string)
		resp, err := node.Send(ctx, "scan_text_nodes", nil, map[string]interface{}{"nodeId": nodeID})
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("scan_nodes_by_types",
		mcp.WithDescription("Find all nodes matching specific types (e.g. FRAME, COMPONENT, INSTANCE) within a subtree."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("Root node ID to scan from, colon format e.g. '4029:12345'"),
		),
		mcp.WithArray("types",
			mcp.Required(),
			mcp.Description("Node types to find e.g. ['FRAME', 'COMPONENT', 'INSTANCE']"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		nodeID, _ := req.Params.Arguments["nodeId"].(string)
		raw, _ := req.Params.Arguments["types"].([]interface{})
		resp, err := node.Send(ctx, "scan_nodes_by_types", nil, map[string]interface{}{
			"nodeId": nodeID,
			"types":  raw,
		})
		return renderResponse(resp, err)
	})

	// ── Styles & Variables ───────────────────────────────────────────────

	s.AddTool(mcp.NewTool("get_styles",
		mcp.WithDescription("Get all local styles in the document: paint, text, effect, and grid styles"),
	), makeHandler(node, "get_styles", nil, nil))

	s.AddTool(mcp.NewTool("get_variable_defs",
		mcp.WithDescription("Get all local variable definitions: collections, modes, and values. Variables are Figma's design token system."),
	), makeHandler(node, "get_variable_defs", nil, nil))

	s.AddTool(mcp.NewTool("get_local_components",
		mcp.WithDescription("Get all components defined in the current Figma file."),
	), makeHandler(node, "get_local_components", nil, nil))

	s.AddTool(mcp.NewTool("get_annotations",
		mcp.WithDescription("Get all dev-mode annotations in the current document or on a specific node."),
		mcp.WithString("nodeId",
			mcp.Description("Optional node ID to filter annotations, colon format e.g. '4029:12345'"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		params := map[string]interface{}{}
		if id, ok := req.Params.Arguments["nodeId"].(string); ok && id != "" {
			params["nodeId"] = id
		}
		resp, err := node.Send(ctx, "get_annotations", nil, params)
		return renderResponse(resp, err)
	})

	// ── Export ───────────────────────────────────────────────────────────

	s.AddTool(mcp.NewTool("get_screenshot",
		mcp.WithDescription("Export a screenshot of selected or specific nodes and return it inline as base64. Fits one small node; a frame or section at scale 2 can exceed the client's output limit, so use save_screenshots to write files instead."),
		mcp.WithArray("nodeIds",
			mcp.Description("Optional node IDs to export, colon format. If empty, exports current selection."),
		),
		mcp.WithString("format",
			mcp.Description("Export format: PNG (default), SVG, JPG, or PDF"),
		),
		mcp.WithNumber("scale",
			mcp.Description("Export scale for raster formats (default 2)"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		raw, _ := req.Params.Arguments["nodeIds"].([]interface{})
		nodeIDs := toStringSlice(raw)
		params := map[string]interface{}{}
		if f, ok := req.Params.Arguments["format"].(string); ok && f != "" {
			params["format"] = f
		}
		if s, ok := req.Params.Arguments["scale"].(float64); ok && s > 0 {
			params["scale"] = s
		}
		resp, err := node.Send(ctx, "get_screenshot", nodeIDs, params)
		return renderResponse(resp, err)
	})

	s.AddTool(mcp.NewTool("save_screenshots",
		mcp.WithDescription("Export screenshots for multiple nodes and save them to the local filesystem. Returns metadata only (no base64)."),
		mcp.WithArray("items",
			mcp.Required(),
			mcp.Description("List of {nodeId, outputPath, format?, scale?, overwrite?} objects. outputPath is relative to the server working directory, or absolute inside the working directory or the OS temp dir (/tmp). An existing file is refused unless overwrite is true."),
		),
		mcp.WithString("format",
			mcp.Description("Default export format: PNG (default), SVG, JPG, or PDF"),
		),
		mcp.WithNumber("scale",
			mcp.Description("Default export scale for raster formats (default 2)"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return executeSaveScreenshots(ctx, node, req)
	})

	// ── Edit (these change the Figma document) ───────────────────────────

	s.AddTool(mcp.NewTool("set_text",
		mcp.WithDescription("Replace all characters of one TEXT node. Keeps the node's existing fonts and styles."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("TEXT node ID in colon format e.g. '4029:12345'"),
		),
		mcp.WithString("text",
			mcp.Required(),
			mcp.Description("New text content (may be empty)"),
		),
	), makeEditHandler(node, "set_text", "nodeId", "text"))

	s.AddTool(mcp.NewTool("find_replace_text",
		mcp.WithDescription("Find and replace text in every TEXT node under a node, or on the current page. Returns each changed node with its text before and after."),
		mcp.WithString("find",
			mcp.Required(),
			mcp.Description("Text to find. Matched literally unless useRegex is true."),
		),
		mcp.WithString("replace",
			mcp.Description("Replacement text (default empty). With useRegex, $1 etc. refer to capture groups."),
		),
		mcp.WithString("nodeId",
			mcp.Description("Optional root node ID, colon format. Defaults to the current page."),
		),
		mcp.WithBoolean("useRegex",
			mcp.Description("Treat find as a JavaScript regular expression (default false)"),
		),
		mcp.WithString("regexFlags",
			mcp.Description("JavaScript regex flags when useRegex is true (default 'g'). Include 'g' to replace every match."),
		),
	), makeEditHandler(node, "find_replace_text", "find", "replace", "nodeId", "useRegex", "regexFlags"))

	s.AddTool(mcp.NewTool("import_image",
		mcp.WithDescription("Place an image in Figma. Creates a rectangle filled with the image inside parentId (or the current page); if parentId is a shape such as a rectangle, or the screen layer of a device mockup instance (an ID like I1:2;3:4), fills that shape instead. Pass a local file as imagePath; imageData takes base64 or a URL under "+imageServerOrigin+"/."),
		mcp.WithString("imagePath",
			mcp.Description("Local PNG, JPEG or GIF file, read by the server: relative to its working directory, or absolute inside the working directory or the OS temp dir (/tmp). Use this or imageData."),
		),
		mcp.WithString("imageData",
			mcp.Description("Base64 image (PNG, JPG or GIF; a data: prefix is allowed) or a URL under "+imageServerOrigin+"/ (that server must send Access-Control-Allow-Origin). Use this or imagePath."),
		),
		mcp.WithString("parentId",
			mcp.Description("Optional parent frame, or a shape to fill, colon format. Defaults to the current page."),
		),
		mcp.WithString("name",
			mcp.Description("Name of the new rectangle (default 'Image')"),
		),
		mcp.WithNumber("x", mcp.Description("X position of the new rectangle (default 0)")),
		mcp.WithNumber("y", mcp.Description("Y position of the new rectangle (default 0)")),
		mcp.WithNumber("width", mcp.Description("Width of the new rectangle (default 200)")),
		mcp.WithNumber("height", mcp.Description("Height of the new rectangle (default 200)")),
		mcp.WithString("scaleMode",
			mcp.Description("How the image fits: FILL (default), FIT, CROP, or TILE"),
		),
	), importImageHandler(node))

	s.AddTool(mcp.NewTool("set_text_style",
		mcp.WithDescription("Change the font family, style and/or size of a whole TEXT node. Loads the node's current fonts and the new one first; a font that is not installed is refused with the styles that are. Omitted fields keep their value; fontFamily is required when the node mixes several families."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("TEXT node ID in colon format e.g. '4029:12345'"),
		),
		mcp.WithString("fontFamily", mcp.Description("Font family, e.g. 'SF Pro Display'")),
		mcp.WithString("fontStyle", mcp.Description("Font style as Figma names it, e.g. 'Bold', 'Medium', 'Regular'")),
		mcp.WithNumber("fontSize", mcp.Description("Font size in px, greater than 0")),
	), makeEditHandler(node, "set_text_style", "nodeId", "fontFamily", "fontStyle", "fontSize"))

	s.AddTool(mcp.NewTool("delete_nodes",
		mcp.WithDescription("Delete nodes. Every ID is checked first (it exists, is not a page or the document, and is not a layer inside an instance), so nothing is deleted when one fails; one Cmd+Z restores them all. Returns the id, name and type of each deleted node."),
		mcp.WithArray("nodeIds",
			mcp.Required(),
			mcp.Description("Node IDs to delete, colon format e.g. ['4029:12345']. Each ID at most once. A node listed with its parent is deleted with the parent."),
		),
	), makeEditHandler(node, "delete_nodes", "nodeIds"))

	s.AddTool(mcp.NewTool("duplicate_nodes",
		mcp.WithDescription("Duplicate nodes like Cmd+D: each copy goes into the same parent, just above its original in the layer list, at the same position and with the same name. Optionally move every copy into parentId and/or shift it by offsetX/offsetY (ignored inside auto-layout). All inputs are checked before anything is copied; one Cmd+Z undoes the whole call. Returns each copy's id; use get_node to get the IDs of its children."),
		mcp.WithArray("nodeIds",
			mcp.Required(),
			mcp.Description("Node IDs to duplicate, colon format e.g. ['4029:12345']. Each ID at most once. A PAGE duplicates as a new page (no parentId or offset allowed)."),
		),
		mcp.WithString("parentId",
			mcp.Description("Optional PAGE, FRAME, GROUP, SECTION or COMPONENT to append the copies to, colon format. Copies keep their x/y, now relative to this parent."),
		),
		mcp.WithNumber("offsetX", mcp.Description("Optional horizontal shift of each copy (default 0)")),
		mcp.WithNumber("offsetY", mcp.Description("Optional vertical shift of each copy (default 0)")),
	), makeEditHandler(node, "duplicate_nodes", "nodeIds", "parentId", "offsetX", "offsetY"))

	s.AddTool(mcp.NewTool("create_section",
		mcp.WithDescription("Create a section (the canvas container made with Shift+S). Without nodeIds it is an empty section at x/y with width/height. With nodeIds it works like Wrap in section: the nodes move into the new section without changing where they sit on the canvas, and the section is sized to their bounds plus padding unless x/y/width/height are given. All inputs are checked before anything changes; one Cmd+Z undoes the whole call. Returns the section's id and bounds."),
		mcp.WithString("name", mcp.Description("Name of the new section (default 'Section')")),
		mcp.WithArray("nodeIds",
			mcp.Description("Optional node IDs to move into the section, colon format e.g. ['4029:12345']. Each ID at most once."),
		),
		mcp.WithString("parentId",
			mcp.Description("Optional PAGE or SECTION to create the section in, colon format (default: the current page). Figma allows sections only there."),
		),
		mcp.WithNumber("x", mcp.Description("X position relative to the parent (default 0, or the nodes' bounds minus padding)")),
		mcp.WithNumber("y", mcp.Description("Y position relative to the parent (default 0, or the nodes' bounds minus padding)")),
		mcp.WithNumber("width", mcp.Description("Width (default 400, or the nodes' bounds plus padding)")),
		mcp.WithNumber("height", mcp.Description("Height (default 400, or the nodes' bounds plus padding)")),
		mcp.WithNumber("padding", mcp.Description("Space around nodeIds when the section is sized to them (default 80)")),
	), makeEditHandler(node, "create_section", "name", "nodeIds", "parentId", "x", "y", "width", "height", "padding"))

	s.AddTool(mcp.NewTool("move_nodes",
		mcp.WithDescription("Move nodes (sections included) on the canvas and/or into another parent, like dragging them in the layers panel. parentId moves each node into that parent while keeping its position on the canvas (across pages it keeps its x/y). Then x/y place a single node at that position relative to its parent, or offsetX/offsetY shift every node. Positions are ignored inside auto-layout. Keeping the canvas place assumes the old and new parents are not rotated; inside a rotated frame the node can land elsewhere. All inputs are checked before anything changes; if Figma refuses a step, the nodes already moved go back (the error names any whose old group Figma deleted when it was emptied). One Cmd+Z undoes the whole call."),
		mcp.WithArray("nodeIds",
			mcp.Required(),
			mcp.Description("Node IDs to move, colon format e.g. ['4029:12345']. Each ID at most once."),
		),
		mcp.WithString("parentId",
			mcp.Description("Optional PAGE, FRAME, GROUP, SECTION or COMPONENT to move the nodes into, colon format. A section may only go into a PAGE or SECTION."),
		),
		mcp.WithNumber("x", mcp.Description("New x relative to the parent (for a GROUP parent, relative to the group's own parent); only with exactly one node, not with offsetX")),
		mcp.WithNumber("y", mcp.Description("New y relative to the parent (for a GROUP parent, relative to the group's own parent); only with exactly one node, not with offsetY")),
		mcp.WithNumber("offsetX", mcp.Description("Horizontal shift of each node")),
		mcp.WithNumber("offsetY", mcp.Description("Vertical shift of each node")),
	), makeEditHandler(node, "move_nodes", "nodeIds", "parentId", "x", "y", "offsetX", "offsetY"))

	s.AddTool(mcp.NewTool("create_frame",
		mcp.WithDescription("Create a frame (a container with a fill, corner radius and clipping) with an explicit size. Goes into parentId, or the current page. fills, if omitted, keep Figma's default (white); pass [] for none. "+paintHelp+" Inputs are checked before anything is created; one Cmd+Z undoes the call. Returns the frame's id, name, type, parentId and bounds."),
		mcp.WithString("parentId",
			mcp.Description("Optional PAGE, FRAME, SECTION, GROUP or COMPONENT to create the frame in, colon format (default: the current page)."),
		),
		mcp.WithString("name", mcp.Description("Name of the new frame (default 'Frame')")),
		mcp.WithNumber("x", mcp.Description("X position relative to the parent (default 0)")),
		mcp.WithNumber("y", mcp.Description("Y position relative to the parent (default 0)")),
		mcp.WithNumber("width", mcp.Required(), mcp.Description("Width in px, greater than 0")),
		mcp.WithNumber("height", mcp.Required(), mcp.Description("Height in px, greater than 0")),
		mcp.WithArray("fills", mcp.Description("Array of paints, e.g. [{\"type\":\"GRADIENT_LINEAR\",\"angle\":90,\"stops\":[{\"color\":\"#0B1020\",\"position\":0},{\"color\":\"#2A3F8F\",\"position\":1}]}]. [] clears the fills.")),
		mcp.WithNumber("cornerRadius", mcp.Description("Corner radius in px, 0 or more")),
		mcp.WithBoolean("clipsContent", mcp.Description("Clip children to the frame (default true)")),
	), makeEditHandler(node, "create_frame", "parentId", "name", "x", "y", "width", "height", "fills", "cornerRadius", "clipsContent"))

	s.AddTool(mcp.NewTool("create_shape",
		mcp.WithDescription("Create a rectangle, an ellipse or a vector path. Goes into parentId, or the current page. A RECTANGLE or ELLIPSE needs width and height. A VECTOR takes SVG path data in path (any commands, relative or absolute, arcs included, e.g. an icon's <path d>); its bounding box is placed at x, y, and width and/or height scale it (one alone keeps the proportions; neither keeps the path's own size). Unset properties keep Figma's defaults; pass fills [] or strokes [] for none. "+paintHelp+" "+effectHelp+" Inputs are checked before anything is created; one Cmd+Z undoes the call. Returns the shape's id, name, type, parentId and bounds."),
		mcp.WithString("shape", mcp.Required(), mcp.Description("RECTANGLE, ELLIPSE or VECTOR")),
		mcp.WithString("parentId",
			mcp.Description("Optional PAGE, FRAME, SECTION, GROUP or COMPONENT to create the shape in, colon format (default: the current page)."),
		),
		mcp.WithString("name", mcp.Description("Name of the new shape (default 'Rectangle', 'Ellipse' or 'Vector')")),
		mcp.WithNumber("x", mcp.Description("X position relative to the parent (default 0)")),
		mcp.WithNumber("y", mcp.Description("Y position relative to the parent (default 0)")),
		mcp.WithNumber("width", mcp.Description("Width in px, greater than 0; required for RECTANGLE and ELLIPSE, optional for VECTOR")),
		mcp.WithNumber("height", mcp.Description("Height in px, greater than 0; required for RECTANGLE and ELLIPSE, optional for VECTOR")),
		mcp.WithString("path", mcp.Description("VECTOR only: SVG path data, e.g. 'M0 0 L10 0 L5 8 Z' or 'M12 2a10 10 0 1 0 0 20a10 10 0 1 0 0-20z'. Several subpaths may share one path.")),
		mcp.WithString("windingRule", mcp.Description("VECTOR only: NONZERO (default) or EVENODD, how overlapping subpaths fill (EVENODD cuts holes like SVG fill-rule=evenodd)")),
		mcp.WithArray("fills", mcp.Description("Array of paints; [] clears the fills.")),
		mcp.WithArray("strokes", mcp.Description("Array of paints for the outline; [] for none.")),
		mcp.WithNumber("strokeWeight", mcp.Description("Stroke width in px, 0 or more; needs strokes")),
		mcp.WithNumber("cornerRadius", mcp.Description("Corner radius in px, 0 or more; RECTANGLE only")),
		mcp.WithNumber("opacity", mcp.Description("Layer opacity from 0 to 1")),
		mcp.WithArray("effects", mcp.Description("Array of effects, e.g. [{\"type\":\"DROP_SHADOW\",\"color\":\"#00000040\",\"offsetX\":0,\"offsetY\":24,\"radius\":48}]. [] clears the effects.")),
	), makeEditHandler(node, "create_shape", "shape", "parentId", "name", "x", "y", "width", "height", "path", "windingRule", "fills", "strokes", "strokeWeight", "cornerRadius", "opacity", "effects"))

	s.AddTool(mcp.NewTool("create_text",
		mcp.WithDescription("Create a text layer. Loads the font first; a font that is not installed is refused with the styles of that family that are (nothing is created). Without width the text is one line of auto width; with width it is fixed-width, auto-height and wraps. Goes into parentId, or the current page. "+paintHelp+" Inputs are checked before anything is created; one Cmd+Z undoes the call. Returns the text layer's id, name, type, parentId and bounds."),
		mcp.WithString("text", mcp.Required(), mcp.Description("The characters; a newline starts a new line")),
		mcp.WithNumber("fontSize", mcp.Required(), mcp.Description("Font size in px, greater than 0")),
		mcp.WithString("fontFamily", mcp.Description("Font family (default 'Inter')")),
		mcp.WithString("fontStyle", mcp.Description("Font style as Figma names it, e.g. 'Regular', 'Medium', 'Bold' (default 'Regular')")),
		mcp.WithString("parentId",
			mcp.Description("Optional PAGE, FRAME, SECTION, GROUP or COMPONENT to create the text in, colon format (default: the current page)."),
		),
		mcp.WithString("name", mcp.Description("Layer name (default: Figma names it after the text)")),
		mcp.WithNumber("x", mcp.Description("X position relative to the parent (default 0)")),
		mcp.WithNumber("y", mcp.Description("Y position relative to the parent (default 0)")),
		mcp.WithArray("fills", mcp.Description("Array of paints for the text colour (default black: [{\"type\":\"SOLID\",\"color\":\"#000000\"}]).")),
		mcp.WithString("textAlignHorizontal", mcp.Description("LEFT, CENTER or RIGHT")),
		mcp.WithNumber("width", mcp.Description("Fixed width in px, greater than 0; the text wraps and the height follows. Omit for auto width.")),
		mcp.WithNumber("lineHeight", mcp.Description("Line height in px, greater than 0")),
		mcp.WithNumber("letterSpacing", mcp.Description("Letter spacing in px (may be negative)")),
	), makeEditHandler(node, "create_text", "text", "fontSize", "fontFamily", "fontStyle", "parentId", "name", "x", "y", "fills", "textAlignHorizontal", "width", "lineHeight", "letterSpacing"))

	s.AddTool(mcp.NewTool("update_node",
		mcp.WithDescription("Change properties of one node (frame, shape, text, instance, group, section): any of name, position, size, scale, fills, strokes, strokeWeight, cornerRadius, opacity, effects, visible and rotation. Every field is checked before anything changes: a field the node type does not support (fills on a GROUP, cornerRadius on an ELLIPSE) is refused with the node type and nothing is applied, and if Figma refuses a step the earlier ones are put back. One Cmd+Z undoes the call. Use scale, not width/height, to resize an instance such as a device mockup proportionally. width/height resize like dragging a handle. Layers inside an instance may be edited too (their paints are overridable); Figma decides whether it accepts their geometry. "+paintHelp+" "+effectHelp+" Returns the node's id, name, type, parentId, bounds and the list of updated fields."),
		mcp.WithString("nodeId",
			mcp.Required(),
			mcp.Description("Node ID in colon format e.g. '4029:12345', or a layer inside an instance e.g. 'I1:2;3:4'. Not a page."),
		),
		mcp.WithString("name", mcp.Description("New layer name, not empty")),
		mcp.WithNumber("x", mcp.Description("New x relative to the parent")),
		mcp.WithNumber("y", mcp.Description("New y relative to the parent")),
		mcp.WithNumber("width", mcp.Description("New width in px, greater than 0 (a text layer then wraps and keeps its height automatic)")),
		mcp.WithNumber("height", mcp.Description("New height in px, greater than 0")),
		mcp.WithNumber("scale", mcp.Description("Factor greater than 0 for Figma's rescale: size, stroke, corner radius and children scale together from the top-left. Not with width or height.")),
		mcp.WithArray("fills", mcp.Description("Array of paints; [] clears the fills.")),
		mcp.WithArray("strokes", mcp.Description("Array of paints for the outline; [] clears it.")),
		mcp.WithNumber("strokeWeight", mcp.Description("Stroke width in px, 0 or more")),
		mcp.WithNumber("cornerRadius", mcp.Description("Corner radius in px, 0 or more (not for an ELLIPSE)")),
		mcp.WithNumber("opacity", mcp.Description("Layer opacity from 0 to 1")),
		mcp.WithArray("effects", mcp.Description("Array of effects; [] clears the effects.")),
		mcp.WithBoolean("visible", mcp.Description("Show or hide the layer")),
		mcp.WithNumber("rotation", mcp.Description("Rotation in degrees, as Figma's rotation property")),
	), makeEditHandler(node, "update_node", "nodeId", "name", "x", "y", "width", "height", "scale", "fills", "strokes", "strokeWeight", "cornerRadius", "opacity", "effects", "visible", "rotation"))
}

// RegisterPrompts registers MCP prompts on the server.
func RegisterPrompts(s *server.MCPServer) {
	s.AddPrompt(mcp.NewPrompt("read_design_strategy",
		mcp.WithPromptDescription("Best practices for reading Figma designs with figma-mcp-go"),
	), func(ctx context.Context, req mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		return mcp.NewGetPromptResult(
			"Best practices for reading Figma designs",
			[]mcp.PromptMessage{
				mcp.NewPromptMessage(
					mcp.RoleUser,
					mcp.NewTextContent(`To effectively read a Figma design with figma-mcp-go:

1. Start with get_metadata — understand file name, pages, and current page
2. Use get_design_context (depth=2) for a summary of the current selection or page
3. Drill into specific nodes with get_node or get_nodes_info (prefer batch over single calls)
4. For text-heavy components, use scan_text_nodes to collect all copy at once
5. Use scan_nodes_by_types to find all FRAME/COMPONENT/INSTANCE nodes in a subtree
6. Call get_styles and get_variable_defs once per session to understand the design system
7. Call get_screenshot last and only when visual confirmation is needed — it is expensive; save_screenshots writes images to disk instead
8. Node IDs use colon format: 4029:12345 — never use hyphens
9. get_design_context is more token-efficient than get_document for large files
10. get_local_components lists all components — use with get_node to inspect internals`),
				),
			},
		), nil
	})
}

// ── Helpers ──────────────────────────────────────────────────────────────────

// makeHandler creates a simple tool handler with no parameters.
func makeHandler(node *Node, command string, nodeIDs []string, params map[string]interface{}) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		resp, err := node.Send(ctx, command, nodeIDs, params)
		return renderResponse(resp, err)
	}
}

// makeEditHandler forwards the named arguments as params. It validates them
// first, so bad input never reaches the plugin even when this process is the
// leader (the leader's /rpc validation only covers follower calls).
func makeEditHandler(node *Node, command string, keys ...string) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		params := map[string]interface{}{}
		for _, k := range keys {
			if v, ok := req.Params.Arguments[k]; ok && v != nil {
				params[k] = v
			}
		}
		if msg := ValidateRPC(command, nil, params); msg != "" {
			return mcp.NewToolResultError(msg), nil
		}
		resp, err := node.Send(ctx, command, nil, params)
		return renderResponse(resp, err)
	}
}

// importImageHandler reads imagePath into imageData here, in the process that
// received the call, then forwards like makeEditHandler.
func importImageHandler(node *Node) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	keys := []string{"imageData", "imagePath", "parentId", "name", "x", "y", "width", "height", "scaleMode"}
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		params := map[string]interface{}{}
		for _, k := range keys {
			if v, ok := req.Params.Arguments[k]; ok && v != nil {
				params[k] = v
			}
		}
		if msg := ValidateRPC("import_image", nil, params); msg != "" {
			return mcp.NewToolResultError(msg), nil
		}
		if p, ok := params["imagePath"].(string); ok {
			workDir, err := os.Getwd()
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("working directory: %v", err)), nil
			}
			data, err := loadImagePath(p, workDir)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			delete(params, "imagePath")
			params["imageData"] = data
		}
		resp, err := node.Send(ctx, "import_image", nil, params)
		return renderResponse(resp, err)
	}
}

// renderResponse converts a BridgeResponse into an MCP tool result.
func renderResponse(resp BridgeResponse, err error) (*mcp.CallToolResult, error) {
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if resp.Error != "" {
		return mcp.NewToolResultError(resp.Error), nil
	}
	text, err := json.Marshal(resp.Data)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("marshal response: %v", err)), nil
	}
	return mcp.NewToolResultText(string(text)), nil
}

// toStringSlice converts []interface{} to []string.
func toStringSlice(raw []interface{}) []string {
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// ── save_screenshots ─────────────────────────────────────────────────────────

type saveItem struct {
	NodeID     string `json:"nodeId"`
	OutputPath string `json:"outputPath"`
	Format     string `json:"format,omitempty"`
	Scale      float64 `json:"scale,omitempty"`
	Overwrite  bool    `json:"overwrite,omitempty"`
}

type saveResult struct {
	Index        int     `json:"index"`
	NodeID       string  `json:"nodeId"`
	NodeName     string  `json:"nodeName,omitempty"`
	OutputPath   string  `json:"outputPath"`
	Format       string  `json:"format,omitempty"`
	Width        float64 `json:"width,omitempty"`
	Height       float64 `json:"height,omitempty"`
	BytesWritten int     `json:"bytesWritten,omitempty"`
	Success      bool    `json:"success"`
	Error        string  `json:"error,omitempty"`
}

func executeSaveScreenshots(ctx context.Context, node *Node, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	rawItems, _ := req.Params.Arguments["items"].([]interface{})
	defaultFormat, _ := req.Params.Arguments["format"].(string)
	defaultScale, _ := req.Params.Arguments["scale"].(float64)

	workDir, err := os.Getwd()
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("getwd: %v", err)), nil
	}

	results := make([]saveResult, 0, len(rawItems))
	succeeded, failed := 0, 0

	for i, rawItem := range rawItems {
		item, err := parseSaveItem(rawItem)
		if err != nil {
			results = append(results, saveResult{Index: i, Error: err.Error()})
			failed++
			continue
		}

		r := saveScreenshotItem(ctx, node, item, i, workDir, defaultFormat, defaultScale)
		results = append(results, r)
		if r.Success {
			succeeded++
		} else {
			failed++
		}
	}

	out, _ := json.Marshal(map[string]interface{}{
		"total":     len(results),
		"succeeded": succeeded,
		"failed":    failed,
		"hasErrors": failed > 0,
		"results":   results,
	})
	return mcp.NewToolResultText(string(out)), nil
}

func saveScreenshotItem(ctx context.Context, node *Node, item saveItem, index int, workDir, defaultFormat string, defaultScale float64) saveResult {
	resolvedPath, err := resolveOutputPath(item.OutputPath, workDir)
	if err != nil {
		return saveResult{Index: index, NodeID: item.NodeID, OutputPath: item.OutputPath, Error: err.Error()}
	}

	format := coalesce(item.Format, defaultFormat)
	inferredFormat := inferFormat(resolvedPath)
	if format == "" {
		format = inferredFormat
	}
	if format == "" {
		format = "PNG"
	}
	if inferredFormat != "" && format != inferredFormat {
		return saveResult{Index: index, NodeID: item.NodeID, OutputPath: resolvedPath,
			Error: fmt.Sprintf("format %s conflicts with file extension %s", format, inferredFormat)}
	}

	scale := item.Scale
	if scale <= 0 {
		scale = defaultScale
	}

	params := map[string]interface{}{"format": format}
	if scale > 0 {
		params["scale"] = scale
	}

	resp, err := node.Send(ctx, "get_screenshot", []string{item.NodeID}, params)
	if err != nil {
		return saveResult{Index: index, NodeID: item.NodeID, OutputPath: resolvedPath, Error: err.Error()}
	}
	if resp.Error != "" {
		return saveResult{Index: index, NodeID: item.NodeID, OutputPath: resolvedPath, Error: resp.Error}
	}

	export, err := extractScreenshotExport(resp.Data)
	if err != nil {
		return saveResult{Index: index, NodeID: item.NodeID, OutputPath: resolvedPath, Error: err.Error()}
	}

	bytes, err := writeBase64(export.Base64, resolvedPath, item.Overwrite)
	if err != nil {
		return saveResult{Index: index, NodeID: item.NodeID, OutputPath: resolvedPath, Error: err.Error()}
	}

	return saveResult{
		Index:        index,
		NodeID:       export.NodeID,
		NodeName:     export.NodeName,
		OutputPath:   resolvedPath,
		Format:       format,
		Width:        export.Width,
		Height:       export.Height,
		BytesWritten: bytes,
		Success:      true,
	}
}

type screenshotExport struct {
	NodeID   string  `json:"nodeId"`
	NodeName string  `json:"nodeName"`
	Base64   string  `json:"base64"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
}

func extractScreenshotExport(data interface{}) (screenshotExport, error) {
	b, err := json.Marshal(data)
	if err != nil {
		return screenshotExport{}, err
	}
	var wrapper struct {
		Exports []screenshotExport `json:"exports"`
	}
	if err := json.Unmarshal(b, &wrapper); err != nil {
		return screenshotExport{}, err
	}
	if len(wrapper.Exports) == 0 {
		return screenshotExport{}, errors.New("no screenshot export returned by plugin")
	}
	return wrapper.Exports[0], nil
}

func writeBase64(b64, outputPath string, overwrite bool) (int, error) {
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return 0, fmt.Errorf("base64 decode: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0755); err != nil {
		return 0, fmt.Errorf("mkdir: %w", err)
	}
	flags := os.O_WRONLY | os.O_CREATE
	if overwrite {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_EXCL
	}
	f, err := os.OpenFile(outputPath, flags, 0644)
	if err != nil {
		if os.IsExist(err) {
			return 0, fmt.Errorf("file already exists at outputPath: %s (set overwrite to true to replace it)", outputPath)
		}
		return 0, err
	}
	defer f.Close()
	n, err := f.Write(data)
	return n, err
}

// resolveOutputPath turns an outputPath into the file to write.
//
// A relative path is joined to workDir and must stay inside it. An absolute path
// is used as-is, but only when it lies inside workDir or the OS temp dir, so a
// scratch export can go to /tmp without being rewritten under the project, and
// the tool still cannot write anywhere on the disk.
func resolveOutputPath(outputPath, workDir string) (string, error) {
	return resolveAllowedPath(outputPath, workDir, "outputPath")
}

// resolveAllowedPath applies the outputPath rule to any local path argument;
// label names the argument in error messages.
func resolveAllowedPath(p, workDir, label string) (string, error) {
	if !filepath.IsAbs(p) {
		resolved := filepath.Join(workDir, p)
		if !isInside(workDir, resolved) {
			return "", fmt.Errorf("%s must be inside the working directory: %s", label, workDir)
		}
		return resolved, nil
	}

	resolved := filepath.Clean(p)
	target := canonicalPath(resolved)
	roots := allowedAbsoluteRoots(workDir)
	for _, root := range roots {
		if isInside(canonicalPath(root), target) {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("absolute %s %s is outside the allowed roots: %s", label, p, strings.Join(roots, ", "))
}

// allowedAbsoluteRoots lists where an absolute outputPath may point: the working
// directory and the OS temp dir (plus /tmp and /private/tmp on macOS, where
// os.TempDir is a /var/folders path that agents rarely use).
func allowedAbsoluteRoots(workDir string) []string {
	roots := []string{workDir, os.TempDir()}
	if runtime.GOOS == "darwin" {
		roots = append(roots, "/tmp", "/private/tmp")
	}
	seen := make(map[string]bool, len(roots))
	unique := roots[:0]
	for _, r := range roots {
		r = filepath.Clean(r)
		if !seen[r] {
			seen[r] = true
			unique = append(unique, r)
		}
	}
	return unique
}

// isInside reports whether path is root or below it, by path elements (so
// /a/proj-evil is not inside /a/proj).
func isInside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// canonicalPath resolves symlinks in the longest existing prefix of path and
// appends the rest unchanged, so a file that does not exist yet still compares
// correctly (/tmp vs /private/tmp, /var vs /private/var) and a symlink inside an
// allowed root cannot lead out of it.
func canonicalPath(path string) string {
	path = filepath.Clean(path)
	var rest []string
	for p := path; ; p = filepath.Dir(p) {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			parts := append([]string{real}, rest...)
			return filepath.Join(parts...)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return path
		}
		rest = append([]string{filepath.Base(p)}, rest...)
	}
}

func inferFormat(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "PNG"
	case ".svg":
		return "SVG"
	case ".jpg", ".jpeg":
		return "JPG"
	case ".pdf":
		return "PDF"
	}
	return ""
}

func parseSaveItem(raw interface{}) (saveItem, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return saveItem{}, err
	}
	var item saveItem
	if err := json.Unmarshal(b, &item); err != nil {
		return saveItem{}, err
	}
	return item, nil
}

func coalesce(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
