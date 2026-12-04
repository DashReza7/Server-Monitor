//go:build !windows

package daemon

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

func Run(name string, run func(context.Context) error) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return run(ctx)
}
