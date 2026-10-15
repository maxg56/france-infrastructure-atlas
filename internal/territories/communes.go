// Package territories loads the Territoire reference data (communes for now).
package territories

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// CommunesURL lists every commune and municipal arrondissement with its
// centroid (geo.api.gouv.fr, Licence Ouverte v2.0, derived from IGN Admin Express).
const CommunesURL = "https://geo.api.gouv.fr/communes?type=commune-actuelle,arrondissement-municipal&fields=nom,code,codeDepartement,codeRegion,centre&format=json"

var httpClient = &http.Client{Timeout: 5 * time.Minute}

type commune struct {
	Nom             string          `json:"nom"`
	Code            string          `json:"code"`
	CodeDepartement string          `json:"codeDepartement"`
	CodeRegion      string          `json:"codeRegion"`
	Centre          json.RawMessage `json:"centre"`
}

// FetchCommunes downloads the communes reference to w.
func FetchCommunes(ctx context.Context, url string, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("fetch communes: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch communes: HTTP %d", res.StatusCode)
	}
	_, err = io.Copy(w, res.Body)
	return err
}

// LoadCommunes replaces the communes reference with the content of r
// (geo.api.gouv.fr JSON format), atomically.
func LoadCommunes(ctx context.Context, pool *pgxpool.Pool, r io.Reader) error {
	var communes []commune
	if err := json.NewDecoder(r).Decode(&communes); err != nil {
		return fmt.Errorf("parse communes: %w", err)
	}
	rows := make([][]any, 0, len(communes))
	for _, c := range communes {
		// Some overseas or special communes have no centre or region: skip them.
		if c.Code == "" || c.CodeRegion == "" || c.CodeDepartement == "" || len(c.Centre) == 0 {
			continue
		}
		rows = append(rows, []any{c.Code, c.Nom, c.CodeDepartement, c.CodeRegion, string(c.Centre)})
	}
	if len(rows) == 0 {
		return fmt.Errorf("parse communes: no usable commune")
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `CREATE TEMP TABLE communes_staging (code text, nom text, departement text, region text, centre text) ON COMMIT DROP`); err != nil {
		return err
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"communes_staging"},
		[]string{"code", "nom", "departement", "region", "centre"}, pgx.CopyFromRows(rows)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM communes`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO communes (code, nom, departement, region, centre)
		SELECT DISTINCT ON (code) code, nom, departement, region, ST_SetSRID(ST_GeomFromGeoJSON(centre), 4326)
		FROM communes_staging ORDER BY code`); err != nil {
		return fmt.Errorf("load communes: %w", err)
	}
	return tx.Commit(ctx)
}
