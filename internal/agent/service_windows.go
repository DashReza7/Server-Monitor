//go:build windows

package agent

import (
	"context"
	"golang.org/x/sys/windows"
)

func serviceStatus(ctx context.Context, name string) (string, error) {
	m, e := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if e != nil {
		return "", e
	}
	defer windows.CloseServiceHandle(m)
	serviceName, e := windows.UTF16PtrFromString(name)
	if e != nil {
		return "", e
	}
	s, e := windows.OpenService(m, serviceName, windows.SERVICE_QUERY_STATUS)
	if e != nil {
		return "", e
	}
	defer windows.CloseServiceHandle(s)
	var v windows.SERVICE_STATUS
	e = windows.QueryServiceStatus(s, &v)
	if e != nil {
		return "", e
	}
	if v.CurrentState == windows.SERVICE_RUNNING {
		return "active", nil
	}
	if v.CurrentState == windows.SERVICE_STOPPED {
		return "inactive", nil
	}
	return "transitioning", nil
}
