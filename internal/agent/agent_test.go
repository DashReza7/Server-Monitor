package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"infmonitor/internal/model"
)

func TestCounterReset(t *testing.T) {
	if rate(5, 10, 1) != 0 || rate(100, 40, 30) != 2 || rate(100, 40, 0) != 0 {
		t.Fatal("counter delta handling failed")
	}
}
func TestServerURLValidation(t *testing.T) {
	for _, u := range []string{"http://example.com", "https://example.com/other", "https://user:password@example.com", "file:///tmp/a"} {
		if ValidateURL(u) == nil {
			t.Fatalf("accepted unsafe URL %s", u)
		}
	}
	for _, u := range []string{"https://monitor.example.com", "http://127.0.0.1:8080"} {
		if e := ValidateURL(u); e != nil {
			t.Fatal(e)
		}
	}
}
func TestSpoolRoundTripAndExpiry(t *testing.T) {
	dir := t.TempDir()
	s := model.Sample{ID: "one", Time: time.Now().Unix()}
	if e := spool(dir, s); e != nil {
		t.Fatal(e)
	}
	s.ID = "old"
	s.Time = time.Now().Add(-8 * 24 * time.Hour).Unix()
	spool(dir, s)
	samples, paths, e := readSpool(dir, 30)
	if e != nil || len(samples) != 1 || len(paths) != 1 || samples[0].ID != "one" {
		t.Fatal(samples, paths, e)
	}
}
func TestHTTPCheck(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer s.Close()
	v := runCheck(context.Background(), CheckConfig{Name: "web", Kind: "http", Target: s.URL})
	if v.Status != "unhealthy" {
		t.Fatal(v)
	}
	v = runCheck(context.Background(), CheckConfig{Name: "web", Kind: "http", Target: s.URL, ExpectedStatus: 503})
	if v.Status != "healthy" {
		t.Fatal(v)
	}
}
func TestCaddyMetrics(t *testing.T) {
	v := parsePrometheus(strings.NewReader("# HELP requests\ncaddy_http_requests_total{server=\"a\"} 10\ncaddy_http_requests_total{server=\"b\"} 20\nprocess_resident_memory_bytes 1000\n"))
	if v["caddy_http_requests_total"] != 30 || v["process_resident_memory_bytes"] != 1000 {
		t.Fatal(v)
	}
}
