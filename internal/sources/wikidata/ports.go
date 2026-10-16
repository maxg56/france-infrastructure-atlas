package wikidata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
)

// Ports of France: items of a port class, and port operators (the grands
// ports maritimes are often recorded as organisations, not as ports).
const portsQuery = `
SELECT ?item (SAMPLE(?label) AS ?name) (SAMPLE(?coord) AS ?point) (SAMPLE(?locode) AS ?lo)
       (GROUP_CONCAT(DISTINCT STRAFTER(STR(?type), "entity/"); separator=",") AS ?types)
WHERE {
  { ?item wdt:P31/wdt:P279* wd:Q44782 } UNION { VALUES ?op { wd:Q3514732 wd:Q112165881 } ?item wdt:P452 ?op }
  ?item wdt:P17 wd:Q142 ; wdt:P625 ?coord .
  FILTER NOT EXISTS { ?item wdt:P576 ?closed }
  OPTIONAL { ?item wdt:P31 ?type }
  OPTIONAL { ?item wdt:P1937 ?locode }
  OPTIONAL { ?item rdfs:label ?label . FILTER(LANG(?label) = "fr") }
}
GROUP BY ?item`

// Classes of ports out of scope: leisure, fishing, military, heritage, halts.
var notCommercial = map[string]bool{
	"Q721207": true, "Q17172716": true, "Q1420027": true, "Q1324633": true, "Q331367": true,
	"Q452020": true, "Q1745026": true, "Q2886556": true, "Q426875": true, "Q1602776": true,
	"Q123328696": true, "Q1919198": true, "Q3126266": true,
}

var (
	lngTerminal  = map[string]bool{"Q3398676": true}
	inlandPort   = map[string]bool{"Q863915": true, "Q25516778": true}
	seaportClass = map[string]bool{"Q3398594": true, "Q15310171": true}
)

// PortsAdapter imports the commercial seaports, inland ports and LNG
// terminals of metropolitan France recorded in Wikidata.
type PortsAdapter struct{ endpoint string }

// NewPortsAdapter returns the adapter querying the given SPARQL endpoint.
func NewPortsAdapter(endpoint string) PortsAdapter { return PortsAdapter{endpoint: endpoint} }

func (PortsAdapter) Dataset() ingestion.Dataset {
	return ingestion.Dataset{
		ID:               "wikidata-ports",
		Name:             "Ports de France (Wikidata)",
		Publisher:        "Wikidata (contributeurs)",
		License:          "CC0 1.0 (domaine public)",
		LicenseURL:       "https://creativecommons.org/publicdomain/zero/1.0/deed.fr",
		SourceURL:        "https://www.wikidata.org/wiki/Q44782",
		ValidationStatus: ingestion.Approved,
		Attributes:       []string{"locode", "wikidata"},
	}
}

func (a PortsAdapter) Fetch(ctx context.Context, w io.Writer) error {
	return fetchSPARQL(ctx, a.endpoint, portsQuery, w)
}

func (a PortsAdapter) Parse(r io.Reader, sink ingestion.Sink) error {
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
		name := b["name"].Value
		locode := b["lo"].Value
		lower := strings.ToLower(name)
		// A UN/LOCODE marks a place of trade; grands ports maritimes and
		// former ports autonomes are commercial whatever their class.
		major := strings.HasPrefix(lower, "grand port maritime") || strings.HasPrefix(lower, "port autonome")
		var subcategory string
		switch {
		case anyOf(types, notCommercial):
		case anyOf(types, lngTerminal):
			subcategory = "terminal-methanier"
		case anyOf(types, inlandPort):
			subcategory = "fluvial"
		case major || locode != "" || anyOf(types, seaportClass):
			subcategory = "maritime"
		}
		if subcategory == "" {
			sink.Skip("hors périmètre (plaisance, pêche, militaire ou port non commercial)")
			continue
		}
		geometry, ok := pointGeoJSON(b["point"].Value)
		if !ok || qid == "" || name == "" {
			sink.Skip("sans position ou sans nom")
			continue
		}
		if !metropolitan(geometry) {
			sink.Skip("hors périmètre (outre-mer)")
			continue
		}
		if err := sink.Emit(ingestion.Record{
			SourceID:    qid,
			Name:        name,
			Layer:       "ports",
			Subcategory: subcategory,
			Geometry:    geometry,
			Attributes:  map[string]any{"locode": locode, "wikidata": qid},
		}); err != nil {
			return err
		}
	}
	return nil
}

// metropolitan reports whether a GeoJSON point lies around metropolitan
// France, Corsica included.
func metropolitan(point json.RawMessage) bool {
	var p struct {
		Coordinates [2]float64 `json:"coordinates"`
	}
	if json.Unmarshal(point, &p) != nil {
		return false
	}
	lon, lat := p.Coordinates[0], p.Coordinates[1]
	return lon >= -6 && lon <= 10 && lat >= 41 && lat <= 51.6
}
