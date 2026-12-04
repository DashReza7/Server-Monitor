//go:build !linux && !windows

package agent

import (
	"context"
	"errors"
)

func serviceStatus(context.Context, string) (string, error) {
	return "", errors.New("service monitoring is supported on Windows and Linux")
}
