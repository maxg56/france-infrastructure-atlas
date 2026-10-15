package httpapi

import (
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/maxg56/france-infrastructure-atlas/internal/geo"
)

const searchLimit = 10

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
	if n := utf8.RuneCountInString(q); n < 2 || n > 100 {
		writeError(w, http.StatusBadRequest, "invalid_parameter", "q doit contenir entre 2 et 100 caractères")
		return
	}
	results, err := geo.Store{Pool: d.DB}.Search(r.Context(), q, searchLimit)
	if err != nil {
		slog.ErrorContext(r.Context(), "search", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors de la recherche")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}
