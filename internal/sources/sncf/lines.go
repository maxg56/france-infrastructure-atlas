package sncf

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
)

// The line sections come from the RFN shapes (geometry and status); their
// type, electrification, name, number of tracks and speed are joined from
// other SNCF Réseau datasets by line code and kilometre points. Datasets about
// signalling and safety systems are deliberately not used.
var lineSources = map[string]string{
	"formes":          "formes-des-lignes-du-rfn",
	"lgv":             "lignes-lgv-et-par-ecartement",
	"electrification": "liste-des-lignes-electrifiees",
	"regime":          "regime-dexploitation-des-lignes",
	"vitesse":         "vitesse-maximale-nominale-sur-ligne",
}

// LinesAdapter imports the sections of the national rail network (RFN).
type LinesAdapter struct{ portal string }

// NewLinesAdapter returns the adapter reading from the given portal base URL.
func NewLinesAdapter(portal string) LinesAdapter { return LinesAdapter{portal: portal} }

func (a LinesAdapter) Dataset() ingestion.Dataset {
	return ingestion.Dataset{
		ID:               "sncf-lignes",
		Name:             "Lignes du Réseau Ferré National (formes, type, électrification, régime, vitesse)",
		Publisher:        "SNCF Réseau",
		License:          odblName,
		LicenseURL:       odblURL,
		SourceURL:        datasetURL(PortalURL, lineSources["formes"]),
		ValidationStatus: ingestion.Approved,
		Attributes: []string{
			"code_ligne", "electrification", "courant", "statut", "statut_detail",
			"voies", "vitesse_max_kmh", "longueur_km",
		},
	}
}

// Fetch writes one JSON object holding the five exports, keyed as in lineSources.
func (a LinesAdapter) Fetch(ctx context.Context, w io.Writer) error {
	keys := []string{"formes", "lgv", "electrification", "regime", "vitesse"}
	if _, err := io.WriteString(w, "{"); err != nil {
		return err
	}
	for i, key := range keys {
		sep := ","
		if i == 0 {
			sep = ""
		}
		if _, err := fmt.Fprintf(w, "%s%q:", sep, key); err != nil {
			return err
		}
		if err := export(ctx, a.portal, lineSources[key], w); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "}")
	return err
}

type lineSegment struct {
	Code    string    `json:"code_ligne"`
	PKD     string    `json:"pkd"`
	PKF     string    `json:"pkf"`
	CatLig  string    `json:"catlig"`
	Elect   string    `json:"elect"`
	Name    string    `json:"lib_ligne"`
	Regime  string    `json:"exploitati"`
	VMax    any       `json:"v_max"`
	Status  string    `json:"libelle"`
	PKDR    string    `json:"pk_debut_r"`
	PKFR    string    `json:"pk_fin_r"`
	Shape   *geoShape `json:"geo_shape"`
	Section int       `json:"rg_troncon"`
}

func (a LinesAdapter) Parse(r io.Reader, sink ingestion.Sink) error {
	var bundle map[string][]lineSegment
	if err := json.NewDecoder(r).Decode(&bundle); err != nil {
		return fmt.Errorf("SNCF lignes : %w", err)
	}
	if len(bundle["formes"]) == 0 {
		return fmt.Errorf("SNCF lignes : aucune forme de ligne")
	}
	index := func(key string, value func(lineSegment) string) segmentIndex {
		var segs []segment
		for _, s := range bundle[key] {
			span, err := parseInterval(s.PKD, s.PKF)
			if err != nil {
				continue
			}
			segs = append(segs, segment{line: s.Code, span: span, value: value(s)})
		}
		return newIndex(segs)
	}
	types := index("lgv", func(s lineSegment) string { return s.CatLig })
	elect := index("electrification", func(s lineSegment) string { return s.Elect })
	regime := index("regime", func(s lineSegment) string { return s.Regime })
	speed := index("vitesse", func(s lineSegment) string {
		if s.VMax == nil {
			return ""
		}
		return fmt.Sprint(s.VMax)
	})
	names := index("regime", func(s lineSegment) string {
		// Line names are only published in this dataset; elsewhere lib_ligne repeats the code.
		if _, err := strconv.Atoi(s.Name); err == nil || s.Name == "None" {
			return ""
		}
		return s.Name
	})

	sections, order := groupPieces(bundle["formes"])
	for _, id := range order {
		f, geometry := sections[id].first, sections[id].geometry()
		span, err := parseInterval(f.PKDR, f.PKFR)
		if err != nil || f.Code == "" {
			sink.Skip("tronçon sans point kilométrique")
			continue
		}
		name := names.any(f.Code)
		if name == "" {
			name = "Ligne " + f.Code
		}
		courant := elect.majority(f.Code, span)
		catlig := types.majority(f.Code, span)
		voies := regime.majority(f.Code, span)
		attrs := map[string]any{
			"code_ligne":      f.Code,
			"electrification": electrification(courant),
			"courant":         courant,
			"statut":          status(f.Status),
			"statut_detail":   f.Status,
			"voies":           voies,
			"longueur_km":     roundKm(span.length()),
		}
		if v := speed.majority(f.Code, span); v != "" {
			if n, err := strconv.ParseFloat(v, 64); err == nil {
				attrs["vitesse_max_kmh"] = n
			}
		}
		err = sink.Emit(ingestion.Record{
			SourceID:    id,
			Name:        name,
			Layer:       "rail-lignes",
			Subcategory: lineType(catlig),
			Geometry:    geometry,
			Attributes:  attrs,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// section gathers the records of one section: some sections are published in
// several pieces (and sometimes the same piece twice).
type section struct {
	first  lineSegment
	pieces [][][]float64
	seen   map[string]bool
}

// groupPieces groups shape records by section id (line code and kilometre
// points), keeping the source order.
func groupPieces(formes []lineSegment) (map[string]*section, []string) {
	sections := map[string]*section{}
	var order []string
	for _, f := range formes {
		id := f.Code + ":" + strings.TrimSpace(f.PKDR) + ":" + strings.TrimSpace(f.PKFR)
		s, ok := sections[id]
		if !ok {
			s = &section{first: f, seen: map[string]bool{}}
			sections[id] = s
			order = append(order, id)
		}
		if f.Shape != nil {
			s.add(f.Shape.Geometry)
		}
	}
	return sections, order
}

func (s *section) add(raw json.RawMessage) {
	var g struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if json.Unmarshal(raw, &g) != nil {
		return
	}
	var lines [][][]float64
	switch g.Type {
	case "LineString":
		var line [][]float64
		if json.Unmarshal(g.Coordinates, &line) != nil {
			return
		}
		lines = [][][]float64{line}
	case "MultiLineString":
		if json.Unmarshal(g.Coordinates, &lines) != nil {
			return
		}
	}
	for _, line := range lines {
		key, _ := json.Marshal(line)
		if len(line) >= 2 && !s.seen[string(key)] {
			s.seen[string(key)] = true
			s.pieces = append(s.pieces, line)
		}
	}
}

// geometry is the section's line, or nil when no piece has a usable shape.
func (s *section) geometry() json.RawMessage {
	var b []byte
	switch len(s.pieces) {
	case 0:
		return nil
	case 1:
		b, _ = json.Marshal(map[string]any{"type": "LineString", "coordinates": s.pieces[0]})
	default:
		b, _ = json.Marshal(map[string]any{"type": "MultiLineString", "coordinates": s.pieces})
	}
	return b
}

func roundKm(v float64) float64 { return float64(int(v*1000+0.5)) / 1000 }

func lineType(catlig string) string {
	switch {
	case strings.Contains(catlig, "grande vitesse"):
		return "lgv"
	case strings.Contains(catlig, "voie étroite"):
		return "voie-etroite"
	default:
		return "classique"
	}
}

// electrification normalizes SNCF's current descriptions.
func electrification(courant string) string {
	switch {
	case courant == "":
		return "aucune"
	case strings.HasPrefix(courant, "25000 volts alternatif"):
		return "25kv-ac"
	case strings.HasPrefix(courant, "1500 volts continu"):
		return "1-5kv-dc"
	default:
		return "autre"
	}
}

// status normalizes SNCF's line status into a few public categories.
func status(libelle string) string {
	l := strings.ToLower(libelle)
	switch {
	case strings.HasPrefix(l, "exploitée"):
		return "exploitee"
	case strings.HasPrefix(l, "neutralisée"):
		return "neutralisee"
	case strings.HasPrefix(l, "déclassée"):
		return "declassee"
	case strings.HasPrefix(l, "transférée"):
		return "transferee"
	case strings.Contains(l, "travaux"):
		return "travaux"
	default:
		// Fermée (all variants) and Retranchée.
		return "fermee"
	}
}
