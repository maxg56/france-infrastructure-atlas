// Package sncf holds the adapters for SNCF Réseau open data (ODbL).
package sncf

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// PortalURL is SNCF's Opendatasoft portal.
const PortalURL = "https://ressources.data.sncf.com"

const (
	odblName = "Open Database License (ODbL) v1.0"
	odblURL  = "https://opendatacommons.org/licenses/odbl/1-0/"
)

var httpClient = &http.Client{Timeout: 10 * time.Minute}

func datasetURL(portal, id string) string {
	return strings.TrimRight(portal, "/") + "/explore/dataset/" + id + "/"
}

// export copies a dataset's full JSON export to w.
func export(ctx context.Context, portal, id string, w io.Writer) error {
	u := strings.TrimRight(portal, "/") + "/api/explore/v2.1/catalog/datasets/" + id + "/exports/json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("export SNCF %s : HTTP %d", id, res.StatusCode)
	}
	_, err = io.Copy(w, res.Body)
	return err
}

// geoShape is Opendatasoft's geo_shape: a GeoJSON Feature wrapping the geometry.
type geoShape struct {
	Geometry json.RawMessage `json:"geometry"`
}
