//go:build !windows

package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// spawnDetachedServer spawns a detached background daemon process on Unix/Linux/macOS.
func spawnDetachedServer(execPath string, port int, workDir string, logPath string) (int, error) {
	childArgs := []string{"manual", "--port", strconv.Itoa(port), "--no-open"}
	cmd := exec.Command(execPath, childArgs...)
	cmd.Dir = workDir

	var logFile *os.File
	var devNullIn *os.File
	defer func() {
		if logFile != nil {
			_ = logFile.Close()
		}
		if devNullIn != nil {
			_ = devNullIn.Close()
		}
	}()

	if logPath != "" {
		if lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644); err == nil {
			logFile = lf
			cmd.Stdout = logFile
			cmd.Stderr = logFile
		}
	}
	if dn, err := os.OpenFile(os.DevNull, os.O_RDONLY, 0); err == nil {
		devNullIn = dn
		cmd.Stdin = devNullIn
	}

	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}

	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("failed to start detached process: %w", err)
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}

func isLoopieManualProcess(pid int, port int) bool {
	if pid <= 0 {
		return false
	}
	if err := syscall.Kill(pid, 0); err != nil {
		return false
	}
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil {
		cmdLine := strings.ToLower(strings.ReplaceAll(string(data), "\x00", " "))
		return strings.Contains(cmdLine, "manual") && (strings.Contains(cmdLine, "loopie") || (port > 0 && isManualRunning(port)))
	}
	if out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "command=").Output(); err == nil {
		cmdLine := strings.ToLower(string(out))
		return strings.Contains(cmdLine, "manual") && (strings.Contains(cmdLine, "loopie") || (port > 0 && isManualRunning(port)))
	}
	return port > 0 && isManualRunning(port)
}

func stopProcessByPID(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid PID %d", pid)
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	return nil
}
