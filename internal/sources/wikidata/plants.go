// Package wikidata imports power plants of France from Wikidata (CC0).
package wikidata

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

// SPARQLURL is Wikidata's query service.
const SPARQLURL = "https://query.wikidata.org/sparql"

var httpClient = &http.Client{Timeout: 5 * time.Minute}

// One light query: each plant with its direct types, mapped to a filière in
// Go (walking the class hierarchy for every plant exceeds the service's
// 60-second limit). Capacity is normalized to watts, then MW.
const query = `
SELECT ?item (SAMPLE(?label) AS ?name) (SAMPLE(?coord) AS ?point) (MAX(?mw) AS ?power)
       (GROUP_CONCAT(DISTINCT STRAFTER(STR(?type), "entity/"); separator=",") AS ?types)
       (SAMPLE(?opLabel) AS ?operator) (MIN(YEAR(?start)) AS ?since)
WHERE {
  ?item wdt:P31/wdt:P279* wd:Q159719 ; wdt:P17 wd:Q142 ; wdt:P625 ?coord ; wdt:P31 ?type .
  # Closed plants (dissolved, or with an end of service) are not installations in service.
  FILTER NOT EXISTS { ?item wdt:P576 ?closed }
  FILTER NOT EXISTS { ?item wdt:P730 ?retired }
  OPTIONAL { ?item rdfs:label ?label . FILTER(LANG(?label) = "fr") }
  OPTIONAL { ?item p:P2109/psn:P2109/wikibase:quantityAmount ?w . BIND(?w / 1000000 AS ?mw) }
  OPTIONAL { ?item wdt:P137 ?op . ?op rdfs:label ?opLabel . FILTER(LANG(?opLabel) = "fr") }
  OPTIONAL { ?item wdt:P729 ?start }
}
GROUP BY ?item`

// filiere maps the Wikidata classes of French power plants to the atlas's
// subcategories. Classes not listed (power station, factory…) say nothing.
var filiere = map[string]string{
	"Q134447": "nucleaire", "Q1058741": "nucleaire", "Q16624467": "nucleaire",
	"Q25509593": "energies-marines",
	"Q15911738": "hydraulique", "Q1664208": "hydraulique", "Q339353": "stockage", "Q1411996": "hydraulique",
	"Q1067107": "hydraulique", "Q56697283": "hydraulique", "Q12323": "hydraulique", "Q890545": "hydraulique",
	"Q1244922": "hydraulique", "Q3497167": "hydraulique", "Q357679": "hydraulique", "Q350495": "hydraulique",
	"Q200297": "thermique", "Q261604": "thermique", "Q1427536": "thermique", "Q900729": "thermique",
	"Q2944640": "thermique", "Q3498533": "thermique", "Q6558431": "thermique", "Q1601458": "thermique",
	"Q864553": "bioenergies", "Q55364050": "bioenergies", "Q13416228": "bioenergies",
	"Q194356": "eolien", "Q1357601": "eolien", "Q50687555": "eolien",
	"Q1003207": "solaire", "Q2298412": "solaire", "Q285927": "solaire",
	"Q30565277": "geothermie",
}

// Several classes: the most specific filière wins (a tidal plant is also a
// hydroelectric station).
// Pumped storage is "stockage", as in the ODRE registry, so both merge.
var priority = []string{"nucleaire", "energies-marines", "stockage", "hydraulique", "thermique", "bioenergies", "eolien", "solaire", "geothermie"}

// Former plants and projects are not installations in service.
var outOfScope = map[string]bool{"Q113377182": true, "Q170584": true, "Q2216979": true}

// PlantsAdapter imports Wikidata's power plants located in France.
type PlantsAdapter struct{ endpoint string }

// NewPlantsAdapter returns the adapter querying the given SPARQL endpoint.
func NewPlantsAdapter(endpoint string) PlantsAdapter { return PlantsAdapter{endpoint: endpoint} }

func (PlantsAdapter) Dataset() ingestion.Dataset {
	return ingestion.Dataset{
		ID:               "wikidata-centrales",
		Name:             "Centrales électriques en France (Wikidata)",
		Publisher:        "Wikidata (contributeurs)",
		License:          "CC0 1.0 (domaine public)",
		LicenseURL:       "https://creativecommons.org/publicdomain/zero/1.0/deed.fr",
		SourceURL:        "https://www.wikidata.org/wiki/Q159719",
		ValidationStatus: ingestion.Approved,
		Attributes:       []string{"puissance_mw", "exploitant", "date_mise_en_service", "wikidata"},
	}
}

func (a PlantsAdapter) Fetch(ctx context.Context, w io.Writer) error {
	return fetchSPARQL(ctx, a.endpoint, query, w)
}

// fetchSPARQL runs a query on the endpoint and writes the JSON results to w.
func fetchSPARQL(ctx context.Context, endpoint, query string, w io.Writer) error {
	u := endpoint + "?" + url.Values{"query": {query}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/sparql-results+json")
	// Wikidata's policy: identify the client.
	req.Header.Set("User-Agent", "france-infrastructure-atlas/1.0 (+https://github.com/maxg56/france-infrastructure-atlas)")
	res, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("Wikidata SPARQL : HTTP %d", res.StatusCode)
	}
	_, err = io.Copy(w, res.Body)
	return err
}

type value struct {
	Value string `json:"value"`
}

func (a PlantsAdapter) Parse(r io.Reader, sink ingestion.Sink) error {
	var body struct {
		Results struct {
			Bindings []map[string]value `json:"bindings"`
		} `json:"results"`
	}
	if err := json.NewDecoder(r).Decode(&body); err != nil {
		return fmt.Errorf("Wikidata SPARQL : %w", err)
	}
	if len(body.Results.Bindings) == 0 {
		return fmt.Errorf("Wikidata SPARQL : aucun résultat")
	}
	for _, b := range body.Results.Bindings {
		qid := strings.TrimPrefix(b["item"].Value, "http://www.wikidata.org/entity/")
		types := strings.Split(b["types"].Value, ",")
		if anyOf(types, outOfScope) {
			sink.Skip("ancienne centrale ou projet")
			continue
		}
		geometry, ok := pointGeoJSON(b["point"].Value)
		if !ok || qid == "" {
			sink.Skip("sans position")
			continue
		}
		name := b["name"].Value
		if name == "" {
			name = qid // no French label
		}
		attrs := map[string]any{"wikidata": qid, "exploitant": b["operator"].Value}
		if p, err := strconv.ParseFloat(b["power"].Value, 64); err == nil && p > 0 {
			attrs["puissance_mw"] = float64(int(p*100+0.5)) / 100
		}
		if y, err := strconv.Atoi(b["since"].Value); err == nil {
			attrs["date_mise_en_service"] = strconv.Itoa(y)
		}
		if err := sink.Emit(ingestion.Record{
			SourceID:    qid,
			Name:        name,
			Layer:       "production-installations",
			Subcategory: category(types),
			Geometry:    geometry,
			Attributes:  attrs,
		}); err != nil {
			return err
		}
	}
	return nil
}

func category(types []string) string {
	found := map[string]bool{}
	for _, t := range types {
		if f, ok := filiere[t]; ok {
			found[f] = true
		}
	}
	for _, f := range priority {
		if found[f] {
			return f
		}
	}
	return "autre"
}

func anyOf(types []string, set map[string]bool) bool {
	for _, t := range types {
		if set[t] {
			return true
		}
	}
	return false
}

// pointGeoJSON turns a WKT "Point(lon lat)" into GeoJSON.
func pointGeoJSON(wkt string) (json.RawMessage, bool) {
	inner, ok := strings.CutPrefix(strings.TrimSpace(wkt), "Point(")
	inner, ok2 := strings.CutSuffix(inner, ")")
	parts := strings.Fields(inner)
	if !ok || !ok2 || len(parts) != 2 {
		return nil, false
	}
	lon, err1 := strconv.ParseFloat(parts[0], 64)
	lat, err2 := strconv.ParseFloat(parts[1], 64)
	if err1 != nil || err2 != nil {
		return nil, false
	}
	return json.RawMessage(fmt.Sprintf(`{"type":"Point","coordinates":[%g,%g]}`, lon, lat)), true
}
