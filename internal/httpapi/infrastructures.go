package httpapi

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
	"github.com/maxg56/france-infrastructure-atlas/internal/geo"
)

// territoryCode matches INSEE région and département codes.
var territoryCode = regexp.MustCompile(`^([0-9]{2,3}|2[AB])$`)

const (
	defaultLimit = 500
	maxLimit     = 2000
)

func (d Deps) infrastructures(w http.ResponseWriter, r *http.Request) {
	q, err := d.parseQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_parameter", err.Error())
		return
	}
	page, err := geo.Store{Pool: d.DB}.List(r.Context(), q)
	if err != nil {
		slog.ErrorContext(r.Context(), "list infrastructures", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors de la lecture des infrastructures")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (d Deps) parseQuery(r *http.Request) (geo.Query, error) {
	p := r.URL.Query()
	if p.Get("layer") == "" {
		return geo.Query{}, errors.New("paramètre layer obligatoire")
	}
	layer, ok := d.Catalog.Layer(p.Get("layer"))
	if !ok {
		return geo.Query{}, errors.New("couche inconnue : " + p.Get("layer"))
	}
	q, err := parseFilters(layer, p)
	if err != nil {
		return q, err
	}
	q.Limit = defaultLimit
	if v := p.Get("bbox"); v != "" {
		bbox, err := parseBBox(v)
		if err != nil {
			return q, err
		}
		q.BBox = &bbox
	}
	if v := p.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			return q, errors.New("limit doit être un entier entre 1 et " + strconv.Itoa(maxLimit))
		}
		q.Limit = n
	}
	if v := p.Get("cursor"); v != "" {
		after, err := geo.DecodeCursor(v)
		if err != nil {
			return q, errors.New("cursor invalide")
		}
		q.After = after
	}
	return q, nil
}

// parseFilters reads the territory and attribute filters shared by the list
// and the tiles.
func parseFilters(layer catalog.Layer, p url.Values) (geo.Query, error) {
	q := geo.Query{Layer: layer.ID}
	for _, f := range []struct {
		param string
		dst   *string
	}{{"region", &q.Region}, {"departement", &q.Departement}} {
		if v := p.Get(f.param); v != "" {
			if !territoryCode.MatchString(v) {
				return q, errors.New(f.param + " doit être un code INSEE (ex. 84, 07, 2A)")
			}
			*f.dst = v
		}
	}
	if v := strings.TrimSpace(p.Get("q")); v != "" {
		if err := checkSearchText(v); err != nil {
			return q, err
		}
		q.Name = v
	}
	attrs, err := parseAttributeFilters(layer, p)
	if err != nil {
		return q, err
	}
	q.Attributes = attrs
	return q, nil
}

// parseBBox reads "minLon,minLat,maxLon,maxLat" in EPSG:4326.
func parseBBox(v string) (geo.BBox, error) {
	invalid := errors.New("bbox doit valoir minLon,minLat,maxLon,maxLat (EPSG:4326)")
	parts := strings.Split(v, ",")
	if len(parts) != 4 {
		return geo.BBox{}, invalid
	}
	var n [4]float64
	for i, part := range parts {
		f, err := strconv.ParseFloat(strings.TrimSpace(part), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return geo.BBox{}, invalid
		}
		n[i] = f
	}
	b := geo.BBox{MinLon: n[0], MinLat: n[1], MaxLon: n[2], MaxLat: n[3]}
	if b.MinLon >= b.MaxLon || b.MinLat >= b.MaxLat ||
		b.MinLon < -180 || b.MaxLon > 180 || b.MinLat < -90 || b.MaxLat > 90 {
		return geo.BBox{}, invalid
	}
	return b, nil
}

func (d Deps) infrastructure(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// Rank within the région by the layer's size attribute (e.g. power), when it declares one.
	rankBy := func(layerID string) string {
		if layer, ok := d.Catalog.Layer(layerID); ok && layer.Style.SizeBy != nil {
			return layer.Style.SizeBy.Attribute
		}
		return ""
	}
	detail, err := geo.Store{Pool: d.DB}.Get(r.Context(), id, rankBy)
	if err == nil {
		// Like the list, only layers the catalog exposes are served.
		if _, ok := d.Catalog.Layer(detail.Layer); !ok {
			err = geo.ErrNotFound
		}
	}
	if errors.Is(err, geo.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "infrastructure inconnue : "+id)
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "get infrastructure", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors de la lecture de l'infrastructure")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (d Deps) datasets(w http.ResponseWriter, r *http.Request) {
	list, err := geo.Store{Pool: d.DB}.Datasets(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "list datasets", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors de la lecture des jeux de données")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"datasets": list})
}
