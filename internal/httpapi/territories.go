package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/maxg56/france-infrastructure-atlas/internal/geo"
)

const (
	searchLimit               = 10
	infrastructureSearchLimit = 5
)

// checkSearchText bounds a search text (place or infrastructure name).
func checkSearchText(q string) error {
	if n := utf8.RuneCountInString(q); n < 2 || n > 100 {
		return errors.New("q doit contenir entre 2 et 100 caractères")
	}
	return nil
}

func (d Deps) regions(w http.ResponseWriter, r *http.Request) {
	t, err := geo.Store{Pool: d.DB}.Territories(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "list territories", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors de la lecture des territoires")
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (d Deps) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if err := checkSearchText(q); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_parameter", err.Error())
		return
	}
	store := geo.Store{Pool: d.DB}
	results, err := store.Search(r.Context(), q, searchLimit)
	if err != nil {
		slog.ErrorContext(r.Context(), "search", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors de la recherche")
		return
	}
	// Only layers of Infrastructures the catalog exposes are searched.
	layers := make([]string, 0, len(d.Catalog.Layers))
	for _, l := range d.Catalog.Layers {
		if l.Analytics == nil {
			layers = append(layers, l.ID)
		}
	}
	infrastructures, err := store.SearchInfrastructures(r.Context(), q, layers, infrastructureSearchLimit)
	if err != nil {
		slog.ErrorContext(r.Context(), "search infrastructures", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors de la recherche")
		return
	}
	for i := range infrastructures {
		f := &infrastructures[i]
		layer, _ := d.Catalog.Layer(f.Layer)
		f.Context = strings.Join(slices.DeleteFunc([]string{layer.Label, f.Context}, func(s string) bool { return s == "" }), " · ")
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results, "infrastructures": infrastructures})
}
