package internal

import (
	"fmt"
	"regexp"
	"strings"
)

// nodeIDPattern matches Figma node IDs: colon-separated integers e.g. "4029:12345", or a
// layer inside an instance, "I<instance id>;<id in the component>[;...]" e.g.
// "I33:1361;2381:13006". Device mockups keep their screen in such a layer.
var nodeIDPattern = regexp.MustCompile(`^(\d+:\d+|I\d+:\d+(;\d+:\d+)+)$`)

// ValidNodeID reports whether s is a valid Figma node ID.
func ValidNodeID(s string) bool {
	return nodeIDPattern.MatchString(s)
}

// ValidateRPC validates an incoming RPC request against the tool's expected
// input shape. Returns an error string on failure, empty string if valid.
func ValidateRPC(tool string, nodeIDs []string, params map[string]interface{}) string {
	switch tool {
	case "get_node":
		if len(nodeIDs) == 0 || nodeIDs[0] == "" {
			return "nodeId is required"
		}
		if !ValidNodeID(nodeIDs[0]) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeIDs[0])
		}

	case "get_nodes_info":
		if len(nodeIDs) == 0 {
			return "nodeIds is required and must not be empty"
		}
		for _, id := range nodeIDs {
			if !ValidNodeID(id) {
				return fmt.Sprintf("invalid nodeId: %s — must use colon format e.g. 4029:12345", id)
			}
		}

	case "get_screenshot":
		for _, id := range nodeIDs {
			if !ValidNodeID(id) {
				return fmt.Sprintf("invalid nodeId: %s — must use colon format e.g. 4029:12345", id)
			}
		}
		if format, ok := params["format"].(string); ok {
			if !validExportFormat(format) {
				return fmt.Sprintf("format must be PNG, SVG, JPG, or PDF, got: %s", format)
			}
		}

	case "save_screenshots":
		items, ok := params["items"]
		if !ok {
			return "items is required"
		}
		itemList, ok := items.([]interface{})
		if !ok || len(itemList) == 0 {
			return "items must be a non-empty array"
		}
		for i, item := range itemList {
			m, ok := item.(map[string]interface{})
			if !ok {
				return fmt.Sprintf("items[%d] must be an object", i)
			}
			nodeID, _ := m["nodeId"].(string)
			if !ValidNodeID(nodeID) {
				return fmt.Sprintf("items[%d].nodeId must use colon format e.g. 4029:12345", i)
			}
			outputPath, _ := m["outputPath"].(string)
			if outputPath == "" {
				return fmt.Sprintf("items[%d].outputPath is required", i)
			}
			if v, ok := m["overwrite"]; ok {
				if _, isBool := v.(bool); !isBool {
					return fmt.Sprintf("items[%d].overwrite must be a boolean", i)
				}
			}
		}

	case "get_design_context":
		if depth, ok := params["depth"].(float64); ok {
			if depth < 0 {
				return "depth must be a non-negative number"
			}
		}

	case "scan_text_nodes", "scan_nodes_by_types":
		nodeID, _ := params["nodeId"].(string)
		if nodeID == "" {
			return "nodeId is required"
		}
		if !ValidNodeID(nodeID) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeID)
		}
		if tool == "scan_nodes_by_types" {
			types, ok := params["types"].([]interface{})
			if !ok || len(types) == 0 {
				return "types must be a non-empty array"
			}
		}

	case "set_text":
		nodeID, _ := params["nodeId"].(string)
		if nodeID == "" {
			return "nodeId is required"
		}
		if !ValidNodeID(nodeID) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeID)
		}
		if _, ok := params["text"].(string); !ok {
			return "text is required"
		}

	case "find_replace_text":
		if find, _ := params["find"].(string); find == "" {
			return "find is required and must not be empty"
		}
		if msg := optionalNodeID(params, "nodeId"); msg != "" {
			return msg
		}
		if flags, ok := params["regexFlags"].(string); ok && strings.Trim(flags, "gimsuy") != "" {
			return fmt.Sprintf("regexFlags may only contain g, i, m, s, u, y, got: %s", flags)
		}

	case "import_image":
		data, _ := params["imageData"].(string)
		rawPath, hasPath := params["imagePath"]
		if hasPath {
			if p, ok := rawPath.(string); !ok || p == "" {
				return "imagePath must be a non-empty string"
			}
			if data != "" {
				return "pass imageData or imagePath, not both"
			}
		} else if data == "" {
			return "imageData or imagePath is required"
		}
		// The plugin manifest only lets the plugin fetch from this origin.
		if strings.HasPrefix(data, "http://") || strings.HasPrefix(data, "https://") {
			if !strings.HasPrefix(data, imageServerOrigin+"/") {
				return fmt.Sprintf("imageData URL must start with %s/ (the only origin the plugin may fetch), got: %s", imageServerOrigin, data)
			}
		}
		if msg := optionalNodeID(params, "parentId"); msg != "" {
			return msg
		}
		if mode, ok := params["scaleMode"].(string); ok && !validScaleMode(mode) {
			return fmt.Sprintf("scaleMode must be FILL, FIT, CROP, or TILE, got: %s", mode)
		}
		for _, key := range []string{"width", "height"} {
			if v, ok := params[key].(float64); ok && v <= 0 {
				return fmt.Sprintf("%s must be greater than 0", key)
			}
		}

	case "delete_nodes":
		if msg := nodeIDList(params, true); msg != "" {
			return msg
		}

	case "set_text_style":
		nodeID, _ := params["nodeId"].(string)
		if nodeID == "" {
			return "nodeId is required"
		}
		if !ValidNodeID(nodeID) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeID)
		}
		changes := 0
		for _, key := range []string{"fontFamily", "fontStyle"} {
			if v, ok := params[key]; ok {
				if str, isStr := v.(string); !isStr || str == "" {
					return fmt.Sprintf("%s must be a non-empty string", key)
				}
				changes++
			}
		}
		if v, ok := params["fontSize"]; ok {
			if n, isNum := v.(float64); !isNum || n <= 0 {
				return "fontSize must be a number greater than 0"
			}
			changes++
		}
		if changes == 0 {
			return "pass at least one of fontFamily, fontStyle or fontSize"
		}

	case "duplicate_nodes":
		if msg := nodeIDList(params, true); msg != "" {
			return msg
		}
		if msg := optionalNodeID(params, "parentId"); msg != "" {
			return msg
		}
		if msg := optionalNumbers(params, "offsetX", "offsetY"); msg != "" {
			return msg
		}

	case "create_section":
		if v, ok := params["name"]; ok {
			if _, isStr := v.(string); !isStr {
				return "name must be a string"
			}
		}
		if msg := nodeIDList(params, false); msg != "" {
			return msg
		}
		if msg := optionalNodeID(params, "parentId"); msg != "" {
			return msg
		}
		if msg := optionalNumbers(params, "x", "y", "width", "height", "padding"); msg != "" {
			return msg
		}
		for _, key := range []string{"width", "height"} {
			if v, ok := params[key].(float64); ok && v <= 0 {
				return fmt.Sprintf("%s must be greater than 0", key)
			}
		}
		if v, ok := params["padding"].(float64); ok && v < 0 {
			return "padding must not be negative"
		}

	case "create_frame":
		if msg := validateNewNodeBox(params, true); msg != "" {
			return msg
		}
		if msg := validatePaints(params, "fills"); msg != "" {
			return msg
		}
		if msg := optionalMinNumber(params, "cornerRadius", 0); msg != "" {
			return msg
		}
		if v, ok := params["clipsContent"]; ok {
			if _, isBool := v.(bool); !isBool {
				return "clipsContent must be a boolean"
			}
		}

	case "create_shape":
		shape, _ := params["shape"].(string)
		if shape != "RECTANGLE" && shape != "ELLIPSE" && shape != "VECTOR" {
			return fmt.Sprintf("shape must be RECTANGLE, ELLIPSE or VECTOR, got: %s", describeValue(params["shape"]))
		}
		for _, key := range []string{"path", "windingRule"} {
			if _, ok := params[key]; ok && shape != "VECTOR" {
				return key + " applies to VECTOR only"
			}
		}
		if shape == "VECTOR" {
			if msg := validateVectorPath(params); msg != "" {
				return msg
			}
		}
		if msg := validateNewNodeBox(params, shape != "VECTOR"); msg != "" {
			return msg
		}
		if _, ok := params["cornerRadius"]; ok && shape != "RECTANGLE" {
			return "cornerRadius applies to RECTANGLE only"
		}
		if msg := optionalMinNumber(params, "cornerRadius", 0); msg != "" {
			return msg
		}
		if _, ok := params["strokeWeight"]; ok {
			if _, hasStrokes := params["strokes"]; !hasStrokes {
				return "strokeWeight needs strokes"
			}
		}
		if msg := optionalMinNumber(params, "strokeWeight", 0); msg != "" {
			return msg
		}
		if msg := optionalOpacity(params); msg != "" {
			return msg
		}
		for _, check := range []func() string{
			func() string { return validatePaints(params, "fills") },
			func() string { return validatePaints(params, "strokes") },
			func() string { return validateEffects(params, "effects") },
		} {
			if msg := check(); msg != "" {
				return msg
			}
		}

	case "create_text":
		if _, ok := params["text"].(string); !ok {
			return "text is required"
		}
		if v, ok := params["fontSize"]; !ok {
			return "fontSize is required"
		} else if n, isNum := v.(float64); !isNum || n <= 0 {
			return "fontSize must be a number greater than 0"
		}
		for _, key := range []string{"fontFamily", "fontStyle"} {
			if v, ok := params[key]; ok {
				if str, isStr := v.(string); !isStr || str == "" {
					return fmt.Sprintf("%s must be a non-empty string", key)
				}
			}
		}
		if v, ok := params["name"]; ok {
			if _, isStr := v.(string); !isStr {
				return "name must be a string"
			}
		}
		if msg := optionalNodeID(params, "parentId"); msg != "" {
			return msg
		}
		if msg := optionalNumbers(params, "x", "y", "letterSpacing"); msg != "" {
			return msg
		}
		for _, key := range []string{"width", "lineHeight"} {
			if v, ok := params[key]; ok {
				n, isNum := v.(float64)
				if !isNum {
					return fmt.Sprintf("%s must be a number", key)
				}
				if n <= 0 {
					return fmt.Sprintf("%s must be greater than 0", key)
				}
			}
		}
		if v, ok := params["textAlignHorizontal"]; ok {
			if a, _ := v.(string); a != "LEFT" && a != "CENTER" && a != "RIGHT" {
				return fmt.Sprintf("textAlignHorizontal must be LEFT, CENTER or RIGHT, got: %s", describeValue(v))
			}
		}
		if msg := validatePaints(params, "fills"); msg != "" {
			return msg
		}

	case "update_node":
		nodeID, _ := params["nodeId"].(string)
		if nodeID == "" {
			return "nodeId is required"
		}
		if !ValidNodeID(nodeID) {
			return fmt.Sprintf("nodeId must use colon format e.g. 4029:12345, got: %s", nodeID)
		}
		changes := 0
		for _, key := range updateNodeFields {
			if _, ok := params[key]; ok {
				changes++
			}
		}
		if changes == 0 {
			return "pass at least one of " + strings.Join(updateNodeFields, ", ")
		}
		if v, ok := params["name"]; ok {
			if str, isStr := v.(string); !isStr || str == "" {
				return "name must be a non-empty string"
			}
		}
		if msg := optionalNumbers(params, "x", "y", "rotation"); msg != "" {
			return msg
		}
		for _, key := range []string{"width", "height", "scale"} {
			if v, ok := params[key]; ok {
				n, isNum := v.(float64)
				if !isNum {
					return fmt.Sprintf("%s must be a number", key)
				}
				if n <= 0 {
					return fmt.Sprintf("%s must be greater than 0", key)
				}
			}
		}
		if _, hasScale := params["scale"]; hasScale {
			_, hasWidth := params["width"]
			_, hasHeight := params["height"]
			if hasWidth || hasHeight {
				return "scale cannot be combined with width or height"
			}
		}
		for _, check := range []func() string{
			func() string { return validatePaints(params, "fills") },
			func() string { return validatePaints(params, "strokes") },
			func() string { return optionalMinNumber(params, "strokeWeight", 0) },
			func() string { return optionalMinNumber(params, "cornerRadius", 0) },
			func() string { return optionalOpacity(params) },
			func() string { return validateEffects(params, "effects") },
		} {
			if msg := check(); msg != "" {
				return msg
			}
		}
		if v, ok := params["visible"]; ok {
			if _, isBool := v.(bool); !isBool {
				return "visible must be a boolean"
			}
		}

	case "move_nodes":
		if msg := nodeIDList(params, true); msg != "" {
			return msg
		}
		if msg := optionalNodeID(params, "parentId"); msg != "" {
			return msg
		}
		if msg := optionalNumbers(params, "x", "y", "offsetX", "offsetY"); msg != "" {
			return msg
		}
		_, hasX := params["x"]
		_, hasY := params["y"]
		if hasX || hasY {
			if ids, _ := params["nodeIds"].([]interface{}); len(ids) != 1 {
				return "x and y need exactly one node in nodeIds; use offsetX/offsetY to move several"
			}
		}
		for _, pair := range [][2]string{{"x", "offsetX"}, {"y", "offsetY"}} {
			_, a := params[pair[0]]
			_, b := params[pair[1]]
			if a && b {
				return fmt.Sprintf("give %s or %s, not both", pair[0], pair[1])
			}
		}
		moving := false
		for _, key := range []string{"parentId", "x", "y", "offsetX", "offsetY"} {
			if _, ok := params[key]; ok {
				moving = true
			}
		}
		if !moving {
			return "nothing to move: give parentId, x/y or offsetX/offsetY"
		}
	}

	return ""
}

// updateNodeFields lists the properties update_node can change, in the order it reports them.
var updateNodeFields = []string{
	"name", "x", "y", "width", "height", "scale", "fills", "strokes", "strokeWeight",
	"cornerRadius", "opacity", "effects", "visible", "rotation",
}

// imageServerOrigin is the only HTTP origin plugin/manifest.json allows besides the bridge.
const imageServerOrigin = "http://localhost:8765"

// nodeIDList checks params["nodeIds"]: an array of distinct node IDs, non-empty when required.
func nodeIDList(params map[string]interface{}, required bool) string {
	raw, present := params["nodeIds"]
	ids, isList := raw.([]interface{})
	if present && !isList {
		return "nodeIds must be an array"
	}
	if len(ids) == 0 {
		if required {
			return "nodeIds is required and must not be empty"
		}
		return ""
	}
	seen := map[string]bool{}
	for i, v := range ids {
		id, ok := v.(string)
		if !ok {
			return fmt.Sprintf("nodeIds[%d] must be a string", i)
		}
		if !ValidNodeID(id) {
			return fmt.Sprintf("invalid nodeId: %s — must use colon format e.g. 4029:12345", id)
		}
		if seen[id] {
			return fmt.Sprintf("nodeId %s is listed more than once", id)
		}
		seen[id] = true
	}
	return ""
}

// optionalNumbers checks that each key, when present, holds a number.
func optionalNumbers(params map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if v, ok := params[key]; ok {
			if _, isNum := v.(float64); !isNum {
				return fmt.Sprintf("%s must be a number", key)
			}
		}
	}
	return ""
}

// validateNewNodeBox checks what create_frame and create_shape share: name, parentId, x, y
// and a positive width and height, required when sizeRequired (a VECTOR takes its size
// from its path).
func validateNewNodeBox(params map[string]interface{}, sizeRequired bool) string {
	if v, ok := params["name"]; ok {
		if _, isStr := v.(string); !isStr {
			return "name must be a string"
		}
	}
	if msg := optionalNodeID(params, "parentId"); msg != "" {
		return msg
	}
	if msg := optionalNumbers(params, "x", "y"); msg != "" {
		return msg
	}
	for _, key := range []string{"width", "height"} {
		v, ok := params[key]
		if !ok {
			if !sizeRequired {
				continue
			}
			return fmt.Sprintf("%s is required", key)
		}
		n, isNum := v.(float64)
		if !isNum {
			return fmt.Sprintf("%s must be a number", key)
		}
		if n <= 0 {
			return fmt.Sprintf("%s must be greater than 0", key)
		}
	}
	return ""
}

// svgPathChars are the characters SVG path data may hold. The plugin parses the path
// itself (and reports where it is malformed); this only catches what is clearly not one.
var svgPathChars = regexp.MustCompile(`^[MmLlHhVvCcSsQqTtAaZz0-9eE.,+\-\s]+$`)

// validateVectorPath checks a create_shape VECTOR's path and windingRule.
func validateVectorPath(params map[string]interface{}) string {
	path, _ := params["path"].(string)
	if strings.TrimSpace(path) == "" {
		return "path is required for VECTOR: SVG path data, e.g. 'M0 0 L10 0 L5 8 Z'"
	}
	if !svgPathChars.MatchString(path) {
		return "path may only contain SVG path commands (M L H V C S Q T A Z, either case) and numbers"
	}
	if v, ok := params["windingRule"]; ok {
		if r, _ := v.(string); r != "NONZERO" && r != "EVENODD" {
			return fmt.Sprintf("windingRule must be NONZERO or EVENODD, got: %s", describeValue(v))
		}
	}
	return ""
}

// optionalMinNumber checks that key, when present, is a number of at least min.
func optionalMinNumber(params map[string]interface{}, key string, min float64) string {
	v, ok := params[key]
	if !ok {
		return ""
	}
	if n, isNum := v.(float64); !isNum || n < min {
		return fmt.Sprintf("%s must be a number of %v or more", key, min)
	}
	return ""
}

// optionalOpacity checks params["opacity"], when present, is a number from 0 to 1.
func optionalOpacity(params map[string]interface{}) string {
	v, ok := params["opacity"]
	if !ok {
		return ""
	}
	if n, isNum := v.(float64); !isNum || n < 0 || n > 1 {
		return "opacity must be a number from 0 to 1"
	}
	return ""
}

func optionalNodeID(params map[string]interface{}, key string) string {
	id, ok := params[key].(string)
	if !ok || id == "" || ValidNodeID(id) {
		return ""
	}
	return fmt.Sprintf("%s must use colon format e.g. 4029:12345, got: %s", key, id)
}

func validScaleMode(m string) bool {
	switch m {
	case "FILL", "FIT", "CROP", "TILE":
		return true
	}
	return false
}

func validExportFormat(f string) bool {
	switch f {
	case "PNG", "SVG", "JPG", "PDF":
		return true
	}
	return false
}
