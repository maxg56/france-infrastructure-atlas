// Package catalog describes the Couches (layers) the atlas can display,
// grouped by Famille. The catalog is the single source the frontend uses to
// build the layer panel, the filters and the legend.
package catalog

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"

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

// Catalog is the whole set of Familles and Couches, and the statistical
// series shown by the dashboard.
type Catalog struct {
	Families []Family `json:"families" yaml:"families"`
	Layers   []Layer  `json:"layers" yaml:"layers"`
	Series   []Series `json:"-" yaml:"series"`
}

// Series is a statistical series (production, consumption, capacity) whose
// values a source publishes by year and territory.
type Series struct {
	ID          string   `yaml:"id"`
	Family      string   `yaml:"family"`
	Label       string   `yaml:"label"`
	Unit        string   `yaml:"unit"`
	Datasets    []string `yaml:"datasets"`
	Limitations string   `yaml:"limitations"`
	// Breakdown lists the components of each value (filières…), in order.
	Breakdown []SeriesKey `yaml:"breakdown"`
}

// SeriesKey is one component of a series.
type SeriesKey struct {
	Key   string `yaml:"key"`
	Label string `yaml:"label"`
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
	// Dedup merges records of the layer's datasets that describe the same object.
	Dedup *Dedup `json:"-" yaml:"dedup"`
	// GeometryPrecision generalizes positions to a grid of this step, in
	// degrees (0.01° ≈ 1 km), at import: exact positions are never stored.
	GeometryPrecision float64 `json:"geometryPrecision,omitempty" yaml:"geometryPrecision"`
	// Attribution is shown on the map while the layer is active.
	Attribution string `json:"attribution,omitempty" yaml:"attribution"`
	// Attributes lists, in order, the public attributes the detail sheet shows.
	Attributes []DisplayAttribute `json:"attributes" yaml:"attributes"`
	// Stats describes the layer's dashboard indicators.
	Stats LayerStats `json:"-" yaml:"stats"`
}

// LayerStats words the layer's dashboard indicators.
type LayerStats struct {
	// CountUnit names what the layer counts ("installations", "gares"); default "objets".
	CountUnit string `yaml:"countUnit"`
	// Limitations tells what the figures leave out (scope, thresholds…).
	Limitations string `yaml:"limitations"`
}

// Dedup declares how records of different datasets of a layer are found to
// describe the same object. A record of the Prefer dataset ("primary") absorbs
// the records of the other datasets within MaxDistanceKm that share
// SameAttributes and, with Numeric, whose value matches: either all of them
// together (their sum, e.g. the reactors of a plant) or the single closest
// one, within Tolerance (a share of the larger value).
type Dedup struct {
	Prefer         string        `yaml:"prefer"`
	MaxDistanceKm  float64       `yaml:"maxDistanceKm"`
	SameAttributes []string      `yaml:"sameAttributes"`
	Numeric        *DedupNumeric `yaml:"numeric"`
}

// DedupNumeric compares a numeric attribute.
type DedupNumeric struct {
	Attribute string  `yaml:"attribute"`
	Tolerance float64 `yaml:"tolerance"`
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
	// SizeBy scales point symbols with a numeric attribute (area ∝ value),
	// or by the value of an enum filter attribute.
	SizeBy *SizeBy `json:"sizeBy,omitempty" yaml:"sizeBy"`
	// ColorBy colours features by the value of an enum filter attribute;
	// unlisted values use the family colour.
	ColorBy *ColorBy `json:"colorBy,omitempty" yaml:"colorBy"`
	// Icon draws the layer's points as this icon (one of Icons) on a disc;
	// without it they are plain discs.
	Icon string `json:"icon,omitempty" yaml:"icon"`
	// IconBy gives an icon to values of an enum filter attribute; unlisted
	// values use Icon.
	IconBy *IconBy `json:"iconBy,omitempty" yaml:"iconBy"`
}

// SizeAttribute is the numeric attribute symbols are scaled by, if any. It
// also ranks the detail sheet and gives the dashboard's sum; sizes by value
// do neither.
func (s Style) SizeAttribute() string {
	if s.SizeBy == nil || len(s.SizeBy.Sizes) > 0 {
		return ""
	}
	return s.SizeBy.Attribute
}

// IconBy maps values of an enum filter to icons, in legend order.
type IconBy struct {
	Attribute string      `json:"attribute" yaml:"attribute"`
	Icons     []ValueIcon `json:"icons" yaml:"icons"`
}

// ValueIcon is the icon of one value.
type ValueIcon struct {
	Value string `json:"value" yaml:"value"`
	Icon  string `json:"icon" yaml:"icon"`
}

// ColorBy maps values of an enum filter to colours, in legend order.
type ColorBy struct {
	Attribute string       `json:"attribute" yaml:"attribute"`
	Colors    []ValueColor `json:"colors" yaml:"colors"`
}

// ValueColor is the colour of one value.
type ValueColor struct {
	Value string `json:"value" yaml:"value"`
	Color string `json:"color" yaml:"color"`
}

// SizeBy maps numeric attribute values in [0, Max] to the symbol size
// range, or, with Sizes, each value of an enum filter to a size.
type SizeBy struct {
	Attribute string      `json:"attribute" yaml:"attribute"`
	Max       float64     `json:"max,omitempty" yaml:"max"`
	Sizes     []ValueSize `json:"sizes,omitempty" yaml:"sizes"`
}

// ValueSize is the size of one value, as a share of the default symbol
// size; unlisted values keep the default.
type ValueSize struct {
	Value string  `json:"value" yaml:"value"`
	Scale float64 `json:"scale" yaml:"scale"`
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
	// Strict: an unknown key is an error, not silently dropped (a comma in a
	// flow mapping such as `{ label: 1,5 kV }` would otherwise go unnoticed).
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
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

// attributeName is the shape of every attribute name in the catalog. Tile
// columns are generated from these names, so they must be plain identifiers.
var attributeName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// enumValueShape is the shape of enum filter values: they travel in API
// parameters ("a,b") and in view links ("a|b"), so separators are excluded.
var enumValueShape = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// reservedAttributes are feature properties set by the API itself; a public
// attribute may not reuse them (subcategory is filterable, as the column).
var reservedAttributes = map[string]bool{"id": true, "name": true, "dataset": true, "region": true, "departement": true, "geom": true}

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
		if l.GeometryPrecision < 0 || l.GeometryPrecision > 0.5 {
			errs = append(errs, fmt.Errorf("layer %q: geometryPrecision must be in [0, 0.5] degrees", l.ID))
		}
		if l.MinZoom < 0 || l.MinZoom > l.MaxZoom || l.MaxZoom > MaxSupportedZoom {
			errs = append(errs, fmt.Errorf("layer %q: invalid zoom range %v-%v", l.ID, l.MinZoom, l.MaxZoom))
		}
		shown := map[string]DisplayKind{}
		for _, a := range l.Attributes {
			switch _, dup := shown[a.Attribute]; {
			case !attributeName.MatchString(a.Attribute):
				errs = append(errs, fmt.Errorf("layer %q: attribute %q must match %s", l.ID, a.Attribute, attributeName))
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
		if dd := l.Dedup; dd != nil {
			if !slices.Contains(l.Datasets, dd.Prefer) || len(l.Datasets) < 2 {
				errs = append(errs, fmt.Errorf("layer %q: dedup.prefer %q must be one of its datasets, and it needs two", l.ID, dd.Prefer))
			}
			if dd.MaxDistanceKm <= 0 || dd.MaxDistanceKm > 50 {
				errs = append(errs, fmt.Errorf("layer %q: dedup.maxDistanceKm must be in ]0, 50]", l.ID))
			}
			for _, a := range dd.SameAttributes {
				if a != "subcategory" && !attributeName.MatchString(a) {
					errs = append(errs, fmt.Errorf("layer %q: dedup attribute %q must match %s", l.ID, a, attributeName))
				}
			}
			if n := dd.Numeric; n != nil && (!attributeName.MatchString(n.Attribute) || n.Tolerance < 0 || n.Tolerance >= 1) {
				errs = append(errs, fmt.Errorf("layer %q: dedup.numeric needs an attribute and a tolerance in [0, 1[", l.ID))
			}
		}
		if colorBy := l.Style.ColorBy; colorBy != nil {
			f, ok := l.Filter(colorBy.Attribute)
			if !ok || f.Kind != FilterEnum {
				errs = append(errs, fmt.Errorf("layer %q: style.colorBy attribute %q must be an enum filter", l.ID, colorBy.Attribute))
			}
			for _, vc := range colorBy.Colors {
				if !ok {
					break
				}
				if !f.HasValue(vc.Value) || !hexColor.MatchString(vc.Color) {
					errs = append(errs, fmt.Errorf("layer %q: style.colorBy: %q → %q is not a declared value with a #rrggbb colour", l.ID, vc.Value, vc.Color))
				}
			}
		}
		switch s := l.Style.SizeBy; {
		case s == nil:
		case len(s.Sizes) > 0:
			f, ok := l.Filter(s.Attribute)
			if !ok || f.Kind != FilterEnum || s.Max != 0 {
				errs = append(errs, fmt.Errorf("layer %q: style.sizeBy sizes need an enum filter attribute and no max", l.ID))
				break
			}
			for _, vs := range s.Sizes {
				if !f.HasValue(vs.Value) || vs.Scale <= 0 || vs.Scale > 1 {
					errs = append(errs, fmt.Errorf("layer %q: style.sizeBy: %q → %v is not a declared value with a scale in ]0, 1]", l.ID, vs.Value, vs.Scale))
				}
			}
		case !attributeName.MatchString(s.Attribute) || s.Max <= 0:
			errs = append(errs, fmt.Errorf("layer %q: style.sizeBy needs an attribute and a positive max", l.ID))
		case shown[s.Attribute] != DisplayNumber:
			// The sheet ranks by this attribute and labels the rank with its display label.
			errs = append(errs, fmt.Errorf("layer %q: style.sizeBy attribute %q must be listed in attributes as a number", l.ID, s.Attribute))
		}
		errs = append(errs, l.validateIcons()...)
		attributes := map[string]bool{}
		for _, f := range l.Filters {
			if !attributeName.MatchString(f.Attribute) {
				errs = append(errs, fmt.Errorf("layer %q: filter attribute %q must match %s", l.ID, f.Attribute, attributeName))
			}
			if reservedAttributes[f.Attribute] {
				errs = append(errs, fmt.Errorf("layer %q: filter attribute %q is a reserved property name", l.ID, f.Attribute))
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
					if !enumValueShape.MatchString(v.Value) {
						errs = append(errs, fmt.Errorf("layer %q: enum filter %q: value %q must match %s", l.ID, f.Attribute, v.Value, enumValueShape))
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
	series := map[string]bool{}
	for _, sr := range c.Series {
		switch {
		case !enumValueShape.MatchString(sr.ID) || series[sr.ID]:
			errs = append(errs, fmt.Errorf("series %q: missing, malformed or duplicate id", sr.ID))
		case !families[sr.Family]:
			errs = append(errs, fmt.Errorf("series %q: unknown family %q", sr.ID, sr.Family))
		case sr.Label == "" || sr.Unit == "" || sr.Limitations == "" || len(sr.Datasets) == 0:
			errs = append(errs, fmt.Errorf("series %q: label, unit, limitations and datasets are required", sr.ID))
		}
		series[sr.ID] = true
		keys := map[string]bool{}
		for _, k := range sr.Breakdown {
			if !enumValueShape.MatchString(k.Key) || keys[k.Key] || k.Label == "" {
				errs = append(errs, fmt.Errorf("series %q: breakdown key %q: malformed, duplicate or without label", sr.ID, k.Key))
			}
			keys[k.Key] = true
		}
	}
	return errors.Join(errs...)
}

// validateIcons checks the layer's icons: known names, on a point layer, by
// declared values of an enum filter.
func (l Layer) validateIcons() []error {
	st := l.Style
	if st.Icon == "" && st.IconBy == nil {
		return nil
	}
	var errs []error
	if l.GeometryType != GeometryPoint {
		errs = append(errs, fmt.Errorf("layer %q: icons are for point layers only", l.ID))
	}
	if st.Icon != "" && !KnownIcon(st.Icon) {
		errs = append(errs, fmt.Errorf("layer %q: unknown style.icon %q (known: %v)", l.ID, st.Icon, Icons))
	}
	iconBy := st.IconBy
	if iconBy == nil {
		return errs
	}
	if st.Icon == "" {
		// Unlisted values take the layer's icon.
		errs = append(errs, fmt.Errorf("layer %q: style.iconBy needs a style.icon", l.ID))
	}
	f, ok := l.Filter(iconBy.Attribute)
	if !ok || f.Kind != FilterEnum {
		return append(errs, fmt.Errorf("layer %q: style.iconBy attribute %q must be an enum filter", l.ID, iconBy.Attribute))
	}
	for _, vi := range iconBy.Icons {
		if !f.HasValue(vi.Value) || !KnownIcon(vi.Icon) {
			errs = append(errs, fmt.Errorf("layer %q: style.iconBy: %q → %q is not a declared value with a known icon", l.ID, vi.Value, vi.Icon))
		}
	}
	return errs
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
