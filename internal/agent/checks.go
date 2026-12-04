package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"
	"infmonitor/internal/model"
)

func runChecks(ctx context.Context, configs []CheckConfig) []model.Check {
	out := make([]model.Check, len(configs))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				out[i] = runCheck(ctx, configs[i])
			}
		}()
	}
	for i := range configs {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return out
}

func runCheck(parent context.Context, c CheckConfig) model.Check {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	started := time.Now()
	v := model.Check{Name: c.Name, Kind: c.Kind, Target: c.Target, Status: "healthy"}
	var err error
	switch c.Kind {
	case "service", "systemd", "windows":
		var status string
		status, err = serviceStatus(ctx, c.Target)
		if err == nil && status != "active" {
			v.Status = "unhealthy"
			v.Message = status
		}
	case "process":
		var procs []*process.Process
		procs, err = process.ProcessesWithContext(ctx)
		found := false
		if err == nil {
			for _, p := range procs {
				name, e := p.NameWithContext(ctx)
				if e == nil && strings.EqualFold(name, c.Target) {
					found = true
					break
				}
			}
			if !found {
				v.Status = "unhealthy"
				v.Message = "Process not running"
			}
		}
	case "tcp":
		var conn net.Conn
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", c.Target)
		if err == nil {
			conn.Close()
		}
	case "dns":
		var addresses []string
		addresses, err = net.DefaultResolver.LookupHost(ctx, c.Target)
		if err == nil {
			v.Message = strings.Join(addresses, ", ")
		}
	case "http", "caddy":
		var req *http.Request
		req, err = http.NewRequestWithContext(ctx, "GET", c.Target, nil)
		if err != nil {
			break
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			err = fmt.Errorf("HTTP or HTTPS URL required")
			break
		}
		client := &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("too many redirects")
			}
			return nil
		}}
		var res *http.Response
		res, err = client.Do(req)
		if err != nil {
			break
		}
		defer res.Body.Close()
		v.Message = res.Status
		if c.ExpectedStatus > 0 && res.StatusCode != c.ExpectedStatus || c.ExpectedStatus == 0 && (res.StatusCode < 200 || res.StatusCode >= 400) {
			v.Status = "unhealthy"
		}
		if c.Kind == "caddy" && v.Status == "healthy" {
			v.Metrics = parsePrometheus(io.LimitReader(res.Body, 1<<20))
			if len(v.Metrics) == 0 {
				v.Status = "unknown"
				v.Message = "No supported metrics; enable Caddy metrics"
			}
		} else {
			_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		}
	case "xray":
		if c.Executable == "" {
			err = fmt.Errorf("set executable to the local xray binary")
			break
		}
		cmd := exec.CommandContext(ctx, c.Executable, "api", "statsquery", "--server="+c.Target, "-pattern", "inbound>>>", "-reset=false")
		var output limitedBuffer
		output.limit = 1 << 20
		cmd.Stdout = &output
		cmd.Stderr = io.Discard
		err = cmd.Run()
		if err != nil {
			err = fmt.Errorf("Xray statistics unavailable; check API address and StatsService configuration")
			break
		}
		var stats struct {
			Stat []struct {
				Name  string      `json:"name"`
				Value json.Number `json:"value"`
			} `json:"stat"`
		}
		err = json.Unmarshal(output.Bytes(), &stats)
		if err == nil {
			v.Metrics = map[string]float64{}
			for _, stat := range stats.Stat {
				n, e := strconv.ParseFloat(string(stat.Value), 64)
				if e == nil {
					v.Metrics[stat.Name] = n
				}
			}
			if len(v.Metrics) == 0 {
				v.Status = "unknown"
				v.Message = "No inbound traffic counters returned"
			}
		}
	default:
		err = fmt.Errorf("unsupported check kind %q", c.Kind)
	}
	v.LatencyMS = float64(time.Since(started).Microseconds()) / 1000
	if err != nil {
		v.Status = "unknown"
		if c.Kind == "http" || c.Kind == "tcp" || c.Kind == "dns" {
			v.Status = "unhealthy"
		}
		v.Message = err.Error()
	}
	if len(v.Message) > 300 {
		v.Message = v.Message[:300]
	}
	return v
}

type limitedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if b.Len()+n > b.limit {
		return 0, fmt.Errorf("output exceeds limit")
	}
	return b.Buffer.Write(p)
}

func parsePrometheus(r io.Reader) map[string]float64 {
	out := map[string]float64{}
	scan := bufio.NewScanner(r)
	for scan.Scan() {
		line := scan.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.SplitN(fields[0], "{", 2)[0]
		switch name {
		case "caddy_http_requests_total", "caddy_http_request_duration_seconds_sum", "caddy_http_request_duration_seconds_count", "caddy_http_response_size_bytes_sum", "caddy_http_requests_in_flight", "go_goroutines", "process_resident_memory_bytes":
			n, e := strconv.ParseFloat(fields[len(fields)-1], 64)
			if e == nil {
				out[name] += n
			}
		}
	}
	return out
}
