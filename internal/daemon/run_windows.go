//go:build windows

package daemon

import (
	"context"
	"golang.org/x/sys/windows/svc"
	"os"
	"os/signal"
)

type handler struct{ run func(context.Context) error }

func (h handler) Execute(args []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	status <- svc.Status{State: svc.StartPending}
	done := make(chan error, 1)
	go func() { done <- h.run(ctx) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case e := <-done:
			if e != nil {
				return true, 1
			}
			return false, 0
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				e := <-done
				if e != nil {
					return true, 1
				}
				return false, 0
			}
		}
	}
}
func Run(name string, run func(context.Context) error) error {
	isService, e := svc.IsWindowsService()
	if e != nil {
		return e
	}
	if isService {
		return svc.Run(name, handler{run})
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	return run(ctx)
}
