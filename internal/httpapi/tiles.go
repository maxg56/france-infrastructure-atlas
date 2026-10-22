package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
	"github.com/maxg56/france-infrastructure-atlas/internal/geo"
)

const maxTileZoom = 22

func (d Deps) tile(w http.ResponseWriter, r *http.Request) {
	layer, ok := d.Catalog.Layer(r.PathValue("layer"))
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "couche inconnue : "+r.PathValue("layer"))
		return
	}
	z, x, y, err := tileCoordinates(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_parameter", err.Error())
		return
	}
	q, err := parseFilters(layer, r.URL.Query())
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_parameter", err.Error())
		return
	}
	store := geo.Store{Pool: d.DB}
	columns := tileColumns(layer)

	// The tile only changes with a new published version of the layer's
	// datasets (a new run of its analysis), or with the columns the catalog
	// asks for: revalidation is cheap and never serves stale data.
	versions, err := d.versions.get(r.Context(), layer.ID, func() (string, error) {
		if a := layer.Analytics; a != nil {
			return analyticsVersion(r.Context(), store, a)
		}
		return store.PublishedVersions(r.Context(), layer.ID, layer.Datasets)
	})
	if err != nil {
		slog.ErrorContext(r.Context(), "tile versions", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors de la lecture de la tuile")
		return
	}
	schema := fmt.Sprint(columns)
	sum := sha256.Sum256([]byte(strings.Join([]string{layer.ID, r.URL.Path, r.URL.Query().Encode(), versions, schema}, "|")))
	etag := `"` + hex.EncodeToString(sum[:12]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if match := r.Header.Get("If-None-Match"); match != "" && match == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	tile, err := store.Tile(r.Context(), geo.TileQuery{Query: q, Z: z, X: x, Y: y, Columns: columns})
	if err != nil {
		slog.ErrorContext(r.Context(), "tile", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors de la génération de la tuile")
		return
	}
	if tile == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.mapbox-vector-tile")
	_, _ = w.Write(tile)
}

func tileCoordinates(r *http.Request) (z, x, y int, err error) {
	var n [3]int
	for i, name := range []string{"z", "x", "y"} {
		v, convErr := strconv.Atoi(r.PathValue(name))
		if convErr != nil || v < 0 {
			return 0, 0, 0, fmt.Errorf("coordonnée de tuile invalide : %s", name)
		}
		n[i] = v
	}
	z, x, y = n[0], n[1], n[2]
	if z > maxTileZoom || x >= 1<<z || y >= 1<<z {
		return 0, 0, 0, errors.New("tuile hors limites")
	}
	return z, x, y, nil
}

// tileColumns are the attributes the map needs from tiles: filtered, size
// and colour attributes, typed like their filters, and the group label of a
// typology (for the tooltip).
func tileColumns(layer catalog.Layer) []geo.TileColumn {
	seen := map[string]bool{"subcategory": true}
	var cols []geo.TileColumn
	add := func(name string, kind geo.ColumnKind) {
		if !seen[name] {
			seen[name] = true
			cols = append(cols, geo.TileColumn{Name: name, Kind: kind})
		}
	}
	if attr := layer.Style.SizeAttribute(); attr != "" {
		add(attr, geo.NumberColumn)
	}
	for _, f := range layer.Filters {
		switch f.Kind {
		case catalog.FilterRange:
			add(f.Attribute, geo.NumberColumn)
		case catalog.FilterBool:
			add(f.Attribute, geo.BoolColumn)
		default:
			add(f.Attribute, geo.TextColumn)
		}
	}
	if a := layer.Analytics; a != nil && a.Groups != nil {
		add(a.Groups.Label, geo.TextColumn)
	}
	return cols
}

// versionCache keeps the published versions of a layer's data for a few
// seconds, sparing a query per tile (a view loads dozens); an import or a new
// run shows up within ttl.
type versionCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	entries map[string]cachedVersions
}

type cachedVersions struct {
	key     string
	expires time.Time
}

func newVersionCache(ttl time.Duration) *versionCache {
	return &versionCache{ttl: ttl, entries: map[string]cachedVersions{}}
}

// get returns the cached version key of a layer, or loads it.
func (c *versionCache) get(ctx context.Context, layer string, load func() (string, error)) (string, error) {
	c.mu.Lock()
	e, ok := c.entries[layer]
	c.mu.Unlock()
	if ok && time.Now().Before(e.expires) {
		return e.key, nil
	}
	key, err := load()
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	c.entries[layer] = cachedVersions{key: key, expires: time.Now().Add(c.ttl)}
	c.mu.Unlock()
	return key, nil
}
