// Package georisques imports large industrial sites from the classified
// installations (ICPE) published by Géorisques.
package georisques

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
)

// APIURL is Géorisques.
const APIURL = "https://georisques.gouv.fr"

var httpClient = &http.Client{Timeout: 5 * time.Minute}

// sectors are the NAF divisions kept, with their subcategory and label.
// Only IED establishments (Industrial Emissions Directive: the largest
// installations) are imported.
var sectors = []struct{ naf, subcategory, label string }{
	{"19", "raffinage", "Cokéfaction et raffinage"},
	{"20", "chimie", "Industrie chimique"},
	{"24", "metallurgie", "Métallurgie"},
}

const pageSize = 100

// Adapter imports the IED establishments of the refining, chemical and
// metallurgy sectors.
type Adapter struct{ base string }

// NewAdapter returns the adapter reading from the given Géorisques base URL.
func NewAdapter(base string) Adapter { return Adapter{base: strings.TrimRight(base, "/")} }

func (Adapter) Dataset() ingestion.Dataset {
	return ingestion.Dataset{
		ID:               "georisques-icpe",
		Name:             "Installations classées pour la protection de l'environnement (établissements IED)",
		Publisher:        "Ministère de la Transition écologique (Géorisques)",
		License:          "Licence Ouverte v2.0 (Etalab)",
		LicenseURL:       "https://www.etalab.gouv.fr/licence-ouverte-open-licence/",
		SourceURL:        "https://www.georisques.gouv.fr/risques/installations/donnees",
		ValidationStatus: ingestion.Approved,
		// Seveso status, inspections, documents, headings (rubriques) and
		// identifiers of the company are deliberately left out.
		Attributes: []string{"activite", "regime", "commune", "code_aiot"},
	}
}

type page struct {
	TotalPages int               `json:"total_pages"`
	Data       []json.RawMessage `json:"data"`
}

// Fetch writes every establishment of every sector as one JSON array. The
// API's "next" links point to an internal host: pages are counted instead.
func (a Adapter) Fetch(ctx context.Context, w io.Writer) error {
	if _, err := io.WriteString(w, "["); err != nil {
		return err
	}
	first := true
	for _, s := range sectors {
		for n := 1; ; n++ {
			q := url.Values{"activite": {s.naf}, "ied": {"true"}, "page": {strconv.Itoa(n)}, "page_size": {strconv.Itoa(pageSize)}}
			var p page
			if err := getJSON(ctx, a.base+"/api/v1/installations_classees?"+q.Encode(), &p); err != nil {
				return err
			}
			for _, row := range p.Data {
				if !first {
					if _, err := io.WriteString(w, ","); err != nil {
						return err
					}
				}
				first = false
				if _, err := w.Write(row); err != nil {
					return err
				}
			}
			if n >= p.TotalPages {
				break
			}
		}
	}
	_, err := io.WriteString(w, "]")
	return err
}

func getJSON(ctx context.Context, u string, into any) error {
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
		return fmt.Errorf("Géorisques %s : HTTP %d", u, res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(into)
}

type establishment struct {
	Name      string   `json:"raisonSociale"`
	Insee     string   `json:"codeInsee"`
	Commune   string   `json:"commune"`
	NAF       string   `json:"codeNaf"`
	Longitude *float64 `json:"longitude"`
	Latitude  *float64 `json:"latitude"`
	State     string   `json:"etatActivite"`
	Regime    string   `json:"regime"`
	AIOT      string   `json:"codeAIOT"`
}

func (a Adapter) Parse(r io.Reader, sink ingestion.Sink) error {
	var rows []json.RawMessage
	if err := json.NewDecoder(r).Decode(&rows); err != nil {
		return fmt.Errorf("Géorisques : %w", err)
	}
	for _, raw := range rows {
		var e establishment
		if err := json.Unmarshal(raw, &e); err != nil {
			return fmt.Errorf("Géorisques : %w", err)
		}
		var all map[string]any
		_ = json.Unmarshal(raw, &all)
		sector := -1
		for i, s := range sectors {
			if e.NAF == s.naf || strings.HasPrefix(e.NAF, s.naf+".") {
				sector = i
			}
		}
		switch {
		case sector < 0:
			sink.Skip("hors secteurs retenus")
			continue
		case !strings.HasPrefix(e.State, "En exploitation"):
			sink.Skip("établissement qui n'est pas en exploitation")
			continue
		case strings.HasPrefix(e.Insee, "97") || strings.HasPrefix(e.Insee, "98"):
			sink.Skip("hors périmètre (outre-mer)")
			continue
		case e.Longitude == nil || e.Latitude == nil:
			sink.Skip("sans localisation")
			continue
		}
		geometry, err := json.Marshal(map[string]any{"type": "Point", "coordinates": []float64{*e.Longitude, *e.Latitude}})
		if err != nil {
			return err
		}
		attrs := map[string]any{
			"activite":  sectors[sector].label,
			"regime":    e.Regime,
			"commune":   e.Commune,
			"code_aiot": e.AIOT,
		}
		// Raw fields go through too: the whitelist keeps them out.
		for k, v := range all {
			if _, ok := attrs[k]; !ok {
				attrs[k] = v
			}
		}
		if err := sink.Emit(ingestion.Record{
			SourceID:    e.AIOT,
			Name:        strings.TrimSpace(e.Name),
			Layer:       "industrie-sites",
			Subcategory: sectors[sector].subcategory,
			Geometry:    geometry,
			Attributes:  attrs,
		}); err != nil {
			return err
		}
	}
	return nil
}
