package store

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"infmonitor/internal/model"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, e := Open(filepath.Join(t.TempDir(), "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.DB.Close() })
	return s
}
func addServer(t *testing.T, s *Store, id string) {
	t.Helper()
	_, e := s.DB.Exec("INSERT INTO servers(id,name,credential,created) VALUES(?,?,?,?)", id, id, id, time.Now().Unix())
	if e != nil {
		t.Fatal(e)
	}
}
func sample(id string, at int64, cpu float64) model.Sample {
	return model.Sample{ID: id, Time: at, CPU: &cpu, MemoryTotal: 100, MemoryUsed: 40, NetworkIn: 100, Disks: []model.Disk{{Mount: "/", Total: 1000, Used: 400}}}
}

func TestIngestDeduplicatesAndPreservesLatest(t *testing.T) {
	s := testStore(t)
	addServer(t, s, "one")
	now := time.Now().Unix() / 60 * 60
	ctx := context.Background()
	newer := sample("new", now, 80)
	older := sample("old", now-30, 20)
	if e := s.Ingest(ctx, "one", []model.Sample{newer, older, newer}); e != nil {
		t.Fatal(e)
	}
	var n int
	s.DB.QueryRow("SELECT count(*) FROM samples").Scan(&n)
	if n != 2 {
		t.Fatalf("duplicates stored: %d", n)
	}
	servers, e := s.Servers(ctx)
	if e != nil || servers[0].Latest.ID != "new" {
		t.Fatalf("latest overwritten: %+v %v", servers, e)
	}
	history, e := s.History(ctx, "one", now-3600, now+60)
	if e != nil || len(history) != 2 {
		t.Fatalf("history: %+v %v", history, e)
	}
	if *history[1].CPU != 80 {
		t.Fatal("incorrect aggregate")
	}
}

func TestRollupWeightedAverageAndNullCPU(t *testing.T) {
	s := testStore(t)
	addServer(t, s, "one")
	at := time.Now().Unix() / 60 * 60
	v := sample("warmup", at, 0)
	v.CPU = nil
	if e := s.Ingest(context.Background(), "one", []model.Sample{v, sample("a", at+1, 20), sample("b", at+2, 80)}); e != nil {
		t.Fatal(e)
	}
	var avg, min, max float64
	var count, cpuCount int
	e := s.DB.QueryRow("SELECT cpu,cpu_min,cpu_max,count,cpu_count FROM rollups WHERE resolution=60").Scan(&avg, &min, &max, &count, &cpuCount)
	if e != nil {
		t.Fatal(e)
	}
	if avg != 50 || min != 20 || max != 80 || count != 3 || cpuCount != 2 {
		t.Fatalf("bad rollup %v %v %v %v %v", avg, min, max, count, cpuCount)
	}
}

func TestRetentionKeepsSummaries(t *testing.T) {
	s := testStore(t)
	addServer(t, s, "one")
	at := time.Now().Add(-8 * 24 * time.Hour).Unix()
	_, e := s.DB.Exec("INSERT INTO samples VALUES('one',?,'old',1,1,1,1,1,1)", at)
	if e != nil {
		t.Fatal(e)
	}
	_, e = s.DB.Exec("INSERT INTO rollups VALUES('one',60,?,1,1,1,1,1,1,1,1,1,1,1,1,1)", at)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.Maintenance(context.Background()); e != nil {
		t.Fatal(e)
	}
	var raw, rollups int
	s.DB.QueryRow("SELECT count(*) FROM samples").Scan(&raw)
	s.DB.QueryRow("SELECT count(*) FROM rollups").Scan(&rollups)
	if raw != 0 || rollups != 1 {
		t.Fatalf("unexpected retention %d/%d", raw, rollups)
	}
}

func TestTwentyAgentsConcurrentIngestion(t *testing.T) {
	s := testStore(t)
	for i := 0; i < 20; i++ {
		addServer(t, s, fmt.Sprint(i))
	}
	now := time.Now().Unix()
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			batch := []model.Sample{}
			for j := 0; j < 60; j++ {
				batch = append(batch, sample(fmt.Sprint(j), now-int64(j*30), float64(i)))
			}
			if e := s.Ingest(context.Background(), fmt.Sprint(i), batch); e != nil {
				t.Error(e)
			}
		}(i)
	}
	wg.Wait()
	var n int
	s.DB.QueryRow("SELECT count(*) FROM samples").Scan(&n)
	if n != 1200 {
		t.Fatalf("expected 1200 samples, got %d", n)
	}
	t.Logf("20 concurrent agents, 1200 samples: %s", time.Since(start))
}

func TestBackupRestores(t *testing.T) {
	s := testStore(t)
	addServer(t, s, "one")
	path := filepath.Join(t.TempDir(), "backup.db")
	if _, e := s.DB.Exec("VACUUM INTO ?", path); e != nil {
		t.Fatal(e)
	}
	restored, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.DB.Close()
	var n int
	if e = restored.DB.QueryRow("SELECT count(*) FROM servers").Scan(&n); e != nil || n != 1 {
		t.Fatalf("restore failed %v %d", e, n)
	}
}

func TestMissingMetricsDoNotBecomeZero(t *testing.T) {
	s := testStore(t)
	addServer(t, s, "one")
	now := time.Now().Unix() / 60 * 60
	v := sample("missing", now, 1)
	v.MemoryTotal = 0
	v.MemoryUsed = 0
	no := false
	v.NetworkAvailable = &no
	v.DiskIOAvailable = &no
	if e := s.Ingest(context.Background(), "one", []model.Sample{v}); e != nil {
		t.Fatal(e)
	}
	history, e := s.History(context.Background(), "one", now-1, now+60)
	if e != nil {
		t.Fatal(e)
	}
	if len(history) != 1 || history[0].Memory != nil || history[0].NetworkIn != nil || history[0].DiskRead != nil {
		t.Fatalf("unavailable counters became zero: %+v", history)
	}
	v = sample("valid", now+1, 10)
	if e = s.Ingest(context.Background(), "one", []model.Sample{v}); e != nil {
		t.Fatal(e)
	}
	history, e = s.History(context.Background(), "one", now-1, now+60)
	if e != nil || history[0].Memory == nil || *history[0].Memory != 40 {
		t.Fatal("missing values distorted aggregate", history, e)
	}
}
