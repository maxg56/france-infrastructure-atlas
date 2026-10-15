// Package catalog describes the Couches (layers) the atlas can display,
// grouped by Famille. The catalog is the single source the frontend uses to
// build the layer panel, the filters and the legend.
package catalog

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type RenderMode string

const (
	// RenderTiles serves the layer as vector tiles (large linear networks).
	RenderTiles RenderMode = "tiles"
	// RenderFeatures serves the layer as paginated GeoJSON by bounding box.
	RenderFeatures RenderMode = "features"
)

type GeometryType string

const (
	GeometryPoint   GeometryType = "point"
	GeometryLine    GeometryType = "line"
	GeometryPolygon GeometryType = "polygon"
)

type FilterKind string

const (
	FilterEnum  FilterKind = "enum"
	FilterRange FilterKind = "range"
	FilterBool  FilterKind = "boolean"
)

// Catalog is the whole set of Familles and Couches.
type Catalog struct {
	Families []Family `json:"families" yaml:"families"`
	Layers   []Layer  `json:"layers" yaml:"layers"`
}

// Family groups layers and carries their shared colour.
type Family struct {
	ID    string `json:"id" yaml:"id"`
	Label string `json:"label" yaml:"label"`
	Color string `json:"color" yaml:"color"`
}

// Layer is one displayable, toggleable set of Infrastructures.
type Layer struct {
	ID           string       `json:"id" yaml:"id"`
	Family       string       `json:"family" yaml:"family"`
	Label        string       `json:"label" yaml:"label"`
	GeometryType GeometryType `json:"geometryType" yaml:"geometryType"`
	RenderMode   RenderMode   `json:"renderMode" yaml:"renderMode"`
	MinZoom      float64      `json:"minZoom" yaml:"minZoom"`
	MaxZoom      float64      `json:"maxZoom" yaml:"-"`
	// RawMaxZoom tells an absent maxZoom (defaults to MaxSupportedZoom) from an explicit 0.
	RawMaxZoom    *float64 `json:"-" yaml:"maxZoom"`
	Datasets      []string `json:"datasets" yaml:"datasets"`
	ExportAllowed bool     `json:"exportAllowed" yaml:"exportAllowed"`
	Filters       []Filter `json:"filters" yaml:"filters"`
	Style         Style    `json:"style" yaml:"style"`
	// Attributes lists, in order, the public attributes the detail sheet shows.
	Attributes []DisplayAttribute `json:"attributes" yaml:"attributes"`
}

// DisplayKind tells the detail sheet how to format a value.
type DisplayKind string

const (
	DisplayText   DisplayKind = "text"
	DisplayNumber DisplayKind = "number"
	DisplayDate   DisplayKind = "date"
)

// DisplayAttribute is one line of the detail sheet.
type DisplayAttribute struct {
	Attribute string      `json:"attribute" yaml:"attribute"`
	Label     string      `json:"label" yaml:"label"`
	Kind      DisplayKind `json:"kind" yaml:"kind"`
	Unit      string      `json:"unit,omitempty" yaml:"unit"`
}

// Style holds the data-driven parts of a layer's symbology.
type Style struct {
	// SizeBy scales point symbols with a numeric attribute (area ∝ value).
	SizeBy *SizeBy `json:"sizeBy,omitempty" yaml:"sizeBy"`
}

// SizeBy maps attribute values in [0, Max] to the symbol size range.
type SizeBy struct {
	Attribute string  `json:"attribute" yaml:"attribute"`
	Max       float64 `json:"max" yaml:"max"`
}

// Filter returns the layer's filter on attribute, if declared.
func (l Layer) Filter(attribute string) (Filter, bool) {
	for _, f := range l.Filters {
		if f.Attribute == attribute {
			return f, true
		}
	}
	return Filter{}, false
}

// HasValue reports whether an enum filter declares this value.
func (f Filter) HasValue(v string) bool {
	for _, fv := range f.Values {
		if fv.Value == v {
			return true
		}
	}
	return false
}

// MaxSupportedZoom is the highest zoom a layer may declare.
const MaxSupportedZoom = 24

// Filter is an attribute filter a layer accepts.
type Filter struct {
	Attribute string        `json:"attribute" yaml:"attribute"`
	Label     string        `json:"label" yaml:"label"`
	Kind      FilterKind    `json:"kind" yaml:"kind"`
	Unit      string        `json:"unit,omitempty" yaml:"unit"`
	Values    []FilterValue `json:"values,omitempty" yaml:"values"`
}

// FilterValue is one allowed value of an enum filter.
type FilterValue struct {
	Value string `json:"value" yaml:"value"`
	Label string `json:"label" yaml:"label"`
}

// Load reads and validates a catalog file.
func Load(path string) (*Catalog, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read catalog: %w", err)
	}
	var c Catalog
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("parse catalog %s: %w", path, err)
	}
	c.normalize()
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("invalid catalog %s: %w", path, err)
	}
	return &c, nil
}

// normalize replaces nil slices so the JSON contract always has arrays, and
// applies zoom defaults.
func (c *Catalog) normalize() {
	if c.Families == nil {
		c.Families = []Family{}
	}
	if c.Layers == nil {
		c.Layers = []Layer{}
	}
	for i := range c.Layers {
		l := &c.Layers[i]
		if l.Datasets == nil {
			l.Datasets = []string{}
		}
		if l.Filters == nil {
			l.Filters = []Filter{}
		}
		if l.Attributes == nil {
			l.Attributes = []DisplayAttribute{}
		}
		for j := range l.Attributes {
			if l.Attributes[j].Kind == "" {
				l.Attributes[j].Kind = DisplayText
			}
		}
		l.MaxZoom = MaxSupportedZoom
		if l.RawMaxZoom != nil {
			l.MaxZoom = *l.RawMaxZoom
		}
	}
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (c *Catalog) validate() error {
	var errs []error
	families := map[string]bool{}
	for _, f := range c.Families {
		if f.ID == "" || families[f.ID] {
			errs = append(errs, fmt.Errorf("family %q: missing or duplicate id", f.ID))
			continue
		}
		if !hexColor.MatchString(f.Color) {
			errs = append(errs, fmt.Errorf("family %q: color %q is not #rrggbb", f.ID, f.Color))
		}
		families[f.ID] = true
	}
	layers := map[string]bool{}
	for _, l := range c.Layers {
		if l.ID == "" || layers[l.ID] {
			errs = append(errs, fmt.Errorf("layer %q: missing or duplicate id", l.ID))
		}
		layers[l.ID] = true
		if !families[l.Family] {
			errs = append(errs, fmt.Errorf("layer %q: unknown family %q", l.ID, l.Family))
		}
		switch l.RenderMode {
		case RenderTiles, RenderFeatures:
		default:
			errs = append(errs, fmt.Errorf("layer %q: unknown render mode %q", l.ID, l.RenderMode))
		}
		switch l.GeometryType {
		case GeometryPoint, GeometryLine, GeometryPolygon:
		default:
			errs = append(errs, fmt.Errorf("layer %q: unknown geometry type %q", l.ID, l.GeometryType))
		}
		if l.MinZoom < 0 || l.MinZoom > l.MaxZoom || l.MaxZoom > MaxSupportedZoom {
			errs = append(errs, fmt.Errorf("layer %q: invalid zoom range %v-%v", l.ID, l.MinZoom, l.MaxZoom))
		}
		shown := map[string]DisplayKind{}
		for _, a := range l.Attributes {
			switch _, dup := shown[a.Attribute]; {
			case a.Attribute == "":
				errs = append(errs, fmt.Errorf("layer %q: an attribute has no name", l.ID))
				continue
			case a.Label == "":
				errs = append(errs, fmt.Errorf("layer %q: attribute %q has no label", l.ID, a.Attribute))
			case dup:
				errs = append(errs, fmt.Errorf("layer %q: attribute %q is listed twice", l.ID, a.Attribute))
			}
			shown[a.Attribute] = a.Kind
			switch a.Kind {
			case DisplayText, DisplayNumber, DisplayDate:
			default:
				errs = append(errs, fmt.Errorf("layer %q: attribute %q has unknown kind %q", l.ID, a.Attribute, a.Kind))
			}
		}
		if s := l.Style.SizeBy; s != nil && (s.Attribute == "" || s.Max <= 0) {
			errs = append(errs, fmt.Errorf("layer %q: style.sizeBy needs an attribute and a positive max", l.ID))
		} else if s != nil && shown[s.Attribute] != DisplayNumber {
			// The sheet ranks by this attribute and labels the rank with its display label.
			errs = append(errs, fmt.Errorf("layer %q: style.sizeBy attribute %q must be listed in attributes as a number", l.ID, s.Attribute))
		}
		attributes := map[string]bool{}
		for _, f := range l.Filters {
			if strings.ContainsAny(f.Attribute, ".,") {
				errs = append(errs, fmt.Errorf("layer %q: filter attribute %q may not contain '.' or ','", l.ID, f.Attribute))
			}
			if f.Attribute == "" || attributes[f.Attribute] {
				errs = append(errs, fmt.Errorf("layer %q: filter %q: missing or duplicate attribute", l.ID, f.Attribute))
			}
			attributes[f.Attribute] = true
			if f.Attribute == "subcategory" && f.Kind != FilterEnum {
				errs = append(errs, fmt.Errorf("layer %q: the subcategory filter must be an enum", l.ID))
			}
			switch f.Kind {
			case FilterEnum:
				if len(f.Values) == 0 {
					errs = append(errs, fmt.Errorf("layer %q: enum filter %q has no values", l.ID, f.Attribute))
				}
				values := map[string]bool{}
				for _, v := range f.Values {
					if v.Value == "" || strings.Contains(v.Value, ",") {
						errs = append(errs, fmt.Errorf("layer %q: enum filter %q: value %q is empty or contains ','", l.ID, f.Attribute, v.Value))
					}
					if values[v.Value] {
						errs = append(errs, fmt.Errorf("layer %q: enum filter %q: duplicate value %q", l.ID, f.Attribute, v.Value))
					}
					values[v.Value] = true
				}
			case FilterRange, FilterBool:
			default:
				errs = append(errs, fmt.Errorf("layer %q: filter %q has unknown kind %q", l.ID, f.Attribute, f.Kind))
			}
		}
	}
	return errors.Join(errs...)
}

// Layer returns the layer with this id, if declared.
func (c *Catalog) Layer(id string) (Layer, bool) {
	for _, l := range c.Layers {
		if l.ID == id {
			return l, true
		}
	}
	return Layer{}, false
}
