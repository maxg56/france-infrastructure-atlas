// Package odre holds the adapters for ODRE (Open Data Réseaux Énergies).
package odre

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/territories"
)

// httpClient bounds a stalled export instead of leaving the ImportJob running forever.
var httpClient = &http.Client{Timeout: 10 * time.Minute}

// PortalURL is ODRE's Opendatasoft portal.
const PortalURL = "https://odre.opendatasoft.com"

const registreID = "registre-national-installation-production-stockage-electricite-agrege"

// Installations below this power are out of the atlas's scope (« grandes
// infrastructures »); the registry has ~140k rows, mostly small solar.
const minPowerKW = 1000

// ProductionAdapter imports the national registry of electricity production
// and storage installations. The registry has no coordinates: installations
// are located at the centroid of their commune.
type ProductionAdapter struct {
	portal string
}

// NewProductionAdapter returns the adapter reading from the given portal base URL.
func NewProductionAdapter(portal string) ProductionAdapter {
	return ProductionAdapter{portal: strings.TrimRight(portal, "/")}
}

func (ProductionAdapter) Dataset() ingestion.Dataset {
	return ingestion.Dataset{
		ID:               "odre-registre-production",
		Name:             "Registre national des installations de production et de stockage d'électricité",
		Publisher:        "ODRE (RTE, Enedis et gestionnaires de réseaux)",
		License:          "Licence Ouverte v2.0 (Etalab)",
		LicenseURL:       "https://www.etalab.gouv.fr/licence-ouverte-open-licence/",
		SourceURL:        PortalURL + "/explore/dataset/" + registreID + "/",
		ValidationStatus: ingestion.Approved,
		// Connection details (poste source, tension and mode of connection,
		// S3REnR) are deliberately left out.
		Attributes: []string{
			"filiere", "technologie", "combustible", "puissance_mw", "statut",
			"date_mise_en_service", "nb_groupes",
		},
	}
}

func (a ProductionAdapter) Fetch(ctx context.Context, w io.Writer) error {
	q := url.Values{
		"where": {fmt.Sprintf("nbinstallations = 1 AND puismaxinstallee >= %d", minPowerKW)},
	}
	u := a.portal + "/api/explore/v2.1/catalog/datasets/" + registreID + "/exports/json?" + q.Encode()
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
		return fmt.Errorf("ODRE export: HTTP %d", res.StatusCode)
	}
	_, err = io.Copy(w, res.Body)
	return err
}

type row struct {
	Nom          string   `json:"nominstallation"`
	CodeEIC      *string  `json:"codeeicresourceobject"`
	Commune      string   `json:"codeinseecommune"`
	Region       string   `json:"coderegion"`
	CodeFiliere  string   `json:"codefiliere"`
	Filiere      string   `json:"filiere"`
	Technologie  *string  `json:"technologie"`
	Combustible  *string  `json:"combustible"`
	PuissanceKW  *float64 `json:"puismaxinstallee"`
	NbGroupes    *int     `json:"nbgroupes"`
	NbInstall    *int     `json:"nbinstallations"`
	Regime       *string  `json:"regime"`
	MiseEnSevice *string  `json:"datemiseenservice_date"`
}

func (a ProductionAdapter) Parse(r io.Reader, sink ingestion.Sink) error {
	dec := json.NewDecoder(r)
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("ODRE export: %w", err)
	}
	for dec.More() {
		var msg json.RawMessage
		if err := dec.Decode(&msg); err != nil {
			return fmt.Errorf("ODRE export: %w", err)
		}
		var rw row
		var raw map[string]any
		if err := json.Unmarshal(msg, &rw); err != nil {
			return fmt.Errorf("ODRE export: %w", err)
		}
		if err := json.Unmarshal(msg, &raw); err != nil {
			return fmt.Errorf("ODRE export: %w", err)
		}
		if rw.NbInstall == nil || *rw.NbInstall != 1 || rw.PuissanceKW == nil || *rw.PuissanceKW < minPowerKW {
			sink.Skip("hors périmètre (agrégat ou < 1 MW)")
			continue
		}
		// Overseas codes: région 01–08, or communes 97xxx/98xxx when the région is missing.
		if (rw.Region != "" && !territories.IsMetropolitanRegion(rw.Region)) ||
			strings.HasPrefix(rw.Commune, "97") || strings.HasPrefix(rw.Commune, "98") {
			sink.Skip("hors périmètre (outre-mer)")
			continue
		}
		attrs := map[string]any{
			"filiere":              rw.Filiere,
			"technologie":          deref(rw.Technologie),
			"combustible":          deref(rw.Combustible),
			"puissance_mw":         *rw.PuissanceKW / 1000,
			"statut":               deref(rw.Regime),
			"date_mise_en_service": deref(rw.MiseEnSevice),
			"nb_groupes":           rw.NbGroupes,
		}
		// Raw fields are passed through too: the pipeline's whitelist is what
		// guarantees they never reach the API.
		for k, v := range raw {
			if _, ok := attrs[k]; !ok {
				attrs[k] = v
			}
		}
		if err := sink.Emit(ingestion.Record{
			SourceID:    sourceID(rw),
			Name:        rw.Nom,
			Layer:       "production-installations",
			Subcategory: filiere(rw.CodeFiliere),
			CommuneCode: rw.Commune,
			Attributes:  attrs,
		}); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("ODRE export: %w", err)
	}
	return nil
}

// sourceID is the EIC code when published, otherwise a hash of the fields
// that identify an installation.
func sourceID(r row) string {
	if r.CodeEIC != nil && *r.CodeEIC != "" {
		return *r.CodeEIC
	}
	h := sha256.Sum256([]byte(strings.Join([]string{
		r.Nom, r.Commune, r.CodeFiliere, deref(r.MiseEnSevice), fmt.Sprint(deref(r.PuissanceKW)),
	}, "|")))
	return "h" + hex.EncodeToString(h[:8])
}

// filiere normalizes ODRE's codeFiliere into the atlas subcategory.
func filiere(code string) string {
	switch code {
	case "NUCLE":
		return "nucleaire"
	case "HYDLQ":
		return "hydraulique"
	case "EOLIE":
		return "eolien"
	case "SOLAI":
		return "solaire"
	case "BIOEN":
		return "bioenergies"
	case "THERM":
		return "thermique"
	case "STOCK":
		return "stockage"
	case "MARIN":
		return "energies-marines"
	case "GEOTH":
		return "geothermie"
	default:
		return "autre"
	}
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
