package httpapi

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
	"github.com/maxg56/france-infrastructure-atlas/internal/geo"
)

// maxExport bounds one export; a larger selection must be narrowed.
const maxExport = 50_000

// odblNotice reminds the share-alike obligation of ODbL data.
const odblNotice = "Données sous licence ODbL : toute base de données dérivée doit être diffusée sous la même licence, avec mention de la source."

// exportSource is the provenance written with every export.
type exportSource struct {
	Name       string `json:"name"`
	Publisher  string `json:"publisher"`
	License    string `json:"license"`
	LicenseURL string `json:"licenseUrl"`
	SourceURL  string `json:"sourceUrl"`
}

func (d Deps) export(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	if format != "csv" && format != "geojson" {
		writeError(w, http.StatusBadRequest, "invalid_parameter", "format doit valoir csv ou geojson")
		return
	}
	q, err := d.parseQuery(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_parameter", err.Error())
		return
	}
	layer, _ := d.Catalog.Layer(q.Layer)
	if layer.Analytics != nil {
		writeError(w, http.StatusForbidden, "export_forbidden",
			"la couche « "+layer.Label+" » montre les résultats d'une analyse, dérivés de ses sources : pas d'export de fichier")
		return
	}
	if !layer.ExportAllowed {
		writeError(w, http.StatusForbidden, "export_forbidden",
			"la licence des données de la couche « "+layer.Label+" » n'autorise pas leur redistribution : export indisponible")
		return
	}
	store := geo.Store{Pool: d.DB}
	datasets, err := store.Datasets(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "export datasets", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors de l'export")
		return
	}
	sources := map[string]exportSource{}
	var sourceList []exportSource
	for _, ds := range datasets {
		if ds.Published && slices.Contains(layer.Datasets, ds.ID) {
			s := exportSource{Name: ds.Name, Publisher: ds.Publisher, License: ds.License, LicenseURL: ds.LicenseURL, SourceURL: ds.SourceURL}
			sources[ds.ID] = s
			sourceList = append(sourceList, s)
		}
	}

	var features []geo.Feature
	q.Limit = maxLimit
	for {
		page, err := store.List(r.Context(), q)
		if err != nil {
			slog.ErrorContext(r.Context(), "export", "error", err)
			writeError(w, http.StatusInternalServerError, "internal", "erreur lors de l'export")
			return
		}
		features = append(features, page.Features...)
		if len(features) > maxExport {
			writeError(w, http.StatusRequestEntityTooLarge, "too_many",
				fmt.Sprintf("plus de %d objets : réduisez l'emprise ou ajoutez des filtres", maxExport))
			return
		}
		if page.NextCursor == nil {
			break
		}
		// The cursor is the last id of the page.
		q.After = page.Features[len(page.Features)-1].ID
	}

	if format == "geojson" {
		w.Header().Set("Content-Type", "application/geo+json")
		w.Header().Set("Content-Disposition", `attachment; filename="`+layer.ID+`.geojson"`)
		body := map[string]any{
			"type": "FeatureCollection", "name": layer.Label, "attribution": layer.Attribution,
			"sources": sourceList, "features": features,
		}
		if isODbL(sourceList) {
			body["licenseNotice"] = odblNotice
		}
		if features == nil {
			body["features"] = []geo.Feature{}
		}
		if err := json.NewEncoder(w).Encode(body); err != nil {
			slog.ErrorContext(r.Context(), "export write", "error", err)
		}
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+layer.ID+`.csv"`)
	if err := writeCSV(w, layer, features, sources); err != nil {
		slog.ErrorContext(r.Context(), "export write", "error", err)
	}
}

func (s exportSource) odbl() bool {
	return s.License == "ODbL" || s.LicenseURL == "https://opendatacommons.org/licenses/odbl/"
}

func isODbL(sources []exportSource) bool { return slices.ContainsFunc(sources, exportSource.odbl) }

// exportAttributes are the public attributes written as CSV columns: those
// of the detail sheet, then the filtered ones.
func exportAttributes(layer catalog.Layer) []string {
	var out []string
	for _, a := range layer.Attributes {
		out = append(out, a.Attribute)
	}
	for _, f := range layer.Filters {
		if f.Attribute != "subcategory" && !slices.Contains(out, f.Attribute) {
			out = append(out, f.Attribute)
		}
	}
	return out
}

// writeCSV writes one row per object: identity, territory, position (a point,
// or the GeoJSON geometry of lines and areas), public attributes, and the
// source and licence of the row.
func writeCSV(w http.ResponseWriter, layer catalog.Layer, features []geo.Feature, sources map[string]exportSource) error {
	attrs := exportAttributes(layer)
	point := layer.GeometryType == catalog.GeometryPoint
	header := []string{"id", "nom", "sous_categorie", "region", "departement"}
	if point {
		header = append(header, "longitude", "latitude")
	} else {
		header = append(header, "geometrie_geojson")
	}
	header = append(header, attrs...)
	header = append(header, "source", "licence", "url_source", "attribution")
	odbl := isODbL(slices.Collect(maps.Values(sources)))
	if odbl {
		header = append(header, "mention_licence")
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, f := range features {
		p := f.Properties
		row := []string{f.ID, cellText(p["name"]), cellText(p["subcategory"]), cellText(p["region"]), cellText(p["departement"])}
		if point {
			var g struct {
				Coordinates []float64 `json:"coordinates"`
			}
			_ = json.Unmarshal(f.Geometry, &g)
			lon, lat := "", ""
			if len(g.Coordinates) == 2 {
				lon, lat = cellText(g.Coordinates[0]), cellText(g.Coordinates[1])
			}
			row = append(row, lon, lat)
		} else {
			row = append(row, string(f.Geometry))
		}
		for _, a := range attrs {
			row = append(row, cellText(p[a]))
		}
		s := sources[cellText(p["dataset"])]
		row = append(row, s.Publisher+" — "+s.Name, s.License, s.SourceURL, layer.Attribution)
		if odbl {
			notice := ""
			if s.odbl() {
				notice = odblNotice
			}
			row = append(row, notice)
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// cellText writes a property value in a CSV cell.
func cellText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}
