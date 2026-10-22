package httpapi

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
	"github.com/maxg56/france-infrastructure-atlas/internal/geo"
)

// parseAttributeFilters reads attr.<name>, attr.<name>.min and attr.<name>.max.
// Only filters declared by the layer in the catalog are accepted.
func parseAttributeFilters(layer catalog.Layer, p url.Values) ([]geo.AttributeFilter, error) {
	byAttr := map[string]*geo.AttributeFilter{}
	var order []string
	get := func(attr string) *geo.AttributeFilter {
		f, ok := byAttr[attr]
		if !ok {
			f = &geo.AttributeFilter{Attribute: attr}
			byAttr[attr] = f
			order = append(order, attr)
		}
		return f
	}

	keys := make([]string, 0, len(p))
	for k := range p {
		if strings.HasPrefix(k, "attr.") {
			keys = append(keys, k)
		}
	}
	// Deterministic error messages.
	slices.Sort(keys)

	for _, key := range keys {
		name := strings.TrimPrefix(key, "attr.")
		bound := ""
		if base, b, ok := strings.Cut(name, "."); ok && (b == "min" || b == "max") {
			name, bound = base, b
		}
		decl, ok := layer.Filter(name)
		if !ok {
			return nil, fmt.Errorf("filtre non déclaré pour la couche %s : %s", layer.ID, key)
		}
		if len(p[key]) > 1 {
			return nil, fmt.Errorf("%s est répété : séparez les valeurs par des virgules", key)
		}
		value := p.Get(key)
		switch {
		case decl.Kind == catalog.FilterRange && bound != "":
			n, err := strconv.ParseFloat(value, 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
				return nil, fmt.Errorf("%s doit être un nombre", key)
			}
			if bound == "min" {
				get(name).Min = &n
			} else {
				get(name).Max = &n
			}
		case decl.Kind == catalog.FilterEnum && bound == "":
			values := strings.Split(value, ",")
			for _, v := range values {
				if !layer.AllowsValue(decl, v) {
					return nil, fmt.Errorf("valeur non déclarée pour %s : %q", key, v)
				}
			}
			get(name).Values = values
		case decl.Kind == catalog.FilterBool && bound == "":
			b, err := strconv.ParseBool(value)
			if err != nil {
				return nil, fmt.Errorf("%s doit valoir true ou false", key)
			}
			get(name).Bool = &b
		default:
			return nil, fmt.Errorf("%s ne correspond pas au type du filtre %s (%s)", key, name, decl.Kind)
		}
	}

	out := make([]geo.AttributeFilter, 0, len(order))
	for _, attr := range order {
		f := byAttr[attr]
		if f.Min != nil && f.Max != nil && *f.Min > *f.Max {
			return nil, errors.New("attr." + attr + ".min est supérieur à attr." + attr + ".max")
		}
		out = append(out, *f)
	}
	return out, nil
}
