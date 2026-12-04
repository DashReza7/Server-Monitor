package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	"infmonitor/internal/model"
	"infmonitor/internal/store"
)

type App struct {
	Store         *store.Store
	PublicURL     string
	SecureCookies bool
	UI            http.Handler
	dummyPassword string
	loginMu       sync.Mutex
	attempts      map[string]attempt
	forecastMu    sync.Mutex
	forecasts     map[string]cachedForecast
	ingestSlots   chan struct{}
}
type attempt struct {
	count int
	until time.Time
}

func New(s *store.Store, publicURL string, ui http.Handler) *App {
	p, _ := bcrypt.GenerateFromPassword([]byte(token()), bcrypt.DefaultCost)
	return &App{Store: s, PublicURL: strings.TrimRight(publicURL, "/"), SecureCookies: strings.HasPrefix(publicURL, "https://"), UI: ui, dummyPassword: string(p), attempts: map[string]attempt{}, ingestSlots: make(chan struct{}, 4)}
}

func (a *App) allowLogin(remote string) bool {
	host, _, _ := net.SplitHostPort(remote)
	a.loginMu.Lock()
	defer a.loginMu.Unlock()
	now := time.Now()
	if len(a.attempts) > 2000 {
		for k, v := range a.attempts {
			if now.After(v.until) {
				delete(a.attempts, k)
			}
		}
		if len(a.attempts) > 2000 {
			return false
		}
	}
	v := a.attempts[host]
	if now.After(v.until) {
		v = attempt{until: now.Add(time.Minute)}
	}
	v.count++
	a.attempts[host] = v
	return v.count <= 12
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, message string) {
	reply(w, status, map[string]string{"error": message})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		fail(w, 415, "Expected application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		fail(w, 400, "Invalid request body")
		return false
	}
	if e := d.Decode(&struct{}{}); e != io.EOF {
		fail(w, 400, "Expected one JSON value")
		return false
	}
	return true
}
func validEmail(s string) bool {
	v, e := mail.ParseAddress(s)
	return e == nil && v.Address == s && len(s) <= 254
}
func roleOK(s string) bool { return s == "admin" || s == "operator" || s == "viewer" }

type endpoint func(http.ResponseWriter, *http.Request, model.User)

func (a *App) auth(minRole string, f endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, e := a.user(r)
		if e != nil {
			fail(w, 401, "Sign in to continue")
			return
		}
		if minRole == "admin" && u.Role != "admin" || minRole == "operator" && u.Role == "viewer" {
			fail(w, 403, "Your role cannot perform this action")
			return
		}
		f(w, r, u)
	}
}

func (a *App) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		ctx, c := context.WithTimeout(r.Context(), 2*time.Second)
		defer c()
		if a.Store.DB.PingContext(ctx) != nil {
			fail(w, 503, "Database unavailable")
			return
		}
		reply(w, 200, map[string]string{"status": "ok", "version": "0.1.0"})
	})
	m.HandleFunc("POST /api/login", a.login)
	m.HandleFunc("POST /api/invites/accept", a.acceptInvite)
	m.HandleFunc("GET /api/me", a.auth("viewer", func(w http.ResponseWriter, r *http.Request, u model.User) { reply(w, 200, u) }))
	m.HandleFunc("POST /api/logout", a.auth("viewer", a.logout))
	m.HandleFunc("POST /api/security", a.auth("viewer", a.security))
	m.HandleFunc("GET /api/servers", a.auth("viewer", func(w http.ResponseWriter, r *http.Request, u model.User) {
		v, e := a.Store.Servers(r.Context())
		if e != nil {
			fail(w, 500, "Could not load servers")
			return
		}
		reply(w, 200, v)
	}))
	m.HandleFunc("PATCH /api/servers/{id}", a.auth("operator", a.editServer))
	m.HandleFunc("DELETE /api/servers/{id}", a.auth("admin", a.deleteServer))
	m.HandleFunc("POST /api/servers/{id}/revoke", a.auth("admin", a.revokeServer))
	m.HandleFunc("GET /api/servers/{id}/history", a.auth("viewer", a.history))
	m.HandleFunc("GET /api/servers/{id}/forecast", a.auth("viewer", a.forecast))
	m.HandleFunc("GET /api/servers/{id}/disks", a.auth("viewer", a.diskHistory))
	m.HandleFunc("GET /api/servers/{id}/checks", a.auth("viewer", a.checkHistory))
	m.HandleFunc("POST /api/enrollment", a.auth("operator", a.createEnrollment))
	m.HandleFunc("POST /api/agent/enroll", a.enroll)
	m.HandleFunc("POST /api/agent/ingest", a.ingest)
	m.HandleFunc("GET /api/users", a.auth("admin", a.users))
	m.HandleFunc("POST /api/invites", a.auth("admin", a.invite))
	m.HandleFunc("PATCH /api/users/{id}", a.auth("admin", a.editUser))
	m.HandleFunc("GET /api/audit", a.auth("admin", a.audit))
	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, 404, "Endpoint not found") })
	m.Handle("/", a.UI)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if e := recover(); e != nil {
				slog.Error("request panic", "error", e)
				fail(w, 500, "Internal server error")
			}
		}()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; font-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		if r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" {
			origin := r.Header.Get("Origin")
			if origin != "" {
				allowed := a.PublicURL
				if allowed == "" {
					scheme := "http"
					if r.TLS != nil {
						scheme = "https"
					}
					allowed = scheme + "://" + r.Host
				}
				if origin != allowed {
					fail(w, 403, "Request origin is not permitted")
					return
				}
			}
		}
		m.ServeHTTP(w, r)
	})
}

func (a *App) createEnrollment(w http.ResponseWriter, r *http.Request, u model.User) {
	var in struct {
		Name string `json:"name"`
		Tags string `json:"tags"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 100 || len(in.Tags) > 500 {
		fail(w, 400, "Enter a server name (up to 100 characters)")
		return
	}
	t := token()
	_, e := a.Store.DB.ExecContext(r.Context(), "INSERT INTO enrollment VALUES(?,?,?,?)", hash(t), in.Name, in.Tags, time.Now().Add(15*time.Minute).Unix())
	if e != nil {
		fail(w, 500, "Could not create enrollment token")
		return
	}
	a.Store.Audit(u.Email, "enrollment created", in.Name)
	reply(w, 201, map[string]any{"token": t, "expiresIn": 900, "serverURL": a.PublicURL})
}

func (a *App) enroll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &in) {
		return
	}
	a.Store.Write.Lock()
	defer a.Store.Write.Unlock()
	tx, e := a.Store.DB.BeginTx(r.Context(), nil)
	if e != nil {
		fail(w, 500, "Enrollment failed")
		return
	}
	defer tx.Rollback()
	var name, tags string
	e = tx.QueryRowContext(r.Context(), "DELETE FROM enrollment WHERE token=? AND expires>? RETURNING name,tags", hash(in.Token), time.Now().Unix()).Scan(&name, &tags)
	if e != nil {
		fail(w, 401, "Enrollment token is invalid or expired")
		return
	}
	id, credential := token(), token()
	_, e = tx.ExecContext(r.Context(), "INSERT INTO servers(id,name,tags,credential,created) VALUES(?,?,?,?,?)", id, name, tags, hash(credential), time.Now().Unix())
	if e != nil {
		fail(w, 500, "Enrollment failed")
		return
	}
	if e = tx.Commit(); e != nil {
		fail(w, 500, "Enrollment failed")
		return
	}
	reply(w, 201, map[string]string{"id": id, "credential": credential})
}

func validSample(v model.Sample) bool {
	if v.ID == "" || len(v.ID) > 100 || len(v.Disks) > 128 || len(v.Interfaces) > 128 || len(v.Checks) > 100 || len(v.PerCore) > 2048 || len(v.Hostname) > 255 || len(v.Errors) > 100 {
		return false
	}
	if v.CPU != nil && (math.IsNaN(*v.CPU) || math.IsInf(*v.CPU, 0) || *v.CPU < 0 || *v.CPU > 100.01) {
		return false
	}
	if v.MemoryUsed > v.MemoryTotal || v.MemoryAvailable > v.MemoryTotal {
		return false
	}
	for _, n := range []float64{v.NetworkIn, v.NetworkOut, v.DiskRead, v.DiskWrite} {
		if n < 0 || math.IsNaN(n) || math.IsInf(n, 0) {
			return false
		}
	}
	for _, d := range v.Disks {
		if d.Used > d.Total || d.Free > d.Total || len(d.Mount) > 1024 {
			return false
		}
	}
	return true
}

func (a *App) ingest(w http.ResponseWriter, r *http.Request) {
	select {
	case a.ingestSlots <- struct{}{}:
		defer func() { <-a.ingestSlots }()
	default:
		w.Header().Set("Retry-After", "5")
		fail(w, 503, "Ingestion is busy; retry later")
		return
	}
	cred := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if cred == "" {
		fail(w, 401, "Agent credential required")
		return
	}
	var id string
	if e := a.Store.DB.QueryRowContext(r.Context(), "SELECT id FROM servers WHERE credential=? AND revoked=0", hash(cred)).Scan(&id); e != nil {
		fail(w, 401, "Agent credential invalid or revoked")
		return
	}
	var in struct {
		Samples []model.Sample `json:"samples"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Samples) < 1 || len(in.Samples) > 60 {
		fail(w, 400, "Send between 1 and 60 samples")
		return
	}
	for _, v := range in.Samples {
		if !validSample(v) {
			fail(w, 400, "Invalid metric sample")
			return
		}
	}
	if e := a.Store.Ingest(r.Context(), id, in.Samples); e != nil {
		slog.Error("ingestion failed", "error", e)
		fail(w, 503, "Metrics could not be stored; retry later")
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}

func (a *App) editServer(w http.ResponseWriter, r *http.Request, u model.User) {
	var in struct {
		Name string `json:"name"`
		Tags string `json:"tags"`
	}
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" || len(in.Name) > 100 || len(in.Tags) > 500 {
		fail(w, 400, "Invalid name or tags")
		return
	}
	res, e := a.Store.DB.ExecContext(r.Context(), "UPDATE servers SET name=?,tags=? WHERE id=?", strings.TrimSpace(in.Name), in.Tags, r.PathValue("id"))
	if !changed(w, res, e) {
		return
	}
	a.Store.Audit(u.Email, "server updated", r.PathValue("id"))
	reply(w, 200, map[string]bool{"ok": true})
}
func changed(w http.ResponseWriter, res sql.Result, e error) bool {
	if e != nil {
		fail(w, 500, "Could not save change")
		return false
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		fail(w, 404, "Record not found")
		return false
	}
	return true
}
func (a *App) revokeServer(w http.ResponseWriter, r *http.Request, u model.User) {
	res, e := a.Store.DB.ExecContext(r.Context(), "UPDATE servers SET revoked=1 WHERE id=?", r.PathValue("id"))
	if !changed(w, res, e) {
		return
	}
	a.Store.Audit(u.Email, "agent revoked", r.PathValue("id"))
	reply(w, 200, map[string]bool{"ok": true})
}
func (a *App) deleteServer(w http.ResponseWriter, r *http.Request, u model.User) {
	res, e := a.Store.DB.ExecContext(r.Context(), "DELETE FROM servers WHERE id=?", r.PathValue("id"))
	if !changed(w, res, e) {
		return
	}
	a.Store.Audit(u.Email, "server deleted", r.PathValue("id"))
	reply(w, 200, map[string]bool{"ok": true})
}

func timeRange(r *http.Request) (int64, int64, error) {
	to := time.Now().Unix()
	from := to - 86400
	var e error
	if v := r.URL.Query().Get("range"); v != "" {
		duration, err := strconv.ParseInt(v, 10, 64)
		if err != nil || duration < 60 || duration > 365*86400 {
			return 0, 0, errors.New("invalid range")
		}
		return to - duration, to, nil
	}
	if v := r.URL.Query().Get("from"); v != "" {
		from, e = strconv.ParseInt(v, 10, 64)
		if e != nil {
			return 0, 0, e
		}
	}
	if v := r.URL.Query().Get("to"); v != "" {
		to, e = strconv.ParseInt(v, 10, 64)
		if e != nil {
			return 0, 0, e
		}
	}
	if from < 0 || to <= from || to-from > 366*86400 {
		return 0, 0, errors.New("invalid range")
	}
	return from, to, nil
}
func (a *App) history(w http.ResponseWriter, r *http.Request, u model.User) {
	from, to, e := timeRange(r)
	if e != nil {
		fail(w, 400, "Invalid time range (maximum one year)")
		return
	}
	v, e := a.Store.History(r.Context(), r.PathValue("id"), from, to)
	if e != nil {
		fail(w, 500, "Could not load history")
		return
	}
	reply(w, 200, v)
}

func (a *App) users(w http.ResponseWriter, r *http.Request, u model.User) {
	rows, e := a.Store.DB.QueryContext(r.Context(), "SELECT id,email,name,role,totp<>'' FROM users ORDER BY name")
	if e != nil {
		fail(w, 500, "Could not load users")
		return
	}
	defer rows.Close()
	out := []model.User{}
	for rows.Next() {
		var v model.User
		if e = rows.Scan(&v.ID, &v.Email, &v.Name, &v.Role, &v.TOTPEnabled); e != nil {
			fail(w, 500, "Could not load users")
			return
		}
		out = append(out, v)
	}
	reply(w, 200, out)
}
func (a *App) invite(w http.ResponseWriter, r *http.Request, u model.User) {
	var in struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if !validEmail(in.Email) || !roleOK(in.Role) {
		fail(w, 400, "Invalid email or role")
		return
	}
	var exists int
	_ = a.Store.DB.QueryRowContext(r.Context(), "SELECT count(*) FROM users WHERE email=?", in.Email).Scan(&exists)
	if exists > 0 {
		fail(w, 409, "This account already exists")
		return
	}
	t := token()
	_, e := a.Store.DB.ExecContext(r.Context(), "INSERT INTO invites VALUES(?,?,?,?)", hash(t), in.Email, in.Role, time.Now().Add(48*time.Hour).Unix())
	if e != nil {
		fail(w, 500, "Could not create invitation")
		return
	}
	a.Store.Audit(u.Email, "invitation created", in.Email)
	reply(w, 201, map[string]string{"url": a.PublicURL + "/accept-invite?token=" + url.QueryEscape(t)})
}
func (a *App) editUser(w http.ResponseWriter, r *http.Request, u model.User) {
	var in struct {
		Role          string `json:"role"`
		ResetPassword string `json:"resetPassword"`
		ResetTOTP     bool   `json:"resetTotp"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !roleOK(in.Role) {
		fail(w, 400, "Invalid role")
		return
	}
	id := r.PathValue("id")
	if id == u.ID && (in.Role != "admin" || in.ResetTOTP) {
		fail(w, 400, "Use your account security settings; you cannot demote yourself")
		return
	}
	var password string
	var e error
	if in.ResetPassword != "" {
		password, e = passwordHash(in.ResetPassword)
		if e != nil {
			fail(w, 400, e.Error())
			return
		}
	}
	res, e := a.Store.DB.ExecContext(r.Context(), `UPDATE users SET role=?,password=CASE WHEN ?='' THEN password ELSE ? END,totp=CASE WHEN ? THEN '' ELSE totp END,totp_pending=CASE WHEN ? THEN '' ELSE totp_pending END WHERE id=?`, in.Role, password, password, in.ResetTOTP, in.ResetTOTP, id)
	if !changed(w, res, e) {
		return
	}
	_, _ = a.Store.DB.ExecContext(r.Context(), "DELETE FROM sessions WHERE user_id=?", id)
	a.Store.Audit(u.Email, "account updated", id)
	reply(w, 200, map[string]bool{"ok": true})
}
func (a *App) audit(w http.ResponseWriter, r *http.Request, u model.User) {
	rows, e := a.Store.DB.QueryContext(r.Context(), "SELECT time,actor,action,target FROM audit ORDER BY id DESC LIMIT 100")
	if e != nil {
		fail(w, 500, "Could not load activity")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var t int64
		var actor, action, target string
		if rows.Scan(&t, &actor, &action, &target) == nil {
			out = append(out, map[string]any{"time": t, "actor": actor, "action": action, "target": target})
		}
	}
	reply(w, 200, out)
}
