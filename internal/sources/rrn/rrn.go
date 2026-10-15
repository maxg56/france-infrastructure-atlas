// Package rrn imports the national road network (réseau routier national)
// published by the Ministère de la Transition écologique.
package rrn

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	shp "github.com/jonas-p/go-shp"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
)

// DataGouvURL is data.gouv.fr.
const DataGouvURL = "https://www.data.gouv.fr"

// DatasetID is « Liaisons du réseau routier national » on data.gouv.fr.
const DatasetID = "57a837e2c751df5b90bb5dd4"

var httpClient = &http.Client{Timeout: 10 * time.Minute}

// Motorways ("A7", "A6A") and national roads ("N346"); slip roads and other
// annexes have coded names ("69A800103CD") and are left out.
var roadName = regexp.MustCompile(`^[AN][0-9]+[A-Z]?$`)

// Adapter imports motorways and national roads of metropolitan France.
type Adapter struct{ base string }

// NewAdapter returns the adapter reading from the given data.gouv.fr base URL.
func NewAdapter(base string) Adapter { return Adapter{base: strings.TrimRight(base, "/")} }

func (a Adapter) Dataset() ingestion.Dataset {
	return ingestion.Dataset{
		ID:               "rrn-routes",
		Name:             "Liaisons du réseau routier national",
		Publisher:        "Ministère de la Transition écologique (DGITM)",
		License:          "Licence Ouverte v2.0 (Etalab)",
		LicenseURL:       "https://www.etalab.gouv.fr/licence-ouverte-open-licence/",
		SourceURL:        DataGouvURL + "/fr/datasets/" + DatasetID + "/",
		ValidationStatus: ingestion.Approved,
		Attributes:       []string{"route", "gestionnaire", "gestionnaire_type", "longueur_km"},
	}
}

type resource struct {
	Title        string `json:"title"`
	Format       string `json:"format"`
	URL          string `json:"url"`
	LastModified string `json:"last_modified"`
}

// Fetch downloads the newest metropolitan shapefile archive of the dataset.
func (a Adapter) Fetch(ctx context.Context, w io.Writer) error {
	var ds struct {
		Resources []resource `json:"resources"`
	}
	if err := getJSON(ctx, a.base+"/api/1/datasets/"+DatasetID+"/", &ds); err != nil {
		return err
	}
	var candidates []resource
	for _, r := range ds.Resources {
		t := normalizeTitle(r.Title)
		if strings.Contains(t, "metropole") && strings.Contains(t, "shp") {
			candidates = append(candidates, r)
		}
	}
	if len(candidates) == 0 {
		return fmt.Errorf("RRN : aucune archive « Métropole SHP » dans le jeu %s", DatasetID)
	}
	// The reference year in the title decides (an old file may be re-uploaded
	// later); the modification date only breaks ties.
	sort.Slice(candidates, func(i, j int) bool {
		yi, yj := referenceYear(candidates[i].Title), referenceYear(candidates[j].Title)
		if yi != yj {
			return yi > yj
		}
		return candidates[i].LastModified > candidates[j].LastModified
	})
	return download(ctx, candidates[0].URL, w)
}

var year = regexp.MustCompile(`(19|20)[0-9]{2}`)

func referenceYear(title string) string { return year.FindString(title) }

// normalizeTitle lowercases, drops accents and turns separators into "_",
// so "RRN 2026 Métropole SHP" and "RRN_2026_Metropole_SHP" compare equal.
func normalizeTitle(s string) string {
	s = strings.ToLower(norm.NFC.String(s))
	return strings.NewReplacer("é", "e", "è", "e", "ê", "e", " ", "_", "-", "_", ".", "_").Replace(s)
}

func getJSON(ctx context.Context, url string, into any) error {
	var buf bytes.Buffer
	if err := download(ctx, url, &buf); err != nil {
		return err
	}
	return json.Unmarshal(buf.Bytes(), into)
}

func download(ctx context.Context, url string, w io.Writer) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("RRN %s : HTTP %d", url, res.StatusCode)
	}
	_, err = io.Copy(w, res.Body)
	return err
}

// road gathers the pieces of one road in one département under one manager.
type road struct {
	name, departement, manager string
	lines                      [][][2]float64
	metres                     float64
	// The opposite carriageway, used only when no other side is recorded.
	opposite       [][][2]float64
	oppositeMetres float64
}

func (a Adapter) Parse(r io.Reader, sink ingestion.Sink) error {
	archive, err := openZip(r)
	if err != nil {
		return fmt.Errorf("RRN : archive illisible : %w", err)
	}
	shpFile, dbfFile := findShapefile(archive.File, "VSMAP_TOUT")
	if shpFile == nil || dbfFile == nil {
		return fmt.Errorf("RRN : VSMAP_TOUT.shp ou .dbf absent de l'archive")
	}
	shpRC, err := shpFile.Open()
	if err != nil {
		return err
	}
	defer shpRC.Close()
	dbfRC, err := dbfFile.Open()
	if err != nil {
		return err
	}
	defer dbfRC.Close()

	sr := shp.SequentialReaderFromExt(shpRC, dbfRC)
	defer sr.Close()
	col := map[string]int{}
	for i, f := range sr.Fields() {
		col[strings.ToLower(strings.TrimRight(f.String(), "\x00"))] = i
	}
	for _, name := range []string{"route", "lib_rte", "dist_deb", "dist_fin", "portee", "gestionnai"} {
		if _, ok := col[name]; !ok {
			return fmt.Errorf("RRN : champ %s absent du shapefile", name)
		}
	}

	roads := map[string]*road{}
	var order []string
	for sr.Next() {
		_, shape := sr.Shape()
		// DBF text is padded with spaces, or NULs by some writers, and often
		// encoded in Windows-1252 rather than UTF-8.
		attr := func(name string) string { return dbfText(sr.Attribute(col[name])) }
		name, portee := attr("lib_rte"), attr("portee")
		if !roadName.MatchString(name) {
			sink.Skip("hors périmètre (bretelle ou autre réseau)")
			continue
		}
		line, ok := shape.(*shp.PolyLine)
		if !ok {
			sink.Skip("géométrie non linéaire")
			continue
		}
		dep := attr("route")
		if len(dep) >= 2 {
			dep = dep[:2]
		}
		manager := attr("gestionnai")
		key := name + ":" + dep + ":" + manager
		rd, ok := roads[key]
		if !ok {
			rd = &road{name: name, departement: dep, manager: manager}
			roads[key] = rd
			order = append(order, key)
		}
		from, _ := strconv.ParseFloat(attr("dist_deb"), 64)
		to, _ := strconv.ParseFloat(attr("dist_fin"), 64)
		// G is the opposite carriageway of a dual one: one side is enough, but
		// it is kept for a road recorded on that side only.
		if portee == "G" {
			rd.opposite = append(rd.opposite, parts(line)...)
			rd.oppositeMetres += max(to-from, 0)
			continue
		}
		rd.lines = append(rd.lines, parts(line)...)
		rd.metres += max(to-from, 0)
	}
	if err := sr.Err(); err != nil {
		return fmt.Errorf("RRN : shapefile illisible : %w", err)
	}

	for _, key := range order {
		rd := roads[key]
		if len(rd.lines) == 0 {
			rd.lines, rd.metres = rd.opposite, rd.oppositeMetres
		}
		if len(rd.lines) == 0 {
			sink.Skip("aucune géométrie exploitable")
			continue
		}
		geometry, err := json.Marshal(map[string]any{"type": "MultiLineString", "coordinates": rd.lines})
		if err != nil {
			return err
		}
		category := "nationale"
		if strings.HasPrefix(rd.name, "A") {
			category = "autoroute"
		}
		err = sink.Emit(ingestion.Record{
			SourceID:    key,
			Name:        rd.name,
			Layer:       "routes-nationales",
			Subcategory: category,
			Geometry:    geometry,
			SRID:        2154, // Lambert-93
			Attributes: map[string]any{
				"route":             rd.name,
				"gestionnaire":      rd.manager,
				"gestionnaire_type": managerType(rd.manager),
				"longueur_km":       float64(int(rd.metres/10+0.5)) / 100,
			},
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// concessions are the motorway concession companies of the RRN.
var concessions = map[string]bool{
	"ADELAC": true, "ALBEA": true, "ALIAE": true, "ALICORNE": true, "ALIENOR": true, "ALIS": true,
	"APRR": true, "ARCOS": true, "ARCOUR": true, "AREA": true, "ASF": true, "ATB": true, "ATLANDES": true,
	"ATMB": true, "ATOSCA": true, "CEVM": true, "COFIROUTE": true, "ESCOTA": true, "SANEF": true,
	"SAPN": true, "SFTRF": true,
}

// managerType groups road managers: concession companies, the State's DIR
// (and former DDE), local authorities (regions experimenting with national
// roads, the Collectivité européenne d'Alsace, départements, métropoles, CCI).
// A manager this list does not know is "autre" rather than guessed.
func managerType(m string) string {
	upper := strings.ToUpper(m)
	switch {
	case concessions[upper]:
		return "concession"
	case strings.HasPrefix(upper, "DIR"), strings.HasPrefix(upper, "DDE"):
		return "etat"
	case strings.HasPrefix(upper, "AURA "), strings.HasPrefix(upper, "GE "), upper == "CEA", strings.HasPrefix(upper, "CD"),
		strings.Contains(upper, "METROPOLE"), strings.Contains(upper, "MÉTROPOLE"), upper == "GRAND LYON", strings.HasPrefix(upper, "CCI"):
		return "collectivite"
	default:
		return "autre"
	}
}

// dbfText trims DBF padding and decodes Windows-1252 text that is not UTF-8.
func dbfText(s string) string {
	s = strings.Trim(s, " \x00")
	if !utf8.ValidString(s) {
		if decoded, err := charmap.Windows1252.NewDecoder().String(s); err == nil {
			return decoded
		}
	}
	return s
}

// openZip reads the archive in place when it is a file, without copying it.
func openZip(r io.Reader) (*zip.Reader, error) {
	if f, ok := r.(interface {
		io.ReaderAt
		Stat() (os.FileInfo, error)
	}); ok {
		if st, err := f.Stat(); err == nil {
			return zip.NewReader(f, st.Size())
		}
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return zip.NewReader(bytes.NewReader(data), int64(len(data)))
}

func parts(l *shp.PolyLine) [][][2]float64 {
	var out [][][2]float64
	for i := range l.Parts {
		end := len(l.Points)
		if i+1 < len(l.Parts) {
			end = int(l.Parts[i+1])
		}
		var line [][2]float64
		for _, p := range l.Points[l.Parts[i]:end] {
			line = append(line, [2]float64{p.X, p.Y})
		}
		if len(line) >= 2 {
			out = append(out, line)
		}
	}
	return out
}

// findShapefile finds base.shp and base.dbf anywhere in the archive, ignoring case.
func findShapefile(files []*zip.File, base string) (shpFile, dbfFile *zip.File) {
	for _, f := range files {
		name := strings.ToLower(path.Base(f.Name))
		switch name {
		case strings.ToLower(base) + ".shp":
			shpFile = f
		case strings.ToLower(base) + ".dbf":
			dbfFile = f
		}
	}
	return shpFile, dbfFile
}
