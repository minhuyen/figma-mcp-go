package internal

import (
	"strings"
	"testing"
)

func TestValidateRPCWriteTools(t *testing.T) {
	cases := []struct {
		name    string
		tool    string
		params  map[string]interface{}
		wantErr string // substring; "" means valid
	}{
		{"set_text ok", "set_text", map[string]interface{}{"nodeId": "1:2", "text": "Hi"}, ""},
		{"set_text empty text ok", "set_text", map[string]interface{}{"nodeId": "1:2", "text": ""}, ""},
		{"set_text missing nodeId", "set_text", map[string]interface{}{"text": "Hi"}, "nodeId is required"},
		{"set_text bad nodeId", "set_text", map[string]interface{}{"nodeId": "1-2", "text": "Hi"}, "colon format"},
		{"set_text missing text", "set_text", map[string]interface{}{"nodeId": "1:2"}, "text is required"},

		{"find_replace ok on page", "find_replace_text", map[string]interface{}{"find": "a", "replace": "b"}, ""},
		{"find_replace ok in node", "find_replace_text", map[string]interface{}{"find": "a", "nodeId": "1:2"}, ""},
		{"find_replace missing find", "find_replace_text", map[string]interface{}{"replace": "b"}, "find is required"},
		{"find_replace empty find", "find_replace_text", map[string]interface{}{"find": ""}, "find is required"},
		{"find_replace bad nodeId", "find_replace_text", map[string]interface{}{"find": "a", "nodeId": "x"}, "colon format"},
		{"find_replace bad flags", "find_replace_text", map[string]interface{}{"find": "a", "useRegex": true, "regexFlags": "gz"}, "regexFlags"},
		{"find_replace good flags", "find_replace_text", map[string]interface{}{"find": "a", "useRegex": true, "regexFlags": "gi"}, ""},

		{"import base64 ok", "import_image", map[string]interface{}{"imageData": "iVBORw0KGgo="}, ""},
		{"import localhost url ok", "import_image", map[string]interface{}{"imageData": "http://localhost:8765/a.png"}, ""},
		{"import other url", "import_image", map[string]interface{}{"imageData": "https://example.com/a.png"}, "http://localhost:8765"},
		{"import missing data", "import_image", map[string]interface{}{}, "imageData is required"},
		{"import bad parentId", "import_image", map[string]interface{}{"imageData": "AAAA", "parentId": "p"}, "colon format"},
		{"import bad scaleMode", "import_image", map[string]interface{}{"imageData": "AAAA", "scaleMode": "STRETCH"}, "scaleMode"},
		{"import bad width", "import_image", map[string]interface{}{"imageData": "AAAA", "width": float64(0)}, "width"},
		{"save_screenshots ok", "save_screenshots", map[string]interface{}{"items": []interface{}{map[string]interface{}{"nodeId": "1:2", "outputPath": "a.png"}}}, ""},
		{"save_screenshots overwrite ok", "save_screenshots", map[string]interface{}{"items": []interface{}{map[string]interface{}{"nodeId": "1:2", "outputPath": "a.png", "overwrite": true}}}, ""},
		{"save_screenshots overwrite not bool", "save_screenshots", map[string]interface{}{"items": []interface{}{map[string]interface{}{"nodeId": "1:2", "outputPath": "a.png", "overwrite": "yes"}}}, "overwrite"},
		{"duplicate ok", "duplicate_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2", "3:4"}}, ""},
		{"duplicate with placement ok", "duplicate_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2"}, "parentId": "5:6", "offsetX": float64(-20), "offsetY": float64(40)}, ""},
		{"duplicate missing nodeIds", "duplicate_nodes", map[string]interface{}{}, "nodeIds"},
		{"duplicate empty nodeIds", "duplicate_nodes", map[string]interface{}{"nodeIds": []interface{}{}}, "nodeIds"},
		{"duplicate non-string nodeId", "duplicate_nodes", map[string]interface{}{"nodeIds": []interface{}{float64(1)}}, "nodeIds[0]"},
		{"duplicate bad nodeId", "duplicate_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2", "1-3"}}, "colon format"},
		{"duplicate repeated nodeId", "duplicate_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2", "1:2"}}, "more than once"},
		{"duplicate bad parentId", "duplicate_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2"}, "parentId": "p"}, "colon format"},
		{"duplicate non-number offset", "duplicate_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2"}, "offsetX": "10"}, "offsetX"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ValidateRPC(c.tool, nil, c.params)
			if c.wantErr == "" {
				if got != "" {
					t.Fatalf("want valid, got error %q", got)
				}
				return
			}
			if !strings.Contains(got, c.wantErr) {
				t.Fatalf("want error containing %q, got %q", c.wantErr, got)
			}
		})
	}
}
