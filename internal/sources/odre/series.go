package odre

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/territories"
)

// SeriesSource describes a yearly ODRE table imported as a statistical series.
type SeriesSource struct {
	// DatasetID is the atlas Dataset; ODREID the dataset on the portal.
	DatasetID, Name, ODREID string
	// Series is the catalog series the values feed.
	Series string
	// Regional tables have one row per région and year; national ones one per year.
	Regional bool
	// Columns maps a numeric field of the table to a breakdown key ("" for a single value).
	Columns []Column
}

// Column is a numeric field of an ODRE table.
type Column struct{ Field, Key string }

// filieres maps each table field to its filière, by name.
func filieres(fields map[string]string) []Column {
	cols := make([]Column, 0, len(fields))
	for _, key := range []string{"nucleaire", "thermique", "hydraulique", "eolien", "solaire", "bioenergies"} {
		if f, ok := fields[key]; ok {
			cols = append(cols, Column{Field: f, Key: key})
		}
	}
	return cols
}

var (
	// RegionalProduction is « Production régionale annuelle par filière » (GWh, since 2008).
	RegionalProduction = SeriesSource{
		DatasetID: "odre-production-regionale", Name: "Production régionale annuelle par filière",
		ODREID: "prod-region-annuelle-filiere", Series: "production-electrique", Regional: true,
		Columns: filieres(map[string]string{
			"nucleaire": "production_nucleaire", "thermique": "production_thermique", "hydraulique": "production_hydraulique",
			"eolien": "production_eolienne", "solaire": "production_solaire", "bioenergies": "production_bioenergies",
		}),
	}
	// RegionalConsumption is « Consommation annuelle brute régionale » (electricity, GWh, RTE).
	RegionalConsumption = SeriesSource{
		DatasetID: "odre-consommation-regionale", Name: "Consommation annuelle brute régionale",
		ODREID: "consommation-annuelle-brute-regionale", Series: "consommation-electrique", Regional: true,
		Columns: []Column{{Field: "consommation_brute_electricite_rte"}},
	}
	// NationalConsumption is « Consommation annuelle brute » (electricity, GWh, RTE).
	NationalConsumption = SeriesSource{
		DatasetID: "odre-consommation-nationale", Name: "Consommation annuelle brute",
		ODREID: "consommation-annuelle-brute", Series: "consommation-electrique",
		Columns: []Column{{Field: "consommation_brute_electricite_rte"}},
	}
	// NationalCapacity is « Parc national annuel de production par filière » (MW).
	// The fuel oil, coal and gas details are part of thermique_fossile.
	NationalCapacity = SeriesSource{
		DatasetID: "odre-parc-national", Name: "Parc national annuel de production par filière",
		ODREID: "parc-prod-par-filiere", Series: "parc-installe",
		Columns: filieres(map[string]string{
			"nucleaire": "parc_nucleaire", "thermique": "parc_thermique_fossile", "hydraulique": "parc_hydraulique",
			"eolien": "parc_eolien", "solaire": "parc_solaire", "bioenergies": "parc_bioenergie",
		}),
	}
	// RegionalCapacity is « Parc régional annuel de production éolien et solaire » (MW).
	RegionalCapacity = SeriesSource{
		DatasetID: "odre-parc-regional", Name: "Parc régional annuel de production éolien et solaire",
		ODREID: "parc-regional-annuel-prod-eolien-solaire", Series: "parc-eolien-solaire", Regional: true,
		Columns: []Column{{Field: "parc_installe_eolien", Key: "eolien"}, {Field: "parc_installe_solaire", Key: "solaire"}},
	}
)

// SeriesAdapter imports one yearly ODRE table as series values.
type SeriesAdapter struct {
	portal string
	src    SeriesSource
}

// NewSeriesAdapter returns the adapter of src, reading from the given portal base URL.
func NewSeriesAdapter(portal string, src SeriesSource) SeriesAdapter {
	return SeriesAdapter{portal: strings.TrimRight(portal, "/"), src: src}
}

func (a SeriesAdapter) Dataset() ingestion.Dataset {
	return ingestion.Dataset{
		ID:               a.src.DatasetID,
		Name:             a.src.Name,
		Publisher:        "ODRE (RTE, GRTgaz, Teréga et gestionnaires de réseaux)",
		License:          "Licence Ouverte v2.0 (Etalab)",
		LicenseURL:       "https://www.etalab.gouv.fr/licence-ouverte-open-licence/",
		SourceURL:        PortalURL + "/explore/dataset/" + a.src.ODREID + "/",
		ValidationStatus: ingestion.Approved,
	}
}

func (a SeriesAdapter) Fetch(ctx context.Context, w io.Writer) error {
	fields := []string{"annee"}
	if a.src.Regional {
		fields = append(fields, "code_insee_region")
	}
	for _, c := range a.src.Columns {
		fields = append(fields, c.Field)
	}
	u := a.portal + "/api/explore/v2.1/catalog/datasets/" + a.src.ODREID + "/exports/json?" +
		url.Values{"select": {strings.Join(fields, ",")}}.Encode()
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
		return fmt.Errorf("ODRE export %s: HTTP %d", a.src.ODREID, res.StatusCode)
	}
	_, err = io.Copy(w, res.Body)
	return err
}

func (a SeriesAdapter) Parse(r io.Reader, sink ingestion.Sink) error {
	var rows []map[string]any
	if err := json.NewDecoder(r).Decode(&rows); err != nil {
		return fmt.Errorf("ODRE export %s: %w", a.src.ODREID, err)
	}
	for _, row := range rows {
		year, _ := row["annee"].(string)
		if len(year) < 4 {
			sink.Skip("année absente")
			continue
		}
		year = year[:4]
		territory := ""
		if a.src.Regional {
			territory, _ = row["code_insee_region"].(string)
			if !territories.IsMetropolitanRegion(territory) {
				sink.Skip("hors périmètre (outre-mer ou région inconnue)")
				continue
			}
		}
		emitted := false
		for _, c := range a.src.Columns {
			// A missing value is left out, never replaced by zero.
			v, ok := number(row[c.Field])
			if !ok {
				continue
			}
			emitted = true
			if err := sink.EmitPoint(ingestion.Point{
				Series: a.src.Series, Territory: territory, Period: year, Key: c.Key, Value: v,
			}); err != nil {
				return err
			}
		}
		if !emitted {
			sink.Skip("aucune valeur publiée")
		}
	}
	return nil
}

// number reads a JSON number, or a decimal string ("2974,165").
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case string:
		f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(n), ",", "."), 64)
		return f, err == nil
	}
	return 0, false
}
