package internal

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/server"
)

func newTestServer() *server.MCPServer {
	s := server.NewMCPServer("test", "dev")
	RegisterTools(s, NewNode(0, testToken))
	return s
}

func call(t *testing.T, s *server.MCPServer, method string, params interface{}) map[string]interface{} {
	t.Helper()
	msg, _ := json.Marshal(map[string]interface{}{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	raw, _ := json.Marshal(s.HandleMessage(context.Background(), msg))
	var out map[string]interface{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func TestWriteToolsAreRegistered(t *testing.T) {
	out := call(t, newTestServer(), "tools/list", map[string]interface{}{})
	raw, _ := json.Marshal(out)
	for _, name := range []string{"set_text", "find_replace_text", "import_image", "duplicate_nodes", "create_section", "move_nodes", "delete_nodes", "set_text_style", "create_frame", "create_shape", "create_text", "update_node"} {
		if !strings.Contains(string(raw), `"name":"`+name+`"`) {
			t.Errorf("tool %s is not registered", name)
		}
	}
}

// Invalid input is rejected before anything is sent, so no plugin or leader is needed.
func TestWriteToolsRejectInvalidInputLocally(t *testing.T) {
	s := newTestServer()
	cases := map[string]map[string]interface{}{
		"set_text":          {"nodeId": "bad", "text": "x"},
		"find_replace_text": {"find": ""},
		"import_image":      {"imageData": "https://example.com/a.png"},
		"duplicate_nodes":   {"nodeIds": []interface{}{"1-2"}},
		"create_section":    {"width": float64(-1)},
		"move_nodes":        {"nodeIds": []interface{}{"1:2"}},
		"delete_nodes":      {"nodeIds": []interface{}{}},
		"set_text_style":    {"nodeId": "1:2"},
		"create_frame":      {"width": float64(100)},
		"create_shape":      {"shape": "STAR", "width": float64(10), "height": float64(10)},
		"create_text":       {"text": "Hi"},
		"update_node":       {"nodeId": "1:2"},
	}
	for tool, args := range cases {
		out := call(t, s, "tools/call", map[string]interface{}{"name": tool, "arguments": args})
		raw, _ := json.Marshal(out)
		if !strings.Contains(string(raw), `"isError":true`) {
			t.Errorf("%s: want tool error, got %s", tool, raw)
		}
		if strings.Contains(string(raw), "rpc call") || strings.Contains(string(raw), "plugin not connected") {
			t.Errorf("%s: input reached the transport: %s", tool, raw)
		}
	}
}
