//go:build windows

package agent

import (
	"context"
	"testing"
)

func TestWindowsServiceReadOnlyQuery(t *testing.T) {
	status, e := serviceStatus(context.Background(), "EventLog")
	if e != nil {
		t.Fatal(e)
	}
	if status != "active" {
		t.Fatalf("expected Windows Event Log to be running, got %s", status)
	}
}
