package main

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"
)

// processSupervisor starts configured binaries directly and never invokes a shell.
type managedProcess struct {
	cmd  *exec.Cmd
	done chan struct{}
}
type processSupervisor struct {
	mu        sync.Mutex
	processes map[string]*managedProcess
}

func newProcessSupervisor() *processSupervisor {
	return &processSupervisor{processes: map[string]*managedProcess{}}
}
func (s *processSupervisor) Start(key, binary string, args ...string) error {
	if binary == "" {
		return nil
	}
	if s == nil {
		return fmt.Errorf("process supervisor is nil")
	}
	s.mu.Lock()
	if old := s.processes[key]; old != nil && old.cmd.Process != nil {
		s.mu.Unlock()
		return nil
	}
	cmd := exec.Command(binary, args...)
	if err := cmd.Start(); err != nil {
		s.mu.Unlock()
		return err
	}
	mp := &managedProcess{cmd: cmd, done: make(chan struct{})}
	s.processes[key] = mp
	s.mu.Unlock()
	go func() {
		_ = cmd.Wait()
		close(mp.done)
		s.mu.Lock()
		if s.processes[key] == mp {
			delete(s.processes, key)
		}
		s.mu.Unlock()
	}()
	return nil
}
func (s *processSupervisor) Stop(key string) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	mp := s.processes[key]
	delete(s.processes, key)
	s.mu.Unlock()
	if mp == nil || mp.cmd.Process == nil {
		return nil
	}
	_ = mp.cmd.Process.Signal(os.Interrupt)
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-mp.done:
		return nil
	case <-timer.C:
		if err := mp.cmd.Process.Kill(); err != nil {
			return err
		}
		<-mp.done
		return nil
	}
}

func (s *processSupervisor) Run(binary string, args ...string) error {
	if binary == "" {
		return nil
	}
	cmd := exec.Command(binary, args...)
	return cmd.Run()
}
