// Package httpapi exposes the atlas REST JSON API.
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/maxg56/france-infrastructure-atlas/internal/catalog"
	"github.com/maxg56/france-infrastructure-atlas/internal/stats"
)

// Deps are the API's collaborators.
type Deps struct {
	DB      *pgxpool.Pool
	Catalog *catalog.Catalog
	// VersionTTL is how long tile ETags may lag behind a new import (default 5s).
	VersionTTL time.Duration

	versions   *versionCache
	statsCache *stats.Cache
}

// New returns the API handler.
func New(d Deps) http.Handler {
	if d.VersionTTL == 0 {
		d.VersionTTL = 5 * time.Second
	}
	d.versions = newVersionCache(d.VersionTTL)
	d.statsCache = stats.NewCache()
	mux := http.NewServeMux()
	get(mux, "/api/health", d.health)
	get(mux, "/api/v1/layers", d.layers)
	get(mux, "/api/v1/infrastructures", d.infrastructures)
	get(mux, "/api/v1/infrastructures/{id}", d.infrastructure)
	get(mux, "/api/v1/datasets", d.datasets)
	get(mux, "/api/v1/tiles/{layer}/{z}/{x}/{y}", d.tile)
	get(mux, "/api/v1/regions", d.regions)
	get(mux, "/api/v1/search", d.search)
	get(mux, "/api/v1/stats/overview", d.statsOverview)
	get(mux, "/api/v1/stats/regions", d.statsRegions)
	get(mux, "/api/v1/stats/departements", d.statsDepartements)
	get(mux, "/api/v1/export", d.export)
	get(mux, "/api/v1/analytics/{analysis}", d.analytics)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "route inconnue : "+r.Method+" "+r.URL.Path)
	})
	return mux
}

// get registers a read-only route. The pattern carries no method so that a
// wrong method gets a 405 in the uniform error format rather than falling
// through to the catch-all 404.
func get(mux *http.ServeMux, path string, h http.HandlerFunc) {
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "méthode non autorisée : "+r.Method)
			return
		}
		h(w, r)
	})
}

func (d Deps) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := d.DB.Ping(ctx); err != nil {
		slog.WarnContext(r.Context(), "health: database unreachable", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded", "database": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "database": "ok"})
}

func (d Deps) layers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, d.servedCatalog(r.Context()))
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("write response", "error", err)
	}
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]apiError{"error": {Code: code, Message: message}})
}
