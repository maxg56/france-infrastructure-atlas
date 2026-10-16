// Package ourairports imports the airports of metropolitan France from
// OurAirports (public domain).
package ourairports

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
)

// DataURL is the OurAirports export.
const DataURL = "https://davidmegginson.github.io/ourairports-data/airports.csv"

var httpClient = &http.Client{Timeout: 5 * time.Minute}

// Adapter imports airports with scheduled passenger service.
type Adapter struct{ url string }

// NewAdapter returns the adapter reading the CSV at url.
func NewAdapter(url string) Adapter { return Adapter{url: url} }

func (Adapter) Dataset() ingestion.Dataset {
	return ingestion.Dataset{
		ID:               "ourairports-aeroports",
		Name:             "Aéroports (OurAirports)",
		Publisher:        "OurAirports (contributeurs)",
		License:          "Domaine public",
		LicenseURL:       "https://ourairports.com/data/",
		SourceURL:        "https://ourairports.com/countries/FR/",
		ValidationStatus: ingestion.Approved,
		Attributes:       []string{"iata", "icao", "commune"},
	}
}

func (a Adapter) Fetch(ctx context.Context, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url, nil)
	if err != nil {
		return err
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("OurAirports : HTTP %d", res.StatusCode)
	}
	_, err = io.Copy(w, res.Body)
	return err
}

func (a Adapter) Parse(r io.Reader, sink ingestion.Sink) error {
	cr := csv.NewReader(r)
	header, err := cr.Read()
	if err != nil {
		return fmt.Errorf("OurAirports : %w", err)
	}
	col := map[string]int{}
	for i, h := range header {
		col[h] = i
	}
	for _, name := range []string{"ident", "type", "name", "latitude_deg", "longitude_deg", "iso_country", "scheduled_service", "icao_code", "iata_code", "municipality"} {
		if _, ok := col[name]; !ok {
			return fmt.Errorf("OurAirports : colonne %s absente", name)
		}
	}
	for {
		row, err := cr.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("OurAirports : %w", err)
		}
		get := func(name string) string { return row[col[name]] }
		// Overseas territories are separate countries in OurAirports.
		if get("iso_country") != "FR" {
			sink.Skip("hors périmètre (étranger ou outre-mer)")
			continue
		}
		// Airports with scheduled flights only: aerodromes, heliports and
		// military bases are left out.
		var subcategory string
		switch {
		case get("scheduled_service") != "yes":
		case get("type") == "large_airport":
			subcategory = "grand-aeroport"
		case get("type") == "medium_airport":
			subcategory = "aeroport-regional"
		}
		if subcategory == "" {
			sink.Skip("hors périmètre (sans vols réguliers)")
			continue
		}
		lat, errLat := strconv.ParseFloat(get("latitude_deg"), 64)
		lon, errLon := strconv.ParseFloat(get("longitude_deg"), 64)
		if errLat != nil || errLon != nil {
			sink.Skip("sans localisation")
			continue
		}
		geometry, err := json.Marshal(map[string]any{"type": "Point", "coordinates": []float64{lon, lat}})
		if err != nil {
			return err
		}
		attrs := map[string]any{"iata": get("iata_code"), "icao": get("icao_code"), "commune": get("municipality")}
		for i, h := range header {
			if _, ok := attrs[h]; !ok {
				attrs[h] = row[i]
			}
		}
		if err := sink.Emit(ingestion.Record{
			SourceID:    get("ident"),
			Name:        strings.TrimSpace(get("name")),
			Layer:       "aeroports",
			Subcategory: subcategory,
			Geometry:    geometry,
			Attributes:  attrs,
		}); err != nil {
			return err
		}
	}
}
