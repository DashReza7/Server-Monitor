package server

import (
	"math"
	"net/http"
	"time"

	"infmonitor/internal/model"
)

type diskPoint struct {
	Time  int64   `json:"time"`
	Total float64 `json:"total"`
	Used  float64 `json:"used"`
}
type Forecast struct {
	Mount         string   `json:"mount"`
	Status        string   `json:"status"`
	Days          *float64 `json:"days"`
	GrowthPerDay  float64  `json:"growthPerDay"`
	Confidence    float64  `json:"confidence"`
	ObservedHours float64  `json:"observedHours"`
	Threshold     float64  `json:"threshold"`
}

type cachedForecast struct {
	expires time.Time
	data    []Forecast
}

func predict(mount string, p []diskPoint) Forecast {
	f := Forecast{Mount: mount, Status: "insufficient-data", Threshold: 90}
	if len(p) > 0 {
		last := p[len(p)-1]
		if last.Total > 0 && last.Used >= last.Total*.9 {
			zero := 0.0
			f.Days = &zero
			f.Status = "threshold-reached"
			return f
		}
	}
	if len(p) < 2 {
		return f
	}
	// A resize or a substantial cleanup starts a new observation window.
	start := 0
	for i := 1; i < len(p); i++ {
		if p[i].Total != p[i-1].Total || p[i].Used < p[i-1].Used-p[i].Total*0.05 {
			start = i
		}
	}
	p = p[start:]
	if len(p) < 2 {
		return f
	}
	f.ObservedHours = float64(p[len(p)-1].Time-p[0].Time) / 3600
	last := p[len(p)-1]
	if last.Total <= 0 {
		return f
	}
	if last.Used >= last.Total*.9 {
		d := 0.0
		f.Days = &d
		f.Status = "threshold-reached"
		return f
	}
	if len(p) < 24 || f.ObservedHours < 24 {
		return f
	}
	var sx, sy, sxx, sxy float64
	for _, v := range p {
		x := float64(v.Time-p[0].Time) / 86400
		sx += x
		sy += v.Used
		sxx += x * x
		sxy += x * v.Used
	}
	n := float64(len(p))
	den := n*sxx - sx*sx
	if den == 0 {
		return f
	}
	slope := (n*sxy - sx*sy) / den
	intercept := (sy - slope*sx) / n
	var residual, total float64
	for _, v := range p {
		x := float64(v.Time-p[0].Time) / 86400
		residual += math.Pow(v.Used-(intercept+slope*x), 2)
		total += math.Pow(v.Used-sy/n, 2)
	}
	if total > 0 {
		f.Confidence = math.Max(0, 1-residual/total)
	}
	f.GrowthPerDay = slope
	if slope <= last.Total*0.0001 {
		f.Status = "stable"
		return f
	}
	if f.Confidence < 0.5 {
		f.Status = "uncertain"
		return f
	}
	days := (last.Total*.9 - last.Used) / slope
	if days > 365 {
		f.Status = "beyond-one-year"
		return f
	}
	f.Days = &days
	f.Status = "growing"
	return f
}

func (a *App) forecast(w http.ResponseWriter, r *http.Request, u model.User) {
	id := r.PathValue("id")
	a.forecastMu.Lock()
	cached, ok := a.forecasts[id]
	a.forecastMu.Unlock()
	if ok && time.Now().Before(cached.expires) {
		reply(w, 200, cached.data)
		return
	}
	rows, e := a.Store.DB.QueryContext(r.Context(), `SELECT mount,time/3600*3600,AVG(total),AVG(used) FROM disk_samples WHERE server_id=? AND time>=? GROUP BY mount,time/3600 ORDER BY mount,time`, r.PathValue("id"), time.Now().Add(-7*24*time.Hour).Unix())
	if e != nil {
		fail(w, 500, "Could not calculate forecast")
		return
	}
	defer rows.Close()
	groups := map[string][]diskPoint{}
	order := []string{}
	for rows.Next() {
		var mount string
		var p diskPoint
		if e = rows.Scan(&mount, &p.Time, &p.Total, &p.Used); e != nil {
			fail(w, 500, "Could not calculate forecast")
			return
		}
		if _, ok := groups[mount]; !ok {
			order = append(order, mount)
		}
		groups[mount] = append(groups[mount], p)
	}
	out := []Forecast{}
	for _, mount := range order {
		out = append(out, predict(mount, groups[mount]))
	}
	if e = rows.Err(); e != nil {
		fail(w, 500, "Could not calculate forecast")
		return
	}
	a.forecastMu.Lock()
	if a.forecasts == nil {
		a.forecasts = map[string]cachedForecast{}
	}
	if len(a.forecasts) > 200 {
		clear(a.forecasts)
	}
	a.forecasts[id] = cachedForecast{expires: time.Now().Add(5 * time.Minute), data: out}
	a.forecastMu.Unlock()
	reply(w, 200, out)
}

func (a *App) checkHistory(w http.ResponseWriter, r *http.Request, u model.User) {
	from, to, e := timeRange(r)
	if e != nil || to-from > 7*86400 {
		fail(w, 400, "Check history is retained for seven days")
		return
	}
	bucket := (to - from + 599) / 600
	if bucket < 30 {
		bucket = 30
	}
	rows, e := a.Store.DB.QueryContext(r.Context(), `SELECT time/?*?,AVG(latency),SUM(CASE WHEN status='healthy' THEN 1.0 ELSE 0 END)/COUNT(*),COUNT(*) FROM check_samples WHERE server_id=? AND name=? AND time>=? AND time<=? GROUP BY time/? ORDER BY time/?`, bucket, bucket, r.PathValue("id"), r.URL.Query().Get("name"), from, to, bucket, bucket)
	if e != nil {
		fail(w, 500, "Could not load check history")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var at int64
		var latency, success float64
		var count int
		if e = rows.Scan(&at, &latency, &success, &count); e != nil {
			fail(w, 500, "Could not load check history")
			return
		}
		out = append(out, map[string]any{"time": at, "latency": latency, "success": success, "count": count})
	}
	reply(w, 200, out)
}

func (a *App) diskHistory(w http.ResponseWriter, r *http.Request, u model.User) {
	from, to, e := timeRange(r)
	if e != nil || to-from > 7*86400 {
		fail(w, 400, "Disk history is available for the last seven days")
		return
	}
	mount := r.URL.Query().Get("mount")
	bucket := (to - from + 599) / 600
	if bucket < 30 {
		bucket = 30
	}
	rows, e := a.Store.DB.QueryContext(r.Context(), `SELECT time/?*?,AVG(total),AVG(used) FROM disk_samples WHERE server_id=? AND mount=? AND time>=? AND time<=? GROUP BY time/? ORDER BY time/?`, bucket, bucket, r.PathValue("id"), mount, from, to, bucket, bucket)
	if e != nil {
		fail(w, 500, "Could not load disk history")
		return
	}
	defer rows.Close()
	out := []diskPoint{}
	for rows.Next() {
		var p diskPoint
		if e = rows.Scan(&p.Time, &p.Total, &p.Used); e != nil {
			fail(w, 500, "Could not load disk history")
			return
		}
		out = append(out, p)
	}
	reply(w, 200, out)
}
