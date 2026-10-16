package httpapi_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/maxg56/france-infrastructure-atlas/internal/ingestion"
	"github.com/maxg56/france-infrastructure-atlas/internal/sources/odre"
	"github.com/maxg56/france-infrastructure-atlas/internal/testkit"
)

type lastImport struct {
	Status     string    `json:"status"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt"`
	DurationMs int64     `json:"durationMs"`
	Imported   int       `json:"imported"`
	Rejected   int       `json:"rejected"`
	Skipped    int       `json:"skipped"`
	Errors     []string  `json:"errors"`
}

type datasetStatus struct {
	ID         string      `json:"id"`
	Published  bool        `json:"published"`
	UpdatedAt  time.Time   `json:"updatedAt"`
	LastImport *lastImport `json:"lastImport"`
}

func datasetsByID(t *testing.T, base string) map[string]datasetStatus {
	t.Helper()
	var body struct {
		Datasets []datasetStatus `json:"datasets"`
	}
	getJSON(t, base+"/api/v1/datasets", &body)
	out := map[string]datasetStatus{}
	for _, d := range body.Datasets {
		out[d.ID] = d
	}
	return out
}

func TestImportRobustness(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	all := url.Values{"layer": {"production-installations"}}

	t.Run("importing the same source twice gives identical answers", func(t *testing.T) {
		if _, err := importODRE(t, db, "testdata/odre/registre.json"); err != nil {
			t.Fatal(err)
		}
		first, _ := listInfrastructures(t, srv, all)
		if _, err := importODRE(t, db, "testdata/odre/registre.json"); err != nil {
			t.Fatal(err)
		}
		second, _ := listInfrastructures(t, srv, all)
		if len(first.Features) != 4 || !reflect.DeepEqual(first, second) {
			t.Fatalf("first = %+v\nsecond = %+v", first, second)
		}
	})

	t.Run("a source shrinking beyond the threshold is not published", func(t *testing.T) {
		// 1 installation instead of 4: a 75 % drop, above the default 50 %.
		_, err := importODRE(t, db, "testdata/odre/registre-v2.json")
		if err == nil {
			t.Fatal("a truncated source was published")
		}
		fc, _ := listInfrastructures(t, srv, all)
		if len(fc.Features) != 4 {
			t.Fatalf("features = %d, want the previous 4", len(fc.Features))
		}
		ds := datasetsByID(t, srv.URL)["odre-registre-production"]
		if !ds.Published || ds.LastImport == nil || ds.LastImport.Status != "failed" || len(ds.LastImport.Errors) == 0 ||
			ds.LastImport.FinishedAt.Before(ds.LastImport.StartedAt) {
			t.Fatalf("dataset = %+v (last import %+v)", ds, ds.LastImport)
		}
	})

	t.Run("an expected drop can be forced", func(t *testing.T) {
		_, err := ingestion.Run(t.Context(), db.Pool,
			odre.NewProductionAdapter(serveFile(t, "testdata/odre/registre-v2.json")), ingestion.Force())
		if err != nil {
			t.Fatalf("forced import: %v", err)
		}
		fc, _ := listInfrastructures(t, srv, all)
		if len(fc.Features) != 1 {
			t.Fatalf("features = %d, want 1", len(fc.Features))
		}
		if last := datasetsByID(t, srv.URL)["odre-registre-production"].LastImport; last.Status != "succeeded" || last.Imported != 1 {
			t.Fatalf("last import = %+v", last)
		}
	})

	t.Run("a minimum count is enforced", func(t *testing.T) {
		_, err := ingestion.Run(t.Context(), db.Pool,
			odre.NewProductionAdapter(serveFile(t, "testdata/odre/registre.json")), ingestion.MinCount(1000))
		if err == nil {
			t.Fatal("published below the minimum count")
		}
	})

	t.Run("an import never runs alongside another of the same source", func(t *testing.T) {
		started, release := make(chan struct{}), make(chan struct{})
		slow := blockingAdapter{memAdapter: testZones(ingestion.Approved,
			zone("a", `{"type":"Point","coordinates":[2.35,48.85]}`, 4326)), started: started, release: release}
		done := make(chan error, 1)
		go func() {
			_, err := ingestion.Run(context.Background(), db.Pool, slow)
			done <- err
		}()
		<-started

		_, err := ingestion.Run(t.Context(), db.Pool, testZones(ingestion.Approved,
			zone("b", `{"type":"Point","coordinates":[2.35,48.85]}`, 4326)))
		if !errors.Is(err, ingestion.ErrAlreadyRunning) {
			t.Fatalf("concurrent import: err = %v, want ErrAlreadyRunning", err)
		}
		close(release)
		if err := <-done; err != nil {
			t.Fatalf("first import: %v", err)
		}
		// Once the first is done, the source can be imported again.
		if _, err := ingestion.Run(t.Context(), db.Pool, testZones(ingestion.Approved,
			zone("b", `{"type":"Point","coordinates":[2.35,48.85]}`, 4326))); err != nil {
			t.Fatalf("import after: %v", err)
		}
	})

	t.Run("a job left running by a crash is closed by the next import", func(t *testing.T) {
		var id int64
		if err := db.Pool.QueryRow(t.Context(),
			`INSERT INTO import_jobs (dataset_id, status, started_at) VALUES ('test-zones', 'running', now() - interval '1 day') RETURNING id`,
		).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := ingestion.Run(t.Context(), db.Pool, testZones(ingestion.Approved,
			zone("c", `{"type":"Point","coordinates":[2.35,48.85]}`, 4326))); err != nil {
			t.Fatal(err)
		}
		var status string
		_ = db.Pool.QueryRow(t.Context(), `SELECT status FROM import_jobs WHERE id = $1`, id).Scan(&status)
		if status != "failed" {
			t.Fatalf("abandoned job status = %q, want failed", status)
		}
	})
}

// blockingAdapter signals when it starts fetching and waits to be released.
type blockingAdapter struct {
	memAdapter
	started, release chan struct{}
}

func (a blockingAdapter) Fetch(ctx context.Context, w io.Writer) error {
	close(a.started)
	<-a.release
	return a.memAdapter.Fetch(ctx, w)
}

func TestScheduler(t *testing.T) {
	db := testkit.StartPostGIS(t)
	loadTerritories(t, db)
	srv := newServer(t, db, "testdata/catalog-infrastructures.yaml")
	now := time.Now()

	daily := ingestion.Scheduled{Adapter: odre.NewProductionAdapter(serveFile(t, "testdata/odre/registre.json")), Every: 24 * time.Hour}
	zones := ingestion.Scheduled{Adapter: testZones(ingestion.Approved,
		zone("a", `{"type":"Point","coordinates":[2.35,48.85]}`, 4326)), Every: 24 * time.Hour}
	broken := ingestion.Scheduled{Adapter: odre.NewProductionAdapter(serveFile(t, "testdata/odre/registre-corrompu.json")), Every: time.Hour}

	ran := func(t *testing.T, at time.Time, s ...ingestion.Scheduled) []string {
		t.Helper()
		var ids []string
		for _, r := range ingestion.RunDue(t.Context(), db.Pool, s, at) {
			ids = append(ids, r.Dataset)
		}
		return ids
	}

	t.Run("sources never imported are due", func(t *testing.T) {
		if got := ran(t, now, daily, zones); !reflect.DeepEqual(got, []string{"odre-registre-production", "test-zones"}) {
			t.Fatalf("ran %v", got)
		}
	})

	t.Run("a source imported less than its period ago is not due", func(t *testing.T) {
		if got := ran(t, now.Add(time.Hour), daily, zones); len(got) != 0 {
			t.Fatalf("ran %v", got)
		}
	})

	t.Run("a source is due again once its period has passed", func(t *testing.T) {
		if got := ran(t, now.Add(25*time.Hour), daily); !reflect.DeepEqual(got, []string{"odre-registre-production"}) {
			t.Fatalf("ran %v", got)
		}
	})

	t.Run("a failed source is retried after its period, and the failure is visible", func(t *testing.T) {
		// Last success at +25 h; the broken source (period 1 h) is due at +27 h.
		if got := ran(t, now.Add(27*time.Hour), broken); len(got) != 1 {
			t.Fatalf("not run: %v", got)
		}
		if got := ran(t, now.Add(27*time.Hour+time.Minute), broken); len(got) != 0 {
			t.Fatalf("retried too early: %v", got)
		}
		if got := ran(t, now.Add(29*time.Hour), broken); len(got) != 1 {
			t.Fatalf("not retried: %v", got)
		}

		ds := datasetsByID(t, srv.URL)["odre-registre-production"]
		if ds.LastImport == nil || ds.LastImport.Status != "failed" {
			t.Fatalf("last import = %+v", ds.LastImport)
		}
		// The previous version is still served.
		fc, res := listInfrastructures(t, srv, url.Values{"layer": {"production-installations"}})
		if res.StatusCode != http.StatusOK || len(fc.Features) != 4 {
			t.Fatalf("features = %d", len(fc.Features))
		}
	})
}
