//go:build !darwin && !linux

package scraper

import (
	"os"
	"os/exec"
)

// Blood 0.1.8 does not support its native HTTP service on Windows.
func configureBloodProcess(*exec.Cmd) bool { return false }

func stopBloodProcess(process *os.Process, _ <-chan struct{}) error { return process.Kill() }
