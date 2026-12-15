//go:build windows

package main

import (
	"log"
	"os"

	"golang.org/x/sys/windows/svc"
)

type edgeBridgeService struct{}

func windowsServiceName() string {
	if name := os.Getenv("EDGE_WINDOWS_SERVICE_NAME"); name != "" {
		return name
	}
	return "EdgeBridgeAgent"
}

func (edgeBridgeService) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	go runAgent()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for request := range requests {
		switch request.Cmd {
		case svc.Interrogate:
			status <- request.CurrentStatus
		case svc.Stop, svc.Shutdown:
			status <- svc.Status{State: svc.StopPending}
			return false, 0
		}
	}
	return false, 0
}

func main() {
	if isWindowsService, err := svc.IsWindowsService(); err == nil && isWindowsService {
		if err := svc.Run(windowsServiceName(), edgeBridgeService{}); err != nil {
			log.Fatal(err)
		}
		return
	}
	if os.Getenv("EDGE_CLIENT_PLATFORM") == "" {
		os.Setenv("EDGE_CLIENT_PLATFORM", "windows")
	}
	runAgent()
}
