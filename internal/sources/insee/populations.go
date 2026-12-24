// Package insee imports INSEE's populations légales (Licence Ouverte), the
// population reference of the territorial analyses.
package insee

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/territories"
)

// Vintage is the millésime of the populations légales imported: the
// population at 1 January of that year, published at the end of the year
// after next and in force from the following 1 January.
const Vintage = "2021"

// PageURL is INSEE's publication of the vintage, FileURL its archive of CSV
// files (one per territorial level).
const (
	PageURL = "https://www.insee.fr/fr/statistiques/7739582"
	FileURL = "https://www.insee.fr/fr/statistiques/fichier/7739582/ensemble.zip"
)

// Series is the catalog series the populations feed.
const Series = "population"

// departementsFile is the file of the archive giving one row per département.
const departementsFile = "donnees_departements.csv"

var httpClient = &http.Client{Timeout: 10 * time.Minute}

// Adapter imports the population municipale of each metropolitan
// département, as one value of the population series.
type Adapter struct{ url, vintage string }

// NewAdapter returns the adapter of a vintage, reading its archive from url.
func NewAdapter(url, vintage string) Adapter { return Adapter{url: url, vintage: vintage} }

func (a Adapter) Dataset() ingestion.Dataset {
	return ingestion.Dataset{
		ID:               "insee-populations-legales",
		Name:             "Populations légales des départements",
		Publisher:        "INSEE (recensement de la population)",
		License:          "Licence Ouverte v2.0 (Etalab)",
		LicenseURL:       "https://www.etalab.gouv.fr/licence-ouverte-open-licence/",
		SourceURL:        PageURL,
		ValidationStatus: ingestion.Approved,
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
		return fmt.Errorf("INSEE %s : HTTP %d", a.url, res.StatusCode)
	}
	_, err = io.Copy(w, res.Body)
	return err
}

// Parse reads the départements file of the archive: semicolon-separated,
// one header line, then REG;Région;DEP;Département;NBARR;NBCAN;NBCOM;PMUN;PTOT
// or, in other editions, CODREG;REG;CODDEP;DEP;… where REG and DEP hold the
// names instead of the codes. The names are not used.
func (a Adapter) Parse(r io.Reader, sink ingestion.Sink) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return fmt.Errorf("archive INSEE : %w", err)
	}
	var file *zip.File
	for _, f := range archive.File {
		if strings.EqualFold(path.Base(f.Name), departementsFile) {
			file = f
		}
	}
	if file == nil {
		return fmt.Errorf("archive INSEE : pas de fichier %s", departementsFile)
	}
	content, err := file.Open()
	if err != nil {
		return err
	}
	defer content.Close()

	rows := csv.NewReader(content)
	rows.Comma = ';'
	header, err := rows.Read()
	if err != nil {
		return fmt.Errorf("%s : en-tête illisible : %w", departementsFile, err)
	}
	columns := map[string]int{}
	for i, name := range header {
		columns[strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(name, "\ufeff")))] = i
	}
	region, departementCode := "REG", "DEP"
	if _, ok := columns["CODREG"]; ok {
		region, departementCode = "CODREG", "CODDEP"
	}
	for _, name := range []string{region, departementCode, "PMUN"} {
		if _, ok := columns[name]; !ok {
			return fmt.Errorf("%s : colonne %s absente (en-tête %q)", departementsFile, name, header)
		}
	}
	for {
		row, err := rows.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s : %w", departementsFile, err)
		}
		field := func(name string) string {
			if i := columns[name]; i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		if !territories.IsMetropolitanRegion(field(region)) {
			sink.Skip("hors périmètre (outre-mer)")
			continue
		}
		// Populations are integers; spaces (thousands separators) are tolerated.
		population, err := strconv.ParseFloat(strings.Map(func(r rune) rune {
			if r == ' ' || r == '\u00a0' || r == '\u202f' {
				return -1
			}
			return r
		}, field("PMUN")), 64)
		departement := field(departementCode)
		if err != nil || population <= 0 || departement == "" {
			sink.Skip("département ou population illisible")
			continue
		}
		if err := sink.EmitPoint(ingestion.Point{
			Series: Series, Territory: departement, Period: a.vintage, Value: population,
		}); err != nil {
			return err
		}
	}
}
