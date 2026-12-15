package main

import (
	"runtime"
	"testing"
	"time"
)

func TestProcessSupervisorStartsStopsAndReaps(t *testing.T) {
	s := newProcessSupervisor()
	key := "recovery-test"
	var binary string
	var args []string
	if runtime.GOOS == "windows" {
		binary, args = "cmd.exe", []string{"/c", "ping", "-t", "127.0.0.1"}
	} else {
		binary, args = "sleep", []string{"60"}
	}
	if err := s.Start(key, binary, args...); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(key, binary, args...); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		_, running := s.processes[key]
		s.mu.Unlock()
		if running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := s.Stop(key); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		_, running := s.processes[key]
		s.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("managed process was not reaped")
}
