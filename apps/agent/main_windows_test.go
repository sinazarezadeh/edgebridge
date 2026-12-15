//go:build windows

package main

import "testing"

func TestWindowsServiceName(t *testing.T) {
	t.Setenv("EDGE_WINDOWS_SERVICE_NAME", "EdgeBridgeSmoke")
	if got := windowsServiceName(); got != "EdgeBridgeSmoke" {
		t.Fatalf("service name = %q", got)
	}
	t.Setenv("EDGE_WINDOWS_SERVICE_NAME", "")
	if got := windowsServiceName(); got != "EdgeBridgeAgent" {
		t.Fatalf("default service name = %q", got)
	}
}
