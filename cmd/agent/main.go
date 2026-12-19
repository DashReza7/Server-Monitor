package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"

	"infmonitor/internal/agent"
	"infmonitor/internal/daemon"
	"infmonitor/internal/logging"
)

func main() {
	debug.SetMemoryLimit(64 << 20)
	if len(os.Args) < 2 {
		fmt.Println("Usage: infmonitor-agent enroll --server https://monitor.example.com [--proxy socks5://127.0.0.1:1080] --config agent.json\n       infmonitor-agent run --config agent.json")
		return
	}
	f := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	config := f.String("config", "agent.json", "Agent configuration file")
	serverURL := f.String("server", "", "Central server HTTPS URL (enrollment only)")
	proxyURL := f.String("proxy", "", "Proxy for reaching the central server, e.g. socks5://127.0.0.1:1080 (enrollment only; saved as proxyURL in the configuration)")
	logPath := f.String("log-file", "", "Optional rotating log file")
	_ = f.Parse(os.Args[2:])
	if *logPath != "" {
		closeLog, err := logging.Setup(*logPath)
		if err != nil {
			slog.Error("cannot open log", "error", err)
			os.Exit(1)
		}
		defer closeLog()
	}
	abs, e := filepath.Abs(*config)
	if e != nil {
		slog.Error("invalid config path", "error", e)
		os.Exit(1)
	}
	switch os.Args[1] {
	case "enroll":
		e = agent.Enroll(context.Background(), abs, *serverURL, *proxyURL, os.Getenv("INFMONITOR_ENROLLMENT_TOKEN"))
		if e == nil {
			fmt.Println("Agent enrolled. Configuration:", abs)
		}
	case "run":
		var c agent.Config
		c, e = agent.Load(abs)
		if e == nil {
			e = daemon.Run("InfMonitorAgent", func(ctx context.Context) error { return agent.Run(ctx, c) })
		}
	default:
		e = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if e != nil {
		slog.Error("agent stopped", "error", e)
		os.Exit(1)
	}
}
