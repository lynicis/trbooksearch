//go:build darwin || linux

package scraper

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

func configureBloodProcess(cmd *exec.Cmd) bool {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return true
}

func stopBloodProcess(process *os.Process, exited <-chan struct{}) error {
	select {
	case <-exited:
		return nil
	default:
	}
	// The supervisor drains connections and reaps its workers on SIGTERM.
	_ = process.Signal(syscall.SIGTERM)
	timer := time.NewTimer(750 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-exited:
		return nil
	case <-timer.C:
	}
	// Do not leave page workers behind if the supervisor is stuck.
	if err := syscall.Kill(-process.Pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return errors.New("blood Browser işlem grubu durdurulamadı")
	}
	timer.Reset(time.Second)
	select {
	case <-exited:
		return nil
	case <-timer.C:
		return errors.New("blood Browser işlemi zamanında durmadı")
	}
}
