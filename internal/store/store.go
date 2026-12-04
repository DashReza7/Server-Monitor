package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"infmonitor/internal/model"
	_ "modernc.org/sqlite"
)

type Store struct {
	DB    *sql.DB
	Write sync.Mutex
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=cache_size(-4096)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	s := &Store{DB: db}
	if err = s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate() error {
	_, err := s.DB.Exec(`
CREATE TABLE IF NOT EXISTS schema_version (version INTEGER PRIMARY KEY);
INSERT OR IGNORE INTO schema_version VALUES(1);
CREATE TABLE IF NOT EXISTS users (id TEXT PRIMARY KEY, email TEXT UNIQUE NOT NULL, name TEXT NOT NULL, role TEXT NOT NULL CHECK(role IN ('admin','operator','viewer')), password TEXT NOT NULL, totp TEXT NOT NULL DEFAULT '', totp_pending TEXT NOT NULL DEFAULT '', totp_last INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sessions (token TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS invites (token TEXT PRIMARY KEY, email TEXT NOT NULL, role TEXT NOT NULL, expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS enrollment (token TEXT PRIMARY KEY, name TEXT NOT NULL, tags TEXT NOT NULL, expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS servers (id TEXT PRIMARY KEY, name TEXT NOT NULL, tags TEXT NOT NULL DEFAULT '', credential TEXT UNIQUE NOT NULL, created INTEGER NOT NULL, last_seen INTEGER NOT NULL DEFAULT 0, latest TEXT, revoked INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS samples (server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE, time INTEGER NOT NULL, sample_id TEXT NOT NULL, cpu REAL, memory REAL NOT NULL, net_in REAL NOT NULL, net_out REAL NOT NULL, disk_read REAL NOT NULL, disk_write REAL NOT NULL, PRIMARY KEY(server_id,time), UNIQUE(server_id,sample_id));
CREATE INDEX IF NOT EXISTS samples_time ON samples(time);
CREATE TABLE IF NOT EXISTS disk_samples (server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE, mount TEXT NOT NULL, time INTEGER NOT NULL, total REAL NOT NULL, used REAL NOT NULL, PRIMARY KEY(server_id,mount,time));
CREATE INDEX IF NOT EXISTS disk_samples_time ON disk_samples(time);
CREATE TABLE IF NOT EXISTS check_samples (server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,name TEXT NOT NULL,time INTEGER NOT NULL,status TEXT NOT NULL,latency REAL NOT NULL,PRIMARY KEY(server_id,name,time));
CREATE INDEX IF NOT EXISTS check_samples_time ON check_samples(time);
CREATE TABLE IF NOT EXISTS rollups (server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE, resolution INTEGER NOT NULL, time INTEGER NOT NULL, cpu REAL, cpu_min REAL, cpu_max REAL, cpu_count INTEGER NOT NULL, memory REAL NOT NULL, net_in REAL NOT NULL, net_out REAL NOT NULL, disk_read REAL NOT NULL, disk_write REAL NOT NULL, count INTEGER NOT NULL, PRIMARY KEY(server_id,resolution,time));
CREATE INDEX IF NOT EXISTS rollups_time ON rollups(resolution,time);
CREATE TABLE IF NOT EXISTS audit (id INTEGER PRIMARY KEY AUTOINCREMENT, time INTEGER NOT NULL, actor TEXT NOT NULL, action TEXT NOT NULL, target TEXT NOT NULL);
`)
	if err != nil {
		return err
	}
	var version int
	if err = s.DB.QueryRow("SELECT MAX(version) FROM schema_version").Scan(&version); err != nil {
		return err
	}
	if version < 2 {
		tx, e := s.DB.Begin()
		if e != nil {
			return e
		}
		defer tx.Rollback()
		_, e = tx.Exec(`ALTER TABLE rollups ADD COLUMN memory_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE rollups ADD COLUMN network_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE rollups ADD COLUMN disk_count INTEGER NOT NULL DEFAULT 0;
UPDATE rollups SET memory_count=count,network_count=count,disk_count=count;
INSERT INTO schema_version VALUES(2);`)
		if e != nil {
			return e
		}
		return tx.Commit()
	}
	return nil
}

func (s *Store) Audit(actor, action, target string) {
	_, _ = s.DB.Exec("INSERT INTO audit(time,actor,action,target) VALUES(?,?,?,?)", time.Now().Unix(), actor, action, target)
}

func (s *Store) Servers(ctx context.Context) ([]model.Server, error) {
	rows, err := s.DB.QueryContext(ctx, "SELECT id,name,tags,created,last_seen,latest,revoked FROM servers ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Server{}
	for rows.Next() {
		var v model.Server
		var latest sql.NullString
		if err = rows.Scan(&v.ID, &v.Name, &v.Tags, &v.Created, &v.LastSeen, &latest, &v.Revoked); err != nil {
			return nil, err
		}
		if latest.Valid {
			_ = json.Unmarshal([]byte(latest.String), &v.Latest)
		}
		v.Status = "online"
		if v.LastSeen == 0 {
			v.Status = "pending"
		} else if time.Now().Unix()-v.LastSeen > 90 {
			v.Status = "offline"
		} else if v.Latest == nil || time.Now().Unix()-v.Latest.Time > 90 {
			v.Status = "stale"
		}
		if v.Revoked {
			v.Status = "revoked"
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) Ingest(ctx context.Context, id string, samples []model.Sample) error {
	s.Write.Lock()
	defer s.Write.Unlock()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	for _, v := range samples {
		if v.Disks == nil {
			v.Disks = []model.Disk{}
		}
		if v.Interfaces == nil {
			v.Interfaces = []model.Interface{}
		}
		if v.Checks == nil {
			v.Checks = []model.Check{}
		}
		if v.Errors == nil {
			v.Errors = []string{}
		}
		if v.Time > now+120 || v.Time < now-7*86400 {
			continue
		}
		memory := 0.0
		memoryCount, networkCount, diskCount := 0, 1, 1
		if v.MemoryTotal > 0 {
			memory = 100 * float64(v.MemoryUsed) / float64(v.MemoryTotal)
			memoryCount = 1
		}
		if v.NetworkAvailable != nil && !*v.NetworkAvailable {
			networkCount = 0
		}
		if v.DiskIOAvailable != nil && !*v.DiskIOAvailable {
			diskCount = 0
		}
		res, e := tx.ExecContext(ctx, "INSERT OR IGNORE INTO samples VALUES(?,?,?,?,?,?,?,?,?)", id, v.Time, v.ID, v.CPU, memory, v.NetworkIn, v.NetworkOut, v.DiskRead, v.DiskWrite)
		if e != nil {
			return e
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			continue
		}
		for _, d := range v.Disks {
			if _, e = tx.ExecContext(ctx, "INSERT OR IGNORE INTO disk_samples VALUES(?,?,?,?,?)", id, d.Mount, v.Time, d.Total, d.Used); e != nil {
				return e
			}
		}
		for _, check := range v.Checks {
			if _, e = tx.ExecContext(ctx, "INSERT OR IGNORE INTO check_samples VALUES(?,?,?,?,?)", id, check.Name, v.Time, check.Status, check.LatencyMS); e != nil {
				return e
			}
		}
		for _, resolution := range []int64{60, 3600} {
			cpuCount := 0
			if v.CPU != nil {
				cpuCount = 1
			}
			_, e = tx.ExecContext(ctx, `INSERT INTO rollups VALUES(?,?,?,?,?,?,?,?,?,?,?,?,1,?,?,?)
ON CONFLICT(server_id,resolution,time) DO UPDATE SET
cpu=CASE WHEN rollups.cpu_count+excluded.cpu_count>0 THEN (COALESCE(rollups.cpu,0)*rollups.cpu_count+COALESCE(excluded.cpu,0)*excluded.cpu_count)/(rollups.cpu_count+excluded.cpu_count) ELSE NULL END,
cpu_min=CASE WHEN rollups.cpu_min IS NULL THEN excluded.cpu_min WHEN excluded.cpu_min IS NULL THEN rollups.cpu_min ELSE MIN(rollups.cpu_min,excluded.cpu_min) END,
cpu_max=CASE WHEN rollups.cpu_max IS NULL THEN excluded.cpu_max WHEN excluded.cpu_max IS NULL THEN rollups.cpu_max ELSE MAX(rollups.cpu_max,excluded.cpu_max) END,
cpu_count=rollups.cpu_count+excluded.cpu_count,
memory=COALESCE((rollups.memory*rollups.memory_count+excluded.memory*excluded.memory_count)/NULLIF(rollups.memory_count+excluded.memory_count,0),0),
net_in=COALESCE((rollups.net_in*rollups.network_count+excluded.net_in*excluded.network_count)/NULLIF(rollups.network_count+excluded.network_count,0),0),
net_out=COALESCE((rollups.net_out*rollups.network_count+excluded.net_out*excluded.network_count)/NULLIF(rollups.network_count+excluded.network_count,0),0),
disk_read=COALESCE((rollups.disk_read*rollups.disk_count+excluded.disk_read*excluded.disk_count)/NULLIF(rollups.disk_count+excluded.disk_count,0),0),
disk_write=COALESCE((rollups.disk_write*rollups.disk_count+excluded.disk_write*excluded.disk_count)/NULLIF(rollups.disk_count+excluded.disk_count,0),0),
memory_count=rollups.memory_count+excluded.memory_count,network_count=rollups.network_count+excluded.network_count,disk_count=rollups.disk_count+excluded.disk_count,count=rollups.count+1`, id, resolution, v.Time/resolution*resolution, v.CPU, v.CPU, v.CPU, cpuCount, memory, v.NetworkIn, v.NetworkOut, v.DiskRead, v.DiskWrite, memoryCount, networkCount, diskCount)
			if e != nil {
				return e
			}
		}
		b, e := json.Marshal(v)
		if e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, `UPDATE servers SET latest=? WHERE id=? AND (latest IS NULL OR COALESCE(json_extract(latest,'$.time'),0)<?)`, string(b), id, v.Time)
		if e != nil {
			return e
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE servers SET last_seen=? WHERE id=?", now, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) History(ctx context.Context, id string, from, to int64) ([]model.Point, error) {
	span := to - from
	step := int64(60)
	if span > 86400*7 {
		step = 3600
	}
	bucket := (span + 599) / 600
	if bucket < step {
		bucket = step
	}
	bucket = (bucket + step - 1) / step * step
	rows, err := s.DB.QueryContext(ctx, `SELECT time/?*?, SUM(cpu*cpu_count)/NULLIF(SUM(cpu_count),0), MIN(cpu_min),MAX(cpu_max),SUM(memory*memory_count)/NULLIF(SUM(memory_count),0),SUM(net_in*network_count)/NULLIF(SUM(network_count),0),SUM(net_out*network_count)/NULLIF(SUM(network_count),0),SUM(disk_read*disk_count)/NULLIF(SUM(disk_count),0),SUM(disk_write*disk_count)/NULLIF(SUM(disk_count),0),SUM(count) FROM rollups WHERE server_id=? AND resolution=? AND time>=? AND time<=? GROUP BY time/? ORDER BY time/?`, bucket, bucket, id, step, from, to, bucket, bucket)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Point{}
	for rows.Next() {
		var v model.Point
		v.BucketSeconds = bucket
		if err = rows.Scan(&v.Time, &v.CPU, &v.CPUMin, &v.CPUMax, &v.Memory, &v.NetworkIn, &v.NetworkOut, &v.DiskRead, &v.DiskWrite, &v.Count); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) Maintenance(ctx context.Context) error {
	now := time.Now().Unix()
	queries := []struct {
		query string
		args  []any
	}{
		{"DELETE FROM samples WHERE rowid IN (SELECT rowid FROM samples WHERE time<? LIMIT 5000)", []any{now - 7*86400}},
		{"DELETE FROM disk_samples WHERE rowid IN (SELECT rowid FROM disk_samples WHERE time<? LIMIT 5000)", []any{now - 7*86400}},
		{"DELETE FROM check_samples WHERE rowid IN (SELECT rowid FROM check_samples WHERE time<? LIMIT 10000)", []any{now - 7*86400}},
		{"DELETE FROM rollups WHERE rowid IN (SELECT rowid FROM rollups WHERE resolution=60 AND time<? LIMIT 5000)", []any{now - 90*86400}},
		{"DELETE FROM rollups WHERE rowid IN (SELECT rowid FROM rollups WHERE resolution=3600 AND time<? LIMIT 5000)", []any{now - 365*86400}},
		{"DELETE FROM sessions WHERE expires<?", []any{now}},
		{"DELETE FROM invites WHERE expires<?", []any{now}},
		{"DELETE FROM enrollment WHERE expires<?", []any{now}},
		{"DELETE FROM audit WHERE id IN (SELECT id FROM audit WHERE time<? LIMIT 5000)", []any{now - 365*86400}},
	}
	for _, q := range queries {
		if _, err := s.DB.ExecContext(ctx, q.query, q.args...); err != nil {
			return fmt.Errorf("retention: %w", err)
		}
	}
	_, err := s.DB.ExecContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)")
	return err
}
