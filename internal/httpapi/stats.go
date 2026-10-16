package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/maxg56/france-infrastructure-atlas/internal/stats"
)

func (d Deps) statsService() stats.Service { return stats.Service{Pool: d.DB, Catalog: d.Catalog} }

func (d Deps) statsOverview(w http.ResponseWriter, r *http.Request) {
	indicators, err := d.statsService().Overview(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "stats overview", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors du calcul des indicateurs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"indicators": indicators})
}

func (d Deps) statsRegions(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("region")
	if code != "" && !territoryCode.MatchString(code) {
		writeError(w, http.StatusBadRequest, "invalid_parameter", "region doit être un code INSEE (ex. 84)")
		return
	}
	regions, err := d.statsService().Regions(r.Context(), code)
	if errors.Is(err, stats.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "région inconnue : "+code)
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "stats regions", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors du calcul des indicateurs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"regions": regions})
}
