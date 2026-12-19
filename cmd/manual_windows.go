//go:build windows

package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// spawnDetachedServer spawns a detached background daemon process on Windows independent of the parent console/job object.
func spawnDetachedServer(execPath string, port int, workDir string, logPath string) (int, error) {
	childArgs := []string{"manual", "--port", strconv.Itoa(port), "--no-open"}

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
		}
	}
	if dn, err := os.OpenFile(os.DevNull, os.O_RDONLY, 0); err == nil {
		devNullIn = dn
	}

	// 1. Primary strategy: CREATE_BREAKAWAY_FROM_JOB + CREATE_NO_WINDOW + CREATE_NEW_PROCESS_GROUP.
	primaryCmd := exec.Command(execPath, childArgs...)
	primaryCmd.Dir = workDir
	if logFile != nil {
		primaryCmd.Stdout = logFile
		primaryCmd.Stderr = logFile
	}
	if devNullIn != nil {
		primaryCmd.Stdin = devNullIn
	}
	primaryCmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x08000000 | 0x00000200 | 0x01000000,
	}

	if err := primaryCmd.Start(); err == nil {
		pid := primaryCmd.Process.Pid
		_ = primaryCmd.Process.Release()
		return pid, nil
	}

	// 2. Secondary strategy: if the host Job Object forbids breakaway, spawn via WMI (Win32_Process.Create).
	cmdLine := fmt.Sprintf(`"%s" manual --port %d --no-open`, execPath, port)
	escapedCmdLine := strings.ReplaceAll(cmdLine, `'`, `''`)
	escapedDir := strings.ReplaceAll(workDir, `'`, `''`)

	psScript := fmt.Sprintf(`$res = Invoke-CimMethod -ClassName Win32_Process -MethodName Create -Arguments @{CommandLine = '%s'; CurrentDirectory = '%s'}; if ($res.ReturnValue -eq 0) { Write-Output $res.ProcessId } else { exit $res.ReturnValue }`,
		escapedCmdLine,
		escapedDir,
	)

	out, psErr := exec.Command("pwsh.exe", "-NoProfile", "-NonInteractive", "-Command", psScript).Output()
	if psErr == nil {
		pidStr := strings.TrimSpace(string(out))
		if pid, err := strconv.Atoi(pidStr); err == nil && pid > 0 {
			return pid, nil
		}
	}

	// 3. Fallback strategy: launch within the same Job Object.
	fallbackCmd := exec.Command(execPath, childArgs...)
	fallbackCmd.Dir = workDir
	if logFile != nil {
		fallbackCmd.Stdout = logFile
		fallbackCmd.Stderr = logFile
	}
	if devNullIn != nil {
		fallbackCmd.Stdin = devNullIn
	}
	fallbackCmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: 0x08000000 | 0x00000200,
	}
	if errRetry := fallbackCmd.Start(); errRetry != nil {
		return 0, fmt.Errorf("failed to start background manual process (all detach strategies exhausted): %w", errRetry)
	}
	pid := fallbackCmd.Process.Pid
	_ = fallbackCmd.Process.Release()
	return pid, nil
}

func isLoopieManualProcess(pid int, port int) bool {
	if pid <= 0 {
		return false
	}
	out, err := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "CSV", "/NH").Output()
	if err != nil {
		return false
	}
	line := strings.TrimSpace(string(out))
	if line == "" || strings.Contains(line, "No tasks are running") || !strings.Contains(line, fmt.Sprintf(`"%d"`, pid)) {
		return false
	}
	lower := strings.ToLower(line)
	if strings.Contains(lower, "loopie") {
		return true
	}
	// Fallback verification when binary name differs (e.g. test binary): check command line or Loopie manual port
	if port > 0 && isManualRunning(port) {
		psCmd := fmt.Sprintf(`(Get-CimInstance Win32_Process -Filter "ProcessId = %d").CommandLine`, pid)
		if cmdOut, cErr := exec.Command("pwsh.exe", "-NoProfile", "-NonInteractive", "-Command", psCmd).Output(); cErr == nil {
			if strings.Contains(strings.ToLower(string(cmdOut)), "manual") {
				return true
			}
		}
	}
	return false
}

func stopProcessByPID(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid PID %d", pid)
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := p.Kill(); err != nil {
		// If already exited, verify via tasklist
		out, tErr := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/FO", "CSV", "/NH").Output()
		if tErr == nil && !strings.Contains(string(out), fmt.Sprintf(`"%d"`, pid)) {
			return nil
		}
		return err
	}
	_, _ = p.Wait()
	time.Sleep(100 * time.Millisecond)
	return nil
}
