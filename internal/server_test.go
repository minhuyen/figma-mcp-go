package internal

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNewServerSendsInstructionsOnInitialize(t *testing.T) {
	s := NewServer("dev", NewNode(0, testToken))
	out := call(t, s, "initialize", map[string]interface{}{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]interface{}{},
		"clientInfo":      map[string]interface{}{"name": "test", "version": "0"},
	})
	raw, _ := json.Marshal(out)
	for _, want := range []string{`"instructions"`, "save_screenshots", "top-level", "imagePath", "create_frame", "update_node"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("initialize result lacks %s: %s", want, raw)
		}
	}
}

func TestNewServerRegistersToolsAndPrompts(t *testing.T) {
	s := NewServer("dev", NewNode(0, testToken))
	tools, _ := json.Marshal(call(t, s, "tools/list", map[string]interface{}{}))
	if !strings.Contains(string(tools), `"name":"import_image"`) {
		t.Errorf("tools/list lacks import_image")
	}
	prompts, _ := json.Marshal(call(t, s, "prompts/list", map[string]interface{}{}))
	if !strings.Contains(string(prompts), "read_design_strategy") {
		t.Errorf("prompts/list lacks read_design_strategy")
	}
}
