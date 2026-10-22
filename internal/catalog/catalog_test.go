package catalog_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
)

// load writes a catalog with one layer (its YAML lines indented under
// "layers:") and loads it.
func load(t *testing.T, layer string) (*catalog.Catalog, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "layers.yaml")
	yaml := "families:\n  - { id: f, label: F, color: \"#000000\" }\nlayers:\n" + layer
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return catalog.Load(path)
}

// rampLayer is a polygon layer with a range filter "valeur" and this style.
func rampLayer(style string) string {
	return `
  - id: a
    family: f
    label: A
    geometryType: polygon
    renderMode: tiles
    filters:
      - { attribute: valeur, label: Valeur, kind: range, unit: km }
      - { attribute: type, label: Type, kind: enum, values: [{ value: x, label: X }] }
    style:
` + style
}

func TestColorRamp(t *testing.T) {
	t.Run("a continuous ramp, with the default colour of missing values", func(t *testing.T) {
		c, err := load(t, rampLayer(`
      colorRamp:
        attribute: valeur
        kind: continuous
        stops: [{ value: 0, color: "#ffffcc" }, { value: 10.5, color: "#41b6c4" }, { value: 30, color: "#253494" }]`))
		if err != nil {
			t.Fatal(err)
		}
		r := c.Layers[0].Style.ColorRamp
		if r.Kind != catalog.RampContinuous || len(r.Stops) != 3 || r.Stops[1].Value != 10.5 ||
			r.NoDataColor != catalog.DefaultNoDataColor || r.Center != nil {
			t.Fatalf("ramp = %+v", r)
		}
		// The frontend receives the ramp with its colour of missing values.
		raw, err := json.Marshal(c.Layers[0].Style)
		if err != nil {
			t.Fatal(err)
		}
		want := `{"colorRamp":{"attribute":"valeur","kind":"continuous","stops":[{"value":0,"color":"#ffffcc"},` +
			`{"value":10.5,"color":"#41b6c4"},{"value":30,"color":"#253494"}],"noDataColor":"#94a3b8"}}`
		if string(raw) != want {
			t.Fatalf("served style = %s", raw)
		}
	})

	t.Run("a diverging ramp around its center", func(t *testing.T) {
		c, err := load(t, rampLayer(`
      colorRamp:
        attribute: valeur
        kind: diverging
        center: 0
        noDataColor: "#cccccc"
        stops: [{ value: -2, color: "#2166ac" }, { value: 0, color: "#f7f7f7" }, { value: 2, color: "#b2182b" }]`))
		if err != nil {
			t.Fatal(err)
		}
		if r := c.Layers[0].Style.ColorRamp; r.Kind != catalog.RampDiverging || *r.Center != 0 || r.NoDataColor != "#cccccc" {
			t.Fatalf("ramp = %+v", r)
		}
	})

	invalid := map[string]struct{ style, want string }{
		"not a range filter": {`
      colorRamp: { attribute: type, kind: continuous, stops: [{ value: 0, color: "#000000" }, { value: 1, color: "#ffffff" }] }`,
			`attribute "type" must be a range filter`},
		"undeclared attribute": {`
      colorRamp: { attribute: autre, kind: continuous, stops: [{ value: 0, color: "#000000" }, { value: 1, color: "#ffffff" }] }`,
			`attribute "autre" must be a range filter`},
		"with colorBy": {`
      colorBy: { attribute: type, colors: [{ value: x, color: "#000000" }] }
      colorRamp: { attribute: valeur, kind: continuous, stops: [{ value: 0, color: "#000000" }, { value: 1, color: "#ffffff" }] }`,
			"not both"},
		"a single stop": {`
      colorRamp: { attribute: valeur, kind: continuous, stops: [{ value: 0, color: "#000000" }] }`,
			"at least two stops"},
		"decreasing stops": {`
      colorRamp: { attribute: valeur, kind: continuous, stops: [{ value: 1, color: "#000000" }, { value: 1, color: "#ffffff" }] }`,
			"increase strictly"},
		"bad colour": {`
      colorRamp: { attribute: valeur, kind: continuous, stops: [{ value: 0, color: "red" }, { value: 1, color: "#ffffff" }] }`,
			`colour "red"`},
		"bad no-data colour": {`
      colorRamp: { attribute: valeur, kind: continuous, noDataColor: "#fff", stops: [{ value: 0, color: "#000000" }, { value: 1, color: "#ffffff" }] }`,
			`noDataColor "#fff"`},
		"continuous with a center": {`
      colorRamp: { attribute: valeur, kind: continuous, center: 0, stops: [{ value: -1, color: "#000000" }, { value: 0, color: "#888888" }, { value: 1, color: "#ffffff" }] }`,
			"only a diverging ramp"},
		"diverging without center": {`
      colorRamp: { attribute: valeur, kind: diverging, stops: [{ value: -1, color: "#000000" }, { value: 0, color: "#888888" }, { value: 1, color: "#ffffff" }] }`,
			"needs a center"},
		"diverging centered on an end": {`
      colorRamp: { attribute: valeur, kind: diverging, center: -1, stops: [{ value: -1, color: "#000000" }, { value: 0, color: "#888888" }, { value: 1, color: "#ffffff" }] }`,
			"needs a center"},
		"diverging centered between stops": {`
      colorRamp: { attribute: valeur, kind: diverging, center: 0.5, stops: [{ value: -1, color: "#000000" }, { value: 0, color: "#888888" }, { value: 1, color: "#ffffff" }] }`,
			"needs a center"},
		"unknown kind": {`
      colorRamp: { attribute: valeur, kind: sequential, stops: [{ value: 0, color: "#000000" }, { value: 1, color: "#ffffff" }] }`,
			`unknown kind "sequential"`},
	}
	for name, c := range invalid {
		t.Run(name+" is refused", func(t *testing.T) {
			_, err := load(t, rampLayer(c.style))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}
