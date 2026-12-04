//go:build linux

package agent

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

func serviceStatus(ctx context.Context, name string) (string, error) {
	if name == "" || strings.HasPrefix(name, "-") {
		return "", fmt.Errorf("invalid service name")
	}
	out, e := exec.CommandContext(ctx, "systemctl", "show", "--property=ActiveState", "--value", "--", name).Output()
	if e != nil {
		return "", fmt.Errorf("cannot query systemd service")
	}
	return strings.TrimSpace(string(out)), nil
}
