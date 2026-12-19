package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"infmonitor/internal/model"
)

// newClient connects to the central server, through proxyURL when it is set.
// Checks use their own clients, so a proxy does not change what they measure.
// Host names are resolved by the proxy, including for socks5://.
func newClient(proxyURL string) (*http.Client, error) {
	if e := ValidateProxy(proxyURL); e != nil {
		return nil, e
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxyURL != "" {
		u, e := url.Parse(proxyURL)
		if e != nil {
			return nil, errors.New("invalid proxyURL")
		}
		transport.Proxy = http.ProxyURL(u)
	}
	return &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func Enroll(ctx context.Context, path, serverURL, proxyURL, enrollmentToken string) error {
	if e := ValidateURL(serverURL); e != nil {
		return e
	}
	client, e := newClient(proxyURL)
	if e != nil {
		return e
	}
	if enrollmentToken == "" {
		return errors.New("set INFMONITOR_ENROLLMENT_TOKEN to a fresh enrollment token")
	}
	if _, e := os.Stat(path); e == nil {
		return errors.New("configuration already exists; use a new path to avoid overwriting credentials")
	}
	b, _ := json.Marshal(map[string]string{"token": enrollmentToken})
	req, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(serverURL, "/")+"/api/agent/enroll", bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	res, e := client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 201 {
		return fmt.Errorf("enrollment failed (HTTP %d); verify the token and server URL", res.StatusCode)
	}
	var out struct {
		ID         string `json:"id"`
		Credential string `json:"credential"`
	}
	if e = json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&out); e != nil {
		return e
	}
	if out.Credential == "" {
		return errors.New("server returned no credential")
	}
	return Save(path, Config{ServerURL: strings.TrimRight(serverURL, "/"), ProxyURL: proxyURL, Credential: out.Credential, ServerID: out.ID, IntervalSeconds: 30, Checks: []CheckConfig{}})
}

func Run(ctx context.Context, c Config) error {
	if e := os.MkdirAll(c.SpoolDirectory, 0700); e != nil {
		return e
	}
	client, e := newClient(c.ProxyURL)
	if e != nil {
		return e
	}
	collector := &Collector{}
	ticker := time.NewTicker(time.Duration(c.IntervalSeconds) * time.Second)
	defer ticker.Stop()
	backoff := time.Duration(0)
	nextSend := time.Time{}
	for {
		if ctx.Err() != nil {
			return nil
		}
		collectCtx, cancel := context.WithTimeout(ctx, time.Duration(c.IntervalSeconds)*time.Second)
		s := collector.Collect(collectCtx, c.Checks)
		cancel()
		if e := spool(c.SpoolDirectory, s); e != nil {
			slog.Error("cannot buffer sample", "error", e)
		}
		if !time.Now().Before(nextSend) {
			e := send(ctx, client, c, []model.Sample{s})
			if e == nil {
				backoff = 0
				_ = os.Remove(filepath.Join(c.SpoolDirectory, spoolName(s)))
				for n := 0; n < 4; n++ {
					pending, paths, e := readSpool(c.SpoolDirectory, 30)
					if e != nil || len(pending) == 0 {
						break
					}
					if e = send(ctx, client, c, pending); e != nil {
						break
					}
					for _, path := range paths {
						_ = os.Remove(path)
					}
				}
			} else {
				if errors.Is(e, errRevoked) {
					return e
				}
				if backoff == 0 {
					backoff = 30 * time.Second
				} else {
					backoff *= 2
				}
				if backoff > 5*time.Minute {
					backoff = 5 * time.Minute
				}
				nextSend = time.Now().Add(backoff)
				slog.Warn("server unavailable; metrics buffered", "error", e, "retryIn", backoff)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

var errRevoked = errors.New("agent credential rejected; create a new enrollment in the dashboard")

func send(ctx context.Context, client *http.Client, c Config, samples []model.Sample) error {
	b, e := json.Marshal(map[string]any{"samples": samples})
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", c.ServerURL+"/api/agent/ingest", bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+c.Credential)
	req.Header.Set("Content-Type", "application/json")
	res, e := client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	if res.StatusCode == 401 {
		return errRevoked
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("ingestion returned HTTP %d", res.StatusCode)
	}
	return nil
}
func spoolName(s model.Sample) string { return fmt.Sprintf("%020d-%s.json", s.Time, s.ID) }
func spool(dir string, s model.Sample) error {
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	path := filepath.Join(dir, spoolName(s))
	if e = os.WriteFile(path+".tmp", b, 0600); e != nil {
		return e
	}
	if e = os.Rename(path+".tmp", path); e != nil {
		return e
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return e
	}
	var size int64
	files := []os.DirEntry{}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
			info, e := entry.Info()
			if e == nil {
				size += info.Size()
				files = append(files, entry)
			}
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name() < files[j].Name() })
	for i, entry := range files {
		if size <= 16<<20 && len(files)-i <= 2000 {
			break
		}
		info, e := entry.Info()
		if e != nil {
			continue
		}
		if e = os.Remove(filepath.Join(dir, entry.Name())); e != nil {
			return e
		}
		size -= info.Size()
		slog.Warn("offline buffer full; discarded oldest sample")
	}
	return nil
}
func readSpool(dir string, limit int) ([]model.Sample, []string, error) {
	entries, e := os.ReadDir(dir)
	if e != nil {
		return nil, nil, e
	}
	samples := []model.Sample{}
	paths := []string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		b, e := os.ReadFile(path)
		if e != nil {
			return nil, nil, e
		}
		var s model.Sample
		if json.Unmarshal(b, &s) != nil || s.Time < time.Now().Add(-7*24*time.Hour).Unix() {
			_ = os.Remove(path)
			continue
		}
		samples = append(samples, s)
		paths = append(paths, path)
		if len(samples) >= limit {
			break
		}
	}
	return samples, paths, nil
}
