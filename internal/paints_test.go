package internal

import (
	"strings"
	"testing"
)

type obj = map[string]interface{}
type arr = []interface{}

// The plugin (code.js buildPaints/buildEffects) throws the same messages; keep them in step.
func TestValidatePaints(t *testing.T) {
	stops := arr{obj{"color": "#000000", "position": float64(0)}, obj{"color": "#FFFFFF80", "position": float64(1)}}
	cases := []struct {
		name    string
		value   interface{}
		wantErr string // substring; "" means valid
	}{
		{"empty array clears", arr{}, ""},
		{"solid", arr{obj{"type": "SOLID", "color": "#FF8000"}}, ""},
		{"solid with alpha and opacity", arr{obj{"type": "SOLID", "color": "#FF800080", "opacity": 0.5}}, ""},
		{"linear gradient", arr{obj{"type": "GRADIENT_LINEAR", "angle": float64(90), "stops": stops}}, ""},
		{"linear gradient without angle", arr{obj{"type": "GRADIENT_LINEAR", "stops": stops}}, ""},
		{"radial gradient", arr{obj{"type": "GRADIENT_RADIAL", "stops": stops}}, ""},
		{"not an array", "red", "fills must be an array"},
		{"item not an object", arr{"red"}, "fills[0] must be an object"},
		{"unknown type", arr{obj{"type": "IMAGE"}}, "fills[0].type must be SOLID, GRADIENT_LINEAR or GRADIENT_RADIAL, got: IMAGE"},
		{"missing type", arr{obj{"color": "#000000"}}, "fills[0].type must be"},
		{"missing color", arr{obj{"type": "SOLID"}}, "fills[0].color must be #RRGGBB or #RRGGBBAA"},
		{"named color", arr{obj{"type": "SOLID", "color": "red"}}, "fills[0].color must be #RRGGBB or #RRGGBBAA, got: red"},
		{"short hex", arr{obj{"type": "SOLID", "color": "#fff"}}, "fills[0].color"},
		{"non-hex digits", arr{obj{"type": "SOLID", "color": "#GG0000"}}, "fills[0].color"},
		{"opacity above 1", arr{obj{"type": "SOLID", "color": "#000000", "opacity": float64(2)}}, "fills[0].opacity must be a number from 0 to 1"},
		{"opacity not a number", arr{obj{"type": "SOLID", "color": "#000000", "opacity": "1"}}, "fills[0].opacity"},
		{"angle not a number", arr{obj{"type": "GRADIENT_LINEAR", "angle": "90", "stops": stops}}, "fills[0].angle must be a number"},
		{"one stop", arr{obj{"type": "GRADIENT_LINEAR", "stops": arr{obj{"color": "#000000", "position": float64(0)}}}}, "fills[0].stops must be an array of at least 2 stops"},
		{"no stops", arr{obj{"type": "GRADIENT_RADIAL"}}, "fills[0].stops must be an array of at least 2 stops"},
		{"stop not an object", arr{obj{"type": "GRADIENT_RADIAL", "stops": arr{"a", "b"}}}, "fills[0].stops[0] must be an object"},
		{"bad stop color", arr{obj{"type": "GRADIENT_LINEAR", "stops": arr{obj{"color": "#000000", "position": float64(0)}, obj{"color": "blue", "position": float64(1)}}}}, "fills[0].stops[1].color must be #RRGGBB or #RRGGBBAA, got: blue"},
		{"stop position out of range", arr{obj{"type": "GRADIENT_LINEAR", "stops": arr{obj{"color": "#000000", "position": float64(0)}, obj{"color": "#FFFFFF", "position": 1.5}}}}, "fills[0].stops[1].position must be a number from 0 to 1"},
		{"second paint bad", arr{obj{"type": "SOLID", "color": "#000000"}, obj{"type": "SOLID", "color": "x"}}, "fills[1].color"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := validatePaints(map[string]interface{}{"fills": c.value}, "fills")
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

	t.Run("absent key is valid", func(t *testing.T) {
		if got := validatePaints(map[string]interface{}{}, "fills"); got != "" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("names the key it was given", func(t *testing.T) {
		got := validatePaints(map[string]interface{}{"strokes": arr{obj{"type": "SOLID", "color": "x"}}}, "strokes")
		if !strings.Contains(got, "strokes[0].color") {
			t.Fatalf("got %q", got)
		}
	})
}

func TestValidateEffects(t *testing.T) {
	cases := []struct {
		name    string
		value   interface{}
		wantErr string
	}{
		{"empty array clears", arr{}, ""},
		{"drop shadow", arr{obj{"type": "DROP_SHADOW", "color": "#00000040", "offsetX": float64(0), "offsetY": float64(24), "radius": float64(48), "spread": float64(4)}}, ""},
		{"inner shadow without offsets", arr{obj{"type": "INNER_SHADOW", "color": "#FFFFFF", "radius": float64(8)}}, ""},
		{"layer blur", arr{obj{"type": "LAYER_BLUR", "radius": float64(12)}}, ""},
		{"background blur", arr{obj{"type": "BACKGROUND_BLUR", "radius": float64(30)}}, ""},
		{"not an array", obj{}, "effects must be an array"},
		{"item not an object", arr{float64(1)}, "effects[0] must be an object"},
		{"unknown type", arr{obj{"type": "GLOW", "radius": float64(4)}}, "effects[0].type must be DROP_SHADOW, INNER_SHADOW, LAYER_BLUR or BACKGROUND_BLUR, got: GLOW"},
		{"shadow without color", arr{obj{"type": "DROP_SHADOW", "radius": float64(4)}}, "effects[0].color must be #RRGGBB or #RRGGBBAA"},
		{"shadow bad color", arr{obj{"type": "DROP_SHADOW", "color": "black", "radius": float64(4)}}, "effects[0].color must be #RRGGBB or #RRGGBBAA, got: black"},
		{"negative radius", arr{obj{"type": "LAYER_BLUR", "radius": float64(-1)}}, "effects[0].radius must be a number of 0 or more"},
		{"missing radius", arr{obj{"type": "LAYER_BLUR"}}, "effects[0].radius must be a number of 0 or more"},
		{"offset not a number", arr{obj{"type": "DROP_SHADOW", "color": "#000000", "radius": float64(4), "offsetX": "a"}}, "effects[0].offsetX must be a number"},
		{"spread not a number", arr{obj{"type": "INNER_SHADOW", "color": "#000000", "radius": float64(4), "spread": "a"}}, "effects[0].spread must be a number"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := validateEffects(map[string]interface{}{"effects": c.value}, "effects")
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
