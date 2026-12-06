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
		{"import missing data", "import_image", map[string]interface{}{}, "imageData or imagePath is required"},
		{"import path ok", "import_image", map[string]interface{}{"imagePath": "/tmp/a.png"}, ""},
		{"import path not string", "import_image", map[string]interface{}{"imagePath": float64(1)}, "imagePath"},
		{"import data and path", "import_image", map[string]interface{}{"imageData": "AAAA", "imagePath": "/tmp/a.png"}, "not both"},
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

		{"delete ok", "delete_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2", "3:4"}}, ""},
		{"delete missing nodeIds", "delete_nodes", map[string]interface{}{}, "nodeIds"},
		{"delete bad nodeId", "delete_nodes", map[string]interface{}{"nodeIds": []interface{}{"1-2"}}, "colon format"},
		{"delete repeated nodeId", "delete_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2", "1:2"}}, "more than once"},

		{"text_style family and style ok", "set_text_style", map[string]interface{}{"nodeId": "1:2", "fontFamily": "SF Pro Display", "fontStyle": "Bold"}, ""},
		{"text_style size only ok", "set_text_style", map[string]interface{}{"nodeId": "1:2", "fontSize": float64(48)}, ""},
		{"text_style missing nodeId", "set_text_style", map[string]interface{}{"fontSize": float64(48)}, "nodeId is required"},
		{"text_style bad nodeId", "set_text_style", map[string]interface{}{"nodeId": "1-2", "fontSize": float64(48)}, "colon format"},
		{"text_style nothing to change", "set_text_style", map[string]interface{}{"nodeId": "1:2"}, "fontFamily, fontStyle or fontSize"},
		{"text_style family not string", "set_text_style", map[string]interface{}{"nodeId": "1:2", "fontFamily": float64(1)}, "fontFamily"},
		{"text_style empty style", "set_text_style", map[string]interface{}{"nodeId": "1:2", "fontStyle": ""}, "fontStyle"},
		{"text_style zero size", "set_text_style", map[string]interface{}{"nodeId": "1:2", "fontSize": float64(0)}, "fontSize"},
		{"text_style size not number", "set_text_style", map[string]interface{}{"nodeId": "1:2", "fontSize": "48"}, "fontSize"},

		{"create_section empty ok", "create_section", map[string]interface{}{}, ""},
		{"create_section full ok", "create_section", map[string]interface{}{"name": "Flow", "x": float64(-10), "y": float64(20), "width": float64(800), "height": float64(600), "parentId": "1:2"}, ""},
		{"create_section wrap ok", "create_section", map[string]interface{}{"nodeIds": []interface{}{"1:2", "3:4"}, "padding": float64(0)}, ""},
		{"create_section name not string", "create_section", map[string]interface{}{"name": float64(1)}, "name"},
		{"create_section nodeIds not array", "create_section", map[string]interface{}{"nodeIds": "1:2"}, "must be an array"},
		{"create_section bad nodeId", "create_section", map[string]interface{}{"nodeIds": []interface{}{"1-2"}}, "colon format"},
		{"create_section repeated nodeId", "create_section", map[string]interface{}{"nodeIds": []interface{}{"1:2", "1:2"}}, "more than once"},
		{"create_section bad parentId", "create_section", map[string]interface{}{"parentId": "p"}, "colon format"},
		{"create_section non-number x", "create_section", map[string]interface{}{"x": "1"}, "x must be a number"},
		{"create_section zero width", "create_section", map[string]interface{}{"width": float64(0)}, "width"},
		{"create_section negative padding", "create_section", map[string]interface{}{"nodeIds": []interface{}{"1:2"}, "padding": float64(-1)}, "padding"},

		{"move offset ok", "move_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2", "3:4"}, "offsetX": float64(100)}, ""},
		{"move reparent ok", "move_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2", "3:4"}, "parentId": "5:6"}, ""},
		{"move to xy ok", "move_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2"}, "x": float64(0), "y": float64(-50)}, ""},
		{"move missing nodeIds", "move_nodes", map[string]interface{}{"offsetX": float64(1)}, "nodeIds"},
		{"move bad nodeId", "move_nodes", map[string]interface{}{"nodeIds": []interface{}{"x"}, "offsetX": float64(1)}, "colon format"},
		{"move repeated nodeId", "move_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2", "1:2"}, "offsetX": float64(1)}, "more than once"},
		{"move bad parentId", "move_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2"}, "parentId": "p"}, "colon format"},
		{"move nothing to do", "move_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2"}}, "nothing to move"},
		{"move xy with many nodes", "move_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2", "3:4"}, "x": float64(0)}, "exactly one"},
		{"move x with offsetX", "move_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2"}, "x": float64(0), "offsetX": float64(1)}, "not both"},
		{"move non-number offset", "move_nodes", map[string]interface{}{"nodeIds": []interface{}{"1:2"}, "offsetY": "1"}, "offsetY must be a number"},

		{"create_frame ok", "create_frame", map[string]interface{}{"width": float64(3840), "height": float64(1646)}, ""},
		{"create_frame full ok", "create_frame", map[string]interface{}{"name": "Header", "parentId": "1:2", "x": float64(-10), "y": float64(20), "width": float64(3840), "height": float64(1646), "fills": arr{obj{"type": "SOLID", "color": "#112233"}}, "cornerRadius": float64(0), "clipsContent": false}, ""},
		{"create_frame no fills ok", "create_frame", map[string]interface{}{"width": float64(10), "height": float64(10), "fills": arr{}}, ""},
		{"create_frame missing width", "create_frame", map[string]interface{}{"height": float64(10)}, "width is required"},
		{"create_frame missing height", "create_frame", map[string]interface{}{"width": float64(10)}, "height is required"},
		{"create_frame zero width", "create_frame", map[string]interface{}{"width": float64(0), "height": float64(10)}, "width must be greater than 0"},
		{"create_frame width not number", "create_frame", map[string]interface{}{"width": "10", "height": float64(10)}, "width must be a number"},
		{"create_frame name not string", "create_frame", map[string]interface{}{"width": float64(10), "height": float64(10), "name": float64(1)}, "name must be a string"},
		{"create_frame bad parentId", "create_frame", map[string]interface{}{"width": float64(10), "height": float64(10), "parentId": "p"}, "colon format"},
		{"create_frame non-number x", "create_frame", map[string]interface{}{"width": float64(10), "height": float64(10), "x": "1"}, "x must be a number"},
		{"create_frame bad fill", "create_frame", map[string]interface{}{"width": float64(10), "height": float64(10), "fills": arr{obj{"type": "SOLID", "color": "red"}}}, "fills[0].color"},
		{"create_frame negative radius", "create_frame", map[string]interface{}{"width": float64(10), "height": float64(10), "cornerRadius": float64(-1)}, "cornerRadius must be a number of 0 or more"},
		{"create_frame clipsContent not bool", "create_frame", map[string]interface{}{"width": float64(10), "height": float64(10), "clipsContent": "yes"}, "clipsContent must be a boolean"},

		{"create_shape rectangle ok", "create_shape", map[string]interface{}{"shape": "RECTANGLE", "width": float64(100), "height": float64(50), "cornerRadius": float64(12)}, ""},
		{"create_shape ellipse full ok", "create_shape", map[string]interface{}{"shape": "ELLIPSE", "parentId": "1:2", "name": "Glow", "x": float64(1), "y": float64(2), "width": float64(100), "height": float64(100), "fills": arr{obj{"type": "GRADIENT_RADIAL", "stops": arr{obj{"color": "#FFFFFF", "position": float64(0)}, obj{"color": "#FFFFFF00", "position": float64(1)}}}}, "strokes": arr{obj{"type": "SOLID", "color": "#000000"}}, "strokeWeight": float64(2), "opacity": 0.5, "effects": arr{obj{"type": "LAYER_BLUR", "radius": float64(40)}}}, ""},
		{"create_shape missing shape", "create_shape", map[string]interface{}{"width": float64(10), "height": float64(10)}, "shape must be RECTANGLE, ELLIPSE or VECTOR"},
		{"create_shape unknown shape", "create_shape", map[string]interface{}{"shape": "STAR", "width": float64(10), "height": float64(10)}, "shape must be RECTANGLE, ELLIPSE or VECTOR, got: STAR"},
		{"create_shape missing height", "create_shape", map[string]interface{}{"shape": "RECTANGLE", "width": float64(10)}, "height is required"},
		{"create_shape corner radius on ellipse", "create_shape", map[string]interface{}{"shape": "ELLIPSE", "width": float64(10), "height": float64(10), "cornerRadius": float64(4)}, "cornerRadius applies to RECTANGLE only"},
		{"create_shape strokeWeight without strokes", "create_shape", map[string]interface{}{"shape": "RECTANGLE", "width": float64(10), "height": float64(10), "strokeWeight": float64(2)}, "strokeWeight needs strokes"},
		{"create_shape negative strokeWeight", "create_shape", map[string]interface{}{"shape": "RECTANGLE", "width": float64(10), "height": float64(10), "strokes": arr{obj{"type": "SOLID", "color": "#000000"}}, "strokeWeight": float64(-1)}, "strokeWeight must be a number of 0 or more"},
		{"create_shape bad stroke", "create_shape", map[string]interface{}{"shape": "RECTANGLE", "width": float64(10), "height": float64(10), "strokes": arr{obj{"type": "SOLID"}}}, "strokes[0].color"},
		{"create_shape opacity above 1", "create_shape", map[string]interface{}{"shape": "RECTANGLE", "width": float64(10), "height": float64(10), "opacity": float64(2)}, "opacity must be a number from 0 to 1"},
		{"create_shape bad effect", "create_shape", map[string]interface{}{"shape": "RECTANGLE", "width": float64(10), "height": float64(10), "effects": arr{obj{"type": "GLOW"}}}, "effects[0].type"},
		{"create_shape bad parentId", "create_shape", map[string]interface{}{"shape": "RECTANGLE", "width": float64(10), "height": float64(10), "parentId": "x"}, "colon format"},
		{"create_shape vector ok", "create_shape", map[string]interface{}{"shape": "VECTOR", "path": "M0 0 L10 0 L5 8 Z"}, ""},
		{"create_shape vector sized ok", "create_shape", map[string]interface{}{"shape": "VECTOR", "path": "m2 2h20v20z", "width": float64(48), "windingRule": "EVENODD", "strokes": arr{obj{"type": "SOLID", "color": "#000000"}}, "strokeWeight": float64(2)}, ""},
		{"create_shape vector missing path", "create_shape", map[string]interface{}{"shape": "VECTOR"}, "path is required for VECTOR"},
		{"create_shape vector empty path", "create_shape", map[string]interface{}{"shape": "VECTOR", "path": "  "}, "path is required for VECTOR"},
		{"create_shape vector path bad chars", "create_shape", map[string]interface{}{"shape": "VECTOR", "path": "M0 0 X5 5"}, "path may only contain SVG path commands"},
		{"create_shape vector zero width", "create_shape", map[string]interface{}{"shape": "VECTOR", "path": "M0 0 L1 1", "width": float64(0)}, "width must be greater than 0"},
		{"create_shape vector bad winding", "create_shape", map[string]interface{}{"shape": "VECTOR", "path": "M0 0 L1 1", "windingRule": "ODD"}, "windingRule must be NONZERO or EVENODD, got: ODD"},
		{"create_shape vector corner radius", "create_shape", map[string]interface{}{"shape": "VECTOR", "path": "M0 0 L1 1", "cornerRadius": float64(2)}, "cornerRadius applies to RECTANGLE only"},
		{"create_shape path on rectangle", "create_shape", map[string]interface{}{"shape": "RECTANGLE", "width": float64(10), "height": float64(10), "path": "M0 0 L1 1"}, "path applies to VECTOR only"},
		{"create_shape windingRule on ellipse", "create_shape", map[string]interface{}{"shape": "ELLIPSE", "width": float64(10), "height": float64(10), "windingRule": "EVENODD"}, "windingRule applies to VECTOR only"},

		{"create_text ok", "create_text", map[string]interface{}{"text": "Track gold live", "fontSize": float64(160)}, ""},
		{"create_text full ok", "create_text", map[string]interface{}{"text": "Hi", "parentId": "1:2", "name": "Headline", "x": float64(10), "y": float64(20), "fontFamily": "SF Pro Display", "fontStyle": "Bold", "fontSize": float64(96), "fills": arr{obj{"type": "SOLID", "color": "#FFFFFF"}}, "textAlignHorizontal": "CENTER", "width": float64(1200), "lineHeight": float64(104), "letterSpacing": float64(-1.5)}, ""},
		{"create_text empty text ok", "create_text", map[string]interface{}{"text": "", "fontSize": float64(12)}, ""},
		{"create_text missing text", "create_text", map[string]interface{}{"fontSize": float64(12)}, "text is required"},
		{"create_text text not string", "create_text", map[string]interface{}{"text": float64(1), "fontSize": float64(12)}, "text is required"},
		{"create_text missing fontSize", "create_text", map[string]interface{}{"text": "Hi"}, "fontSize is required"},
		{"create_text zero fontSize", "create_text", map[string]interface{}{"text": "Hi", "fontSize": float64(0)}, "fontSize must be a number greater than 0"},
		{"create_text fontSize not number", "create_text", map[string]interface{}{"text": "Hi", "fontSize": "12"}, "fontSize must be a number greater than 0"},
		{"create_text empty fontFamily", "create_text", map[string]interface{}{"text": "Hi", "fontSize": float64(12), "fontFamily": ""}, "fontFamily must be a non-empty string"},
		{"create_text fontStyle not string", "create_text", map[string]interface{}{"text": "Hi", "fontSize": float64(12), "fontStyle": float64(1)}, "fontStyle must be a non-empty string"},
		{"create_text bad align", "create_text", map[string]interface{}{"text": "Hi", "fontSize": float64(12), "textAlignHorizontal": "JUSTIFIED"}, "textAlignHorizontal must be LEFT, CENTER or RIGHT, got: JUSTIFIED"},
		{"create_text zero width", "create_text", map[string]interface{}{"text": "Hi", "fontSize": float64(12), "width": float64(0)}, "width must be greater than 0"},
		{"create_text width not number", "create_text", map[string]interface{}{"text": "Hi", "fontSize": float64(12), "width": "10"}, "width must be a number"},
		{"create_text zero lineHeight", "create_text", map[string]interface{}{"text": "Hi", "fontSize": float64(12), "lineHeight": float64(0)}, "lineHeight must be greater than 0"},
		{"create_text letterSpacing not number", "create_text", map[string]interface{}{"text": "Hi", "fontSize": float64(12), "letterSpacing": "1"}, "letterSpacing must be a number"},
		{"create_text bad fill", "create_text", map[string]interface{}{"text": "Hi", "fontSize": float64(12), "fills": arr{obj{"type": "SOLID", "color": "white"}}}, "fills[0].color"},
		{"create_text bad parentId", "create_text", map[string]interface{}{"text": "Hi", "fontSize": float64(12), "parentId": "p"}, "colon format"},
		{"create_text name not string", "create_text", map[string]interface{}{"text": "Hi", "fontSize": float64(12), "name": float64(1)}, "name must be a string"},
		{"create_text non-number y", "create_text", map[string]interface{}{"text": "Hi", "fontSize": float64(12), "y": "1"}, "y must be a number"},

		{"update_node name ok", "update_node", map[string]interface{}{"nodeId": "1:2", "name": "Hero"}, ""},
		{"update_node layer in instance ok", "update_node", map[string]interface{}{"nodeId": "I33:1361;2381:13006", "fills": arr{obj{"type": "SOLID", "color": "#000000"}}}, ""},
		{"update_node many fields ok", "update_node", map[string]interface{}{"nodeId": "1:2", "name": "Card", "x": float64(1), "y": float64(2), "width": float64(300), "height": float64(200), "fills": arr{}, "strokes": arr{obj{"type": "SOLID", "color": "#000000"}}, "strokeWeight": float64(0), "cornerRadius": float64(8), "opacity": float64(0), "effects": arr{}, "visible": false, "rotation": float64(-15)}, ""},
		{"update_node scale ok", "update_node", map[string]interface{}{"nodeId": "1:2", "scale": 0.5, "x": float64(100)}, ""},
		{"update_node missing nodeId", "update_node", map[string]interface{}{"name": "x"}, "nodeId is required"},
		{"update_node bad nodeId", "update_node", map[string]interface{}{"nodeId": "1-2", "name": "x"}, "colon format"},
		{"update_node nothing to change", "update_node", map[string]interface{}{"nodeId": "1:2"}, "pass at least one of name, x, y, width, height, scale"},
		{"update_node empty name", "update_node", map[string]interface{}{"nodeId": "1:2", "name": ""}, "name must be a non-empty string"},
		{"update_node name not string", "update_node", map[string]interface{}{"nodeId": "1:2", "name": float64(1)}, "name must be a non-empty string"},
		{"update_node x not number", "update_node", map[string]interface{}{"nodeId": "1:2", "x": "1"}, "x must be a number"},
		{"update_node zero width", "update_node", map[string]interface{}{"nodeId": "1:2", "width": float64(0)}, "width must be greater than 0"},
		{"update_node height not number", "update_node", map[string]interface{}{"nodeId": "1:2", "height": "9"}, "height must be a number"},
		{"update_node zero scale", "update_node", map[string]interface{}{"nodeId": "1:2", "scale": float64(0)}, "scale must be greater than 0"},
		{"update_node scale with width", "update_node", map[string]interface{}{"nodeId": "1:2", "scale": float64(2), "width": float64(10)}, "scale cannot be combined with width or height"},
		{"update_node scale with height", "update_node", map[string]interface{}{"nodeId": "1:2", "scale": float64(2), "height": float64(10)}, "scale cannot be combined with width or height"},
		{"update_node bad fill", "update_node", map[string]interface{}{"nodeId": "1:2", "fills": arr{obj{"type": "SOLID", "color": "red"}}}, "fills[0].color"},
		{"update_node bad stroke", "update_node", map[string]interface{}{"nodeId": "1:2", "strokes": arr{obj{"type": "SOLID"}}}, "strokes[0].color"},
		{"update_node negative strokeWeight", "update_node", map[string]interface{}{"nodeId": "1:2", "strokeWeight": float64(-1)}, "strokeWeight must be a number of 0 or more"},
		{"update_node negative cornerRadius", "update_node", map[string]interface{}{"nodeId": "1:2", "cornerRadius": float64(-1)}, "cornerRadius must be a number of 0 or more"},
		{"update_node opacity above 1", "update_node", map[string]interface{}{"nodeId": "1:2", "opacity": 1.5}, "opacity must be a number from 0 to 1"},
		{"update_node bad effect", "update_node", map[string]interface{}{"nodeId": "1:2", "effects": arr{obj{"type": "DROP_SHADOW", "radius": float64(4)}}}, "effects[0].color"},
		{"update_node visible not bool", "update_node", map[string]interface{}{"nodeId": "1:2", "visible": "no"}, "visible must be a boolean"},
		{"update_node rotation not number", "update_node", map[string]interface{}{"nodeId": "1:2", "rotation": "45"}, "rotation must be a number"},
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
