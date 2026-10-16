package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/maxg56/france-infrastructure-atlas/internal/stats"
)

func (d Deps) statsService() stats.Service {
	return stats.Service{Pool: d.DB, Catalog: d.Catalog, Cache: d.statsCache}
}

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
	d.statsTerritories(w, r, stats.Regions, "region", "regions", "région")
}

func (d Deps) statsDepartements(w http.ResponseWriter, r *http.Request) {
	d.statsTerritories(w, r, stats.Departements, "departement", "departements", "département")
}

func (d Deps) statsTerritories(w http.ResponseWriter, r *http.Request, level stats.Level, param, key, noun string) {
	code := r.URL.Query().Get(param)
	if code != "" && !territoryCode.MatchString(code) {
		writeError(w, http.StatusBadRequest, "invalid_parameter", param+" doit être un code INSEE (ex. 84, 07, 2A)")
		return
	}
	territories, err := d.statsService().Territories(r.Context(), level, code)
	if errors.Is(err, stats.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", noun+" inconnu(e) : "+code)
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "stats "+key, "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "erreur lors du calcul des indicateurs")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{key: territories})
}
