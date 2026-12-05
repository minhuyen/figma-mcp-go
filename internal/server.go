package internal

import "github.com/mark3labs/mcp-go/server"

// Instructions reach the client on initialize and sit in the agent's context for
// the whole session, so they hold only what the tool descriptions cannot: how
// the tools combine. Keep them short.
const Instructions = `figma-mcp-go reads and edits the Figma file open in Figma Desktop, through its plugin.

- Before placing new nodes on a page, look at the page's top-level nodes (get_design_context) and choose empty canvas: pages often hold rows of sections that sit close together. Group new frames with create_section and reposition with move_nodes.
- Export images with save_screenshots, which writes files and returns metadata. get_screenshot returns base64 inline and suits one small node.
- Put a local image into a frame or a device mockup's screen with import_image and imagePath.
- To build a layout from scratch, create_frame (a gradient goes in fills), then create_shape and create_text inside it with parentId; fix anything afterwards with update_node. Resize an instance such as a device mockup with update_node scale, which keeps its proportions. Colors are hex strings; a linear gradient angle of 0 runs left to right, 90 top to bottom.
- Node IDs use colon format (4029:12345); a layer inside an instance looks like I1:2;3:4.`

// NewServer builds the MCP server with every tool and prompt registered.
func NewServer(version string, node *Node) *server.MCPServer {
	s := server.NewMCPServer("figma-mcp-go", version, server.WithInstructions(Instructions))
	RegisterTools(s, node)
	RegisterPrompts(s)
	return s
}
