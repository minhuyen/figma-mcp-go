package internal

import (
	"fmt"
	"regexp"
)

// hexColorPattern matches "#RRGGBB" and "#RRGGBBAA".
var hexColorPattern = regexp.MustCompile(`^#([0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)

// validatePaints checks params[key], the fills or strokes argument of the node-creating
// and update_node tools: an array of SOLID, GRADIENT_LINEAR or GRADIENT_RADIAL paints.
// An absent key is valid and an empty array clears the paints. The messages match the
// ones plugin/code.js buildPaints throws.
func validatePaints(params map[string]interface{}, key string) string {
	raw, present := params[key]
	if !present {
		return ""
	}
	list, ok := raw.([]interface{})
	if !ok {
		return fmt.Sprintf("%s must be an array of paints", key)
	}
	for i, item := range list {
		label := fmt.Sprintf("%s[%d]", key, i)
		paint, ok := item.(map[string]interface{})
		if !ok {
			return label + " must be an object"
		}
		typ, _ := paint["type"].(string)
		if typ != "SOLID" && typ != "GRADIENT_LINEAR" && typ != "GRADIENT_RADIAL" {
			return fmt.Sprintf("%s.type must be SOLID, GRADIENT_LINEAR or GRADIENT_RADIAL, got: %s", label, describeValue(paint["type"]))
		}
		if v, ok := paint["opacity"]; ok {
			if n, isNum := v.(float64); !isNum || n < 0 || n > 1 {
				return label + ".opacity must be a number from 0 to 1"
			}
		}
		if typ == "SOLID" {
			if msg := validateHexColor(paint["color"], label+".color"); msg != "" {
				return msg
			}
			continue
		}
		if v, ok := paint["angle"]; ok && typ == "GRADIENT_LINEAR" {
			if _, isNum := v.(float64); !isNum {
				return label + ".angle must be a number"
			}
		}
		stops, ok := paint["stops"].([]interface{})
		if !ok || len(stops) < 2 {
			return label + ".stops must be an array of at least 2 stops"
		}
		for j, s := range stops {
			stopLabel := fmt.Sprintf("%s.stops[%d]", label, j)
			stop, ok := s.(map[string]interface{})
			if !ok {
				return stopLabel + " must be an object"
			}
			if msg := validateHexColor(stop["color"], stopLabel+".color"); msg != "" {
				return msg
			}
			if n, isNum := stop["position"].(float64); !isNum || n < 0 || n > 1 {
				return stopLabel + ".position must be a number from 0 to 1"
			}
		}
	}
	return ""
}

// validateEffects checks params[key], the effects argument: an array of DROP_SHADOW,
// INNER_SHADOW, LAYER_BLUR or BACKGROUND_BLUR. An absent key is valid and an empty array
// clears the effects. The messages match plugin/code.js buildEffects.
func validateEffects(params map[string]interface{}, key string) string {
	raw, present := params[key]
	if !present {
		return ""
	}
	list, ok := raw.([]interface{})
	if !ok {
		return fmt.Sprintf("%s must be an array of effects", key)
	}
	for i, item := range list {
		label := fmt.Sprintf("%s[%d]", key, i)
		effect, ok := item.(map[string]interface{})
		if !ok {
			return label + " must be an object"
		}
		typ, _ := effect["type"].(string)
		shadow := typ == "DROP_SHADOW" || typ == "INNER_SHADOW"
		if !shadow && typ != "LAYER_BLUR" && typ != "BACKGROUND_BLUR" {
			return fmt.Sprintf("%s.type must be DROP_SHADOW, INNER_SHADOW, LAYER_BLUR or BACKGROUND_BLUR, got: %s", label, describeValue(effect["type"]))
		}
		if n, isNum := effect["radius"].(float64); !isNum || n < 0 {
			return label + ".radius must be a number of 0 or more"
		}
		if !shadow {
			continue
		}
		if msg := validateHexColor(effect["color"], label+".color"); msg != "" {
			return msg
		}
		for _, k := range []string{"offsetX", "offsetY", "spread"} {
			if v, ok := effect[k]; ok {
				if _, isNum := v.(float64); !isNum {
					return fmt.Sprintf("%s.%s must be a number", label, k)
				}
			}
		}
	}
	return ""
}

func validateHexColor(v interface{}, label string) string {
	if s, ok := v.(string); ok && hexColorPattern.MatchString(s) {
		return ""
	}
	return fmt.Sprintf("%s must be #RRGGBB or #RRGGBBAA, got: %s", label, describeValue(v))
}

// describeValue prints v the way the plugin does in "got: ..." (a missing value is "undefined").
func describeValue(v interface{}) string {
	if v == nil {
		return "undefined"
	}
	return fmt.Sprintf("%v", v)
}
