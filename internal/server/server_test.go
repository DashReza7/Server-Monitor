package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"infmonitor/internal/model"
	"infmonitor/internal/store"
)

func setup(t *testing.T) (*App, http.Handler) {
	t.Helper()
	s, e := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.DB.Close() })
	a := New(s, "http://localhost", http.NotFoundHandler())
	if e = a.Bootstrap("admin@example.com", "test-password-for-integration"); e != nil {
		t.Fatal(e)
	}
	return a, a.Handler()
}
func request(h http.Handler, method, path string, body any, cookie *http.Cookie, credential string) *httptest.ResponseRecorder {
	var b bytes.Buffer
	if body != nil {
		json.NewEncoder(&b).Encode(body)
	}
	r := httptest.NewRequest(method, path, &b)
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = "127.0.0.1:12345"
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if credential != "" {
		r.Header.Set("Authorization", "Bearer "+credential)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func signIn(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	w := request(h, "POST", "/api/login", map[string]string{"email": "admin@example.com", "password": "test-password-for-integration"}, nil, "")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	return w.Result().Cookies()[0]
}

func TestEnrollmentIngestionAndRevocation(t *testing.T) {
	_, h := setup(t)
	cookie := signIn(t, h)
	w := request(h, "POST", "/api/enrollment", map[string]string{"name": "Linux VPS", "tags": "test"}, cookie, "")
	if w.Code != 201 {
		t.Fatal(w.Body.String())
	}
	var enrollment map[string]any
	json.Unmarshal(w.Body.Bytes(), &enrollment)
	w = request(h, "POST", "/api/agent/enroll", map[string]any{"token": enrollment["token"]}, nil, "")
	if w.Code != 201 {
		t.Fatal(w.Body.String())
	}
	var identity map[string]string
	json.Unmarshal(w.Body.Bytes(), &identity)
	repeat := request(h, "POST", "/api/agent/enroll", map[string]any{"token": enrollment["token"]}, nil, "")
	if repeat.Code != 401 {
		t.Fatal("enrollment token was reusable")
	}
	cpu := 25.0
	s := model.Sample{ID: "sample", Time: time.Now().Unix(), CPU: &cpu, MemoryTotal: 1000, MemoryUsed: 500}
	w = request(h, "POST", "/api/agent/ingest", map[string]any{"samples": []model.Sample{s}}, nil, identity["credential"])
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	w = request(h, "GET", "/api/servers", nil, cookie, "")
	var servers []model.Server
	json.Unmarshal(w.Body.Bytes(), &servers)
	if len(servers) != 1 || servers[0].Status != "online" || servers[0].Latest.MemoryUsed != 500 {
		t.Fatal(w.Body.String())
	}
	request(h, "POST", "/api/servers/"+identity["id"]+"/revoke", nil, cookie, "")
	w = request(h, "POST", "/api/agent/ingest", map[string]any{"samples": []model.Sample{s}}, nil, identity["credential"])
	if w.Code != 401 {
		t.Fatal("revoked credential accepted")
	}
}

func TestViewerPermissionsAndOrigin(t *testing.T) {
	a, h := setup(t)
	cookie := signIn(t, h)
	w := request(h, "POST", "/api/invites", map[string]string{"email": "viewer@example.com", "role": "viewer"}, cookie, "")
	if w.Code != 201 {
		t.Fatal(w.Body.String())
	}
	p, _ := passwordHash("viewer-password-value")
	a.Store.DB.Exec("INSERT INTO users(id,email,name,role,password,created) VALUES('viewer','v@example.com','Viewer','viewer',?,?)", p, time.Now().Unix())
	a.Store.DB.Exec("INSERT INTO sessions VALUES(?,'viewer',?)", hash("viewer-cookie"), time.Now().Add(time.Hour).Unix())
	viewer := &http.Cookie{Name: "infmonitor_session", Value: "viewer-cookie"}
	for _, path := range []string{"/api/enrollment", "/api/invites"} {
		w = request(h, "POST", path, map[string]string{}, viewer, "")
		if w.Code != 403 {
			t.Fatalf("viewer could mutate %s: %d", path, w.Code)
		}
	}
	r := httptest.NewRequest("POST", "/api/logout", nil)
	r.AddCookie(cookie)
	r.Header.Set("Origin", "https://attacker.example")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("cross-origin request accepted")
	}
	w = request(h, "GET", "/api/servers", nil, nil, "")
	if w.Code != 401 {
		t.Fatal("unauthenticated read accepted")
	}
}

func TestMissingAndStaleData(t *testing.T) {
	a, _ := setup(t)
	now := time.Now().Unix()
	latest := fmt.Sprintf(`{"time":%d}`, now-300)
	a.Store.DB.Exec("INSERT INTO servers(id,name,credential,created,last_seen,latest) VALUES('a','a','a',?,?,?)", now, now, latest)
	s, e := a.Store.Servers(t.Context())
	if e != nil || s[0].Status != "stale" {
		t.Fatal(s, e)
	}
	a.Store.DB.Exec("UPDATE servers SET last_seen=?", now-100)
	s, _ = a.Store.Servers(t.Context())
	if s[0].Status != "offline" {
		t.Fatal(s)
	}
}

func TestTOTPAndForecast(t *testing.T) {
	full := predict("/", []diskPoint{{Time: 1, Total: 100, Used: 95}})
	if full.Status != "threshold-reached" {
		t.Fatal("current capacity must not require a historical trend", full)
	}
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	counter, ok := verifyTOTP(secret, "287082", time.Unix(59, 0))
	if !ok || counter != 1 {
		t.Fatal("RFC 6238 vector failed")
	}
	p := []diskPoint{}
	for i := 0; i < 49; i++ {
		p = append(p, diskPoint{Time: int64(i * 3600), Total: 1000, Used: 100 + float64(i)*10})
	}
	f := predict("/", p)
	if f.Status != "growing" || f.Days == nil || *f.Days < 1.3 || *f.Days > 1.4 {
		t.Fatalf("unexpected forecast %+v", f)
	}
	p[len(p)-1].Used = 10
	if f = predict("/", p); f.Status != "insufficient-data" {
		t.Fatal("cleanup should restart learning", f)
	}
}

func TestMalformedMetricsAreRejected(t *testing.T) {
	s := model.Sample{ID: "a", Time: time.Now().Unix(), MemoryTotal: 100, MemoryUsed: 101}
	if validSample(s) {
		t.Fatal("invalid memory accepted")
	}
	if _, _, e := timeRange(httptest.NewRequest("GET", "/?from=-1", nil)); e == nil {
		t.Fatal("invalid range accepted")
	}
}
