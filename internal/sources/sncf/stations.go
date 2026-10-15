package sncf

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
)

const stationsID = "gares-de-voyageurs"

// StationsAdapter imports passenger stations.
type StationsAdapter struct{ portal string }

// NewStationsAdapter returns the adapter reading from the given portal base URL.
func NewStationsAdapter(portal string) StationsAdapter { return StationsAdapter{portal: portal} }

func (a StationsAdapter) Dataset() ingestion.Dataset {
	return ingestion.Dataset{
		ID:               "sncf-gares",
		Name:             "Gares de voyageurs",
		Publisher:        "SNCF Gares & Connexions",
		License:          odblName,
		LicenseURL:       odblURL,
		SourceURL:        datasetURL(PortalURL, stationsID),
		ValidationStatus: ingestion.Approved,
		Attributes:       []string{"segment", "code_uic", "trigramme"},
	}
}

func (a StationsAdapter) Fetch(ctx context.Context, w io.Writer) error {
	return export(ctx, a.portal, stationsID, w)
}

type station struct {
	ID       string `json:"id"`
	Name     string `json:"nom"`
	Short    string `json:"libellecourt"`
	Segment  string `json:"segment_drg"`
	UIC      string `json:"codes_uic"`
	Position *struct {
		Lon float64 `json:"lon"`
		Lat float64 `json:"lat"`
	} `json:"position_geographique"`
}

func (a StationsAdapter) Parse(r io.Reader, sink ingestion.Sink) error {
	var stations []station
	if err := json.NewDecoder(r).Decode(&stations); err != nil {
		return fmt.Errorf("SNCF gares : %w", err)
	}
	for _, s := range stations {
		var geometry json.RawMessage
		if s.Position != nil {
			geometry = json.RawMessage(fmt.Sprintf(`{"type":"Point","coordinates":[%g,%g]}`, s.Position.Lon, s.Position.Lat))
		}
		seg := bestSegment(s.Segment)
		err := sink.Emit(ingestion.Record{
			SourceID:    s.ID,
			Name:        s.Name,
			Layer:       "rail-gares",
			Subcategory: map[string]string{"A": "gare-nationale", "B": "gare-regionale", "C": "gare-locale"}[seg],
			Geometry:    geometry,
			Attributes:  map[string]any{"segment": seg, "code_uic": s.UIC, "trigramme": s.Short},
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// bestSegment keeps the highest class of a station listed in several
// segments ("A;B" → "A"). A is national, B regional, C local.
func bestSegment(s string) string {
	best := ""
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part != "" && (best == "" || part < best) {
			best = part
		}
	}
	return best
}
