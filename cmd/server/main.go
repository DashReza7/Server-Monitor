package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"infmonitor/internal/daemon"
	"infmonitor/internal/logging"
	"infmonitor/internal/server"
	"infmonitor/internal/store"
	"infmonitor/internal/webui"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8080", "HTTP listen address (keep private behind Caddy)")
	data := flag.String("data", "data/infmonitor.db", "SQLite database path")
	public := flag.String("public-url", "http://localhost:8080", "Browser-facing origin, e.g. https://monitor.example.com")
	admin := flag.String("admin-email", "", "Initial administrator email; password from INFMONITOR_ADMIN_PASSWORD")
	backup := flag.String("backup", "", "Create a consistent database backup at a new path and exit")
	initOnly := flag.Bool("init-only", false, "Initialize the database and first administrator, then exit")
	logPath := flag.String("log-file", "", "Optional rotating log file (recommended for Windows services)")
	flag.Parse()
	if *logPath != "" {
		closeLog, err := logging.Setup(*logPath)
		if err != nil {
			slog.Error("cannot open log", "error", err)
			os.Exit(1)
		}
		defer closeLog()
	}
	debug.SetMemoryLimit(128 << 20)
	u, e := url.Parse(*public)
	if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.Path != "" || u.RawQuery != "" {
		slog.Error("public-url must be an http(s) origin without a path")
		os.Exit(1)
	}
	s, e := store.Open(*data)
	if e != nil {
		slog.Error("database open failed", "error", e)
		os.Exit(1)
	}
	defer s.DB.Close()
	if *backup != "" {
		abs, e := filepath.Abs(*backup)
		if e == nil {
			_, e = s.DB.Exec("VACUUM INTO ?", abs)
		}
		if e != nil {
			slog.Error("backup failed", "error", e)
			os.Exit(1)
		}
		fmt.Println("Backup created:", abs)
		return
	}
	a := server.New(s, *public, webui.Handler())
	if e = a.Bootstrap(*admin, os.Getenv("INFMONITOR_ADMIN_PASSWORD")); e != nil {
		slog.Error("setup required", "error", e)
		os.Exit(1)
	}
	os.Unsetenv("INFMONITOR_ADMIN_PASSWORD")
	if *initOnly {
		fmt.Println("Database initialized.")
		return
	}
	e = daemon.Run("InfMonitor", func(ctx context.Context) error {
		h := &http.Server{Addr: *listen, Handler: a.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
		errCh := make(chan error, 1)
		go func() {
			slog.Info("InfMonitor listening", "address", *listen, "publicURL", *public)
			errCh <- h.ListenAndServe()
		}()
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					c, cancel := context.WithTimeout(ctx, 20*time.Second)
					if e := s.Maintenance(c); e != nil {
						slog.Warn("maintenance failed", "error", e)
					}
					cancel()
				}
			}
		}()
		select {
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return h.Shutdown(shutdown)
		case e := <-errCh:
			return e
		}
	})
	if e != nil {
		slog.Error("server stopped", "error", e)
		os.Exit(1)
	}
}
