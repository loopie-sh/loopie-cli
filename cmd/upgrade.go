package cmd

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/api"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/exitcode"
	"github.com/loopie/cli/pkg/output"
	"github.com/spf13/cobra"
)

var (
	upgradeCheck    bool
	upgradeRollback bool
)

const defaultUpgradeReleaseAPI = "https://api.github.com/repos/loopie-sh/loopie-cli/releases/latest"

type semVer struct {
	major int
	minor int
	patch int
	pre   string
}

func parseSemVer(raw string) (semVer, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	pre := ""
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return semVer{}, fmt.Errorf("invalid semantic version %q", raw)
	}
	maj, err := strconv.Atoi(parts[0])
	if err != nil || maj < 0 {
		return semVer{}, fmt.Errorf("invalid major version in %q", raw)
	}
	min, err := strconv.Atoi(parts[1])
	if err != nil || min < 0 {
		return semVer{}, fmt.Errorf("invalid minor version in %q", raw)
	}
	pat, err := strconv.Atoi(parts[2])
	if err != nil || pat < 0 {
		return semVer{}, fmt.Errorf("invalid patch version in %q", raw)
	}
	return semVer{major: maj, minor: min, patch: pat, pre: pre}, nil
}

func compareSemVer(a, b semVer) int {
	if a.major != b.major {
		if a.major < b.major {
			return -1
		}
		return 1
	}
	if a.minor != b.minor {
		if a.minor < b.minor {
			return -1
		}
		return 1
	}
	if a.patch != b.patch {
		if a.patch < b.patch {
			return -1
		}
		return 1
	}
	if a.pre == b.pre {
		return 0
	}
	if a.pre == "" {
		return 1
	}
	if b.pre == "" {
		return -1
	}
	if a.pre < b.pre {
		return -1
	}
	return 1
}

func platformAssetName(goos, goarch string) (string, error) {
	switch goos {
	case "windows":
		switch goarch {
		case "amd64":
			return "loopie-windows-amd64.exe", nil
		case "arm64":
			return "loopie-windows-arm64.exe", nil
		}
	case "darwin":
		switch goarch {
		case "amd64":
			return "loopie-darwin-amd64", nil
		case "arm64":
			return "loopie-darwin-arm64", nil
		}
	case "linux":
		switch goarch {
		case "amd64":
			return "loopie-linux-amd64", nil
		case "arm64":
			return "loopie-linux-arm64", nil
		}
	}
	return "", exitcode.NewInvalidArgs(fmt.Sprintf("Unsupported platform %s/%s for self-upgrade.", goos, goarch))
}

type githubReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type githubRelease struct {
	TagName string               `json:"tag_name"`
	Name    string               `json:"name"`
	HTMLURL string               `json:"html_url"`
	Assets  []githubReleaseAsset `json:"assets"`
}

type upgradeBackupMeta struct {
	PreviousVersion string `json:"previous_version"`
	TargetVersion   string `json:"target_version"`
	BackupPath      string `json:"backup_path"`
	BackupSHA256    string `json:"backup_sha256"`
	ExecutablePath  string `json:"executable_path"`
	CreatedAt       string `json:"created_at"`
}

type upgradeOptions struct {
	releaseAPIURL  string
	downloadBase   string
	httpClient     *http.Client
	execPath       string
	currentVersion string
	goos           string
	goarch         string
	verifyBinaryFn func(binPath string) error
	syncSkillsFn   func(binPath string) error
}

func defaultUpgradeOptions() upgradeOptions {
	apiURL := strings.TrimSpace(os.Getenv("LOOPIE_UPGRADE_API_URL"))
	if apiURL == "" {
		apiURL = defaultUpgradeReleaseAPI
	}
	dlBase := strings.TrimSpace(os.Getenv("LOOPIE_UPGRADE_DOWNLOAD_BASEURL"))
	client := &http.Client{
		Timeout: 60 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			for _, prev := range via {
				if prev.URL != nil && strings.EqualFold(prev.URL.Scheme, "https") {
					return api.ValidateBaseURL(req.URL.String(), false)
				}
			}
			return api.ValidateBaseURL(req.URL.String(), false)
		},
	}
	return upgradeOptions{
		releaseAPIURL:  apiURL,
		downloadBase:   dlBase,
		httpClient:     client,
		currentVersion: config.Version,
		goos:           runtime.GOOS,
		goarch:         runtime.GOARCH,
		verifyBinaryFn: verifyUpgradedBinary,
		syncSkillsFn:   syncSkillsWithBinary,
	}
}

func resolveCurrentExecutable(override string) (string, error) {
	if strings.TrimSpace(override) != "" {
		return filepath.Clean(override), nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to resolve current executable path: %v", err))
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Clean(exe), nil
}

func fetchLatestRelease(opts upgradeOptions) (*githubRelease, error) {
	if err := api.ValidateBaseURL(opts.releaseAPIURL, false); err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodGet, opts.releaseAPIURL, nil)
	if err != nil {
		return nil, exitcode.NewInvalidArgs(fmt.Sprintf("Invalid release API URL: %v", err))
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "loopie-cli/"+opts.currentVersion)

	resp, err := opts.httpClient.Do(req)
	if err != nil {
		return nil, exitcode.NewNetworkError(fmt.Sprintf("Failed to check latest release: %v", err))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, exitcode.NewNetworkError(fmt.Sprintf("Failed to read release metadata: %v", err))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, exitcode.NewNetworkError(fmt.Sprintf("Release API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body))))
	}

	var rel githubRelease
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, exitcode.NewNetworkError(fmt.Sprintf("Failed to parse release metadata: %v", err))
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return nil, exitcode.NewNetworkError("Release metadata missing tag_name.")
	}
	return &rel, nil
}

func downloadToFile(client *http.Client, targetURL, destPath string, maxBytes int64) (string, error) {
	if err := api.ValidateBaseURL(targetURL, false); err != nil {
		return "", err
	}
	req, err := http.NewRequest(http.MethodGet, targetURL, nil)
	if err != nil {
		return "", exitcode.NewInvalidArgs(fmt.Sprintf("Invalid download URL %q: %v", targetURL, err))
	}
	req.Header.Set("User-Agent", "loopie-cli/"+config.Version)

	resp, err := client.Do(req)
	if err != nil {
		return "", exitcode.NewNetworkError(fmt.Sprintf("Failed to download %s: %v", targetURL, err))
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", exitcode.NewNetworkError(fmt.Sprintf("Download failed for %s with HTTP %d", targetURL, resp.StatusCode))
	}

	f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return "", exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to create temporary file %s: %v", destPath, err))
	}
	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, maxBytes+1)
	n, copyErr := io.Copy(io.MultiWriter(f, hasher), limited)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(destPath)
		return "", exitcode.NewNetworkError(fmt.Sprintf("Failed while downloading %s: %v", targetURL, copyErr))
	}
	if closeErr != nil {
		_ = os.Remove(destPath)
		return "", exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to write temporary file %s: %v", destPath, closeErr))
	}
	if n > maxBytes {
		_ = os.Remove(destPath)
		return "", exitcode.NewNetworkError(fmt.Sprintf("Downloaded file %s exceeded size limit (%d bytes)", targetURL, maxBytes))
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func parseChecksumsFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	out := make(map[string]string)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(strings.TrimSpace(fields[0]))
		name := strings.TrimPrefix(strings.TrimSpace(fields[len(fields)-1]), "*")
		name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
		if len(sum) == 64 && name != "" {
			out[name] = sum
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func computeFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyFileWithMode(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return os.Chmod(dst, mode)
}

func getUpgradeBackupDir() string {
	return filepath.Join(config.GetGlobalConfigDir(), "backups")
}

func getUpgradeBackupMetaPath() string {
	return filepath.Join(getUpgradeBackupDir(), "latest.json")
}

func backupCurrentExecutable(execPath, currentVer, targetVer string) (*upgradeBackupMeta, error) {
	backupDir := getUpgradeBackupDir()
	if err := os.MkdirAll(backupDir, 0700); err != nil {
		return nil, exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to create backup directory %s: %v", backupDir, err))
	}

	ext := ""
	if strings.EqualFold(filepath.Ext(execPath), ".exe") {
		ext = ".exe"
	}
	cleanVer := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(currentVer), "v"), "V")
	if cleanVer == "" {
		cleanVer = "unknown"
	}
	backupName := fmt.Sprintf("loopie-%s%s", cleanVer, ext)
	backupPath := filepath.Join(backupDir, backupName)

	if err := copyFileWithMode(execPath, backupPath, 0755); err != nil {
		return nil, exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to back up current binary: %v", err))
	}
	sum, err := computeFileSHA256(backupPath)
	if err != nil {
		return nil, exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to hash backup binary: %v", err))
	}

	meta := &upgradeBackupMeta{
		PreviousVersion: "v" + cleanVer,
		TargetVersion:   targetVer,
		BackupPath:      backupPath,
		BackupSHA256:    sum,
		ExecutablePath:  execPath,
		CreatedAt:       time.Now().UTC().Format(time.RFC3339),
	}
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(getUpgradeBackupMetaPath(), raw, 0600); err != nil {
		return nil, exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to persist backup metadata: %v", err))
	}
	return meta, nil
}

func atomicReplaceBinary(srcBinary, targetExecPath, goos string) error {
	targetDir := filepath.Dir(targetExecPath)
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to prepare target directory %s: %v", targetDir, err))
	}

	// Best-effort cleanup of stale .old binary from prior Windows upgrade
	oldPath := targetExecPath + ".old"
	_ = os.Remove(oldPath)

	stagedFile, err := os.CreateTemp(targetDir, ".loopie-upgrade-*.tmp")
	if err != nil {
		return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to stage new binary in %s: %v", targetDir, err))
	}
	stagedPath := stagedFile.Name()
	_ = stagedFile.Close()
	cleanupStaged := true
	defer func() {
		if cleanupStaged {
			_ = os.Remove(stagedPath)
		}
	}()

	if err := copyFileWithMode(srcBinary, stagedPath, 0755); err != nil {
		return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to copy new binary to staging path: %v", err))
	}

	if goos == "windows" {
		if _, statErr := os.Stat(targetExecPath); statErr == nil {
			if err := os.Rename(targetExecPath, oldPath); err != nil {
				return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to move running Windows executable aside: %v", err))
			}
		}
		if err := os.Rename(stagedPath, targetExecPath); err != nil {
			_ = os.Rename(oldPath, targetExecPath)
			return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to place new Windows executable: %v", err))
		}
		cleanupStaged = false
		// Attempt immediate cleanup; if current process still holds .old handle, next run cleans it up.
		_ = os.Remove(oldPath)
		return nil
	}

	if err := os.Chmod(stagedPath, 0755); err != nil {
		return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to set executable permissions: %v", err))
	}
	if err := os.Rename(stagedPath, targetExecPath); err != nil {
		return exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to replace binary atomically: %v", err))
	}
	cleanupStaged = false
	return nil
}

func verifyUpgradedBinary(binPath string) error {
	c := exec.Command(binPath, "version", "--json")
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("self-check '%s version --json' failed: %w (%s)", binPath, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func syncSkillsWithBinary(binPath string) error {
	c := exec.Command(binPath, "skill", "install", "--global", "--force")
	out, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("skill sync failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func findReleaseAssetURL(rel *githubRelease, assetName, downloadBase string) string {
	for _, a := range rel.Assets {
		if a.Name == assetName && strings.TrimSpace(a.BrowserDownloadURL) != "" {
			return a.BrowserDownloadURL
		}
	}
	if downloadBase != "" {
		return strings.TrimRight(downloadBase, "/") + "/" + assetName
	}
	return ""
}

func runUpgrade(opts upgradeOptions, checkOnly, doRollback bool) (map[string]interface{}, error) {
	execPath, err := resolveCurrentExecutable(opts.execPath)
	if err != nil {
		return nil, err
	}

	if doRollback {
		return runUpgradeRollback(opts, execPath)
	}

	curVer, err := parseSemVer(opts.currentVersion)
	if err != nil {
		return nil, exitcode.NewInvalidArgs(fmt.Sprintf("Invalid current CLI version %q: %v", opts.currentVersion, err))
	}

	assetName, err := platformAssetName(opts.goos, opts.goarch)
	if err != nil {
		return nil, err
	}

	rel, err := fetchLatestRelease(opts)
	if err != nil {
		return nil, err
	}
	latestVer, err := parseSemVer(rel.TagName)
	if err != nil {
		return nil, exitcode.NewNetworkError(fmt.Sprintf("Latest release tag %q is not a valid semantic version: %v", rel.TagName, err))
	}

	cmp := compareSemVer(curVer, latestVer)
	updateAvailable := cmp < 0
	currentLabel := "v" + strings.TrimPrefix(strings.TrimPrefix(opts.currentVersion, "v"), "V")
	latestLabel := "v" + fmt.Sprintf("%d.%d.%d", latestVer.major, latestVer.minor, latestVer.patch)
	if latestVer.pre != "" {
		latestLabel += "-" + latestVer.pre
	}

	if checkOnly {
		return map[string]interface{}{
			"ok":               true,
			"action":           "check",
			"current_version":  currentLabel,
			"latest_version":   latestLabel,
			"update_available": updateAvailable,
			"asset":            assetName,
			"release_url":      rel.HTMLURL,
		}, nil
	}

	if !updateAvailable {
		return map[string]interface{}{
			"ok":               true,
			"action":           "upgrade",
			"upgraded":         false,
			"update_available": false,
			"current_version":  currentLabel,
			"latest_version":   latestLabel,
			"message":          fmt.Sprintf("Loopie CLI is already up to date (%s).", currentLabel),
		}, nil
	}

	binaryURL := findReleaseAssetURL(rel, assetName, opts.downloadBase)
	if binaryURL == "" {
		return nil, exitcode.NewNetworkError(fmt.Sprintf("Release %s does not contain asset %q.", latestLabel, assetName))
	}
	checksumsURL := findReleaseAssetURL(rel, "checksums.txt", opts.downloadBase)
	if checksumsURL == "" {
		return nil, exitcode.NewWithRemedy(
			"cli",
			"CHECKSUM_MISSING",
			fmt.Sprintf("Release %s does not publish checksums.txt; refusing unverified upgrade.", latestLabel),
			"Ensure checksums.txt is attached to the GitHub Release before upgrading.",
			exitcode.ExitInstallFailed,
			rel.HTMLURL,
		)
	}

	tmpDir, err := os.MkdirTemp("", "loopie-upgrade-*")
	if err != nil {
		return nil, exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to create temporary upgrade directory: %v", err))
	}
	defer os.RemoveAll(tmpDir)

	checksumsPath := filepath.Join(tmpDir, "checksums.txt")
	if _, err := downloadToFile(opts.httpClient, checksumsURL, checksumsPath, 2*1024*1024); err != nil {
		return nil, err
	}
	checksums, err := parseChecksumsFile(checksumsPath)
	if err != nil {
		return nil, exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to parse checksums.txt: %v", err))
	}
	expectedHash, ok := checksums[assetName]
	if !ok || expectedHash == "" {
		return nil, exitcode.NewWithRemedy(
			"cli",
			"CHECKSUM_MISSING",
			fmt.Sprintf("checksums.txt does not include an entry for %q; refusing unverified upgrade.", assetName),
			"Verify the release checksums.txt contains SHA-256 digests for all 6 platform binaries.",
			exitcode.ExitInstallFailed,
			rel.HTMLURL,
		)
	}

	downloadedBinPath := filepath.Join(tmpDir, assetName)
	actualHash, err := downloadToFile(opts.httpClient, binaryURL, downloadedBinPath, 128*1024*1024)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(actualHash, expectedHash) {
		_ = os.Remove(downloadedBinPath)
		return nil, exitcode.NewWithRemedy(
			"cli",
			"CHECKSUM_MISMATCH",
			fmt.Sprintf("SHA-256 verification failed for %s: expected %s, got %s.", assetName, expectedHash, actualHash),
			"Re-run 'loopie upgrade' or download directly from the verified GitHub Release.",
			exitcode.ExitInstallFailed,
			rel.HTMLURL,
		)
	}

	backupMeta, err := backupCurrentExecutable(execPath, opts.currentVersion, latestLabel)
	if err != nil {
		return nil, err
	}

	if err := atomicReplaceBinary(downloadedBinPath, execPath, opts.goos); err != nil {
		return nil, err
	}

	if opts.verifyBinaryFn != nil {
		if err := opts.verifyBinaryFn(execPath); err != nil {
			// Self-heal by restoring backup immediately
			_ = atomicReplaceBinary(backupMeta.BackupPath, execPath, opts.goos)
			return nil, exitcode.NewEnvUnavailable(fmt.Sprintf("Upgraded binary failed post-install verification (rolled back): %v", err))
		}
	}

	skillSynced := false
	if opts.syncSkillsFn != nil {
		if err := opts.syncSkillsFn(execPath); err == nil {
			skillSynced = true
		}
	}

	return map[string]interface{}{
		"ok":               true,
		"action":           "upgrade",
		"upgraded":         true,
		"update_available": true,
		"previous_version": currentLabel,
		"new_version":      latestLabel,
		"sha256":           actualHash,
		"executable_path":  execPath,
		"backup_path":      backupMeta.BackupPath,
		"skill_synced":     skillSynced,
	}, nil
}

func runUpgradeRollback(opts upgradeOptions, execPath string) (map[string]interface{}, error) {
	metaPath := getUpgradeBackupMetaPath()
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, exitcode.NewWithRemedy(
				"cli",
				"NO_BACKUP_AVAILABLE",
				"No previous CLI backup found to roll back to.",
				"Run 'loopie upgrade' at least once before rolling back, or reinstall a specific release.",
				exitcode.ExitEnvUnavailable,
				"https://github.com/loopie-sh/loopie-cli/releases",
			)
		}
		return nil, exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to read backup metadata %s: %v", metaPath, err))
	}

	var meta upgradeBackupMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, exitcode.NewEnvUnavailable(fmt.Sprintf("Corrupted backup metadata %s: %v", metaPath, err))
	}
	if strings.TrimSpace(meta.BackupPath) == "" {
		return nil, exitcode.NewEnvUnavailable("Backup metadata does not contain backup_path.")
	}
	if _, err := os.Stat(meta.BackupPath); err != nil {
		return nil, exitcode.NewWithRemedy(
			"cli",
			"BACKUP_MISSING",
			fmt.Sprintf("Backup binary %s is missing: %v", meta.BackupPath, err),
			"Reinstall the desired version using the official installer.",
			exitcode.ExitEnvUnavailable,
			"https://github.com/loopie-sh/loopie-cli/releases",
		)
	}

	if meta.BackupSHA256 != "" {
		actualHash, err := computeFileSHA256(meta.BackupPath)
		if err != nil {
			return nil, exitcode.NewEnvUnavailable(fmt.Sprintf("Failed to hash backup binary: %v", err))
		}
		if !strings.EqualFold(actualHash, meta.BackupSHA256) {
			return nil, exitcode.NewWithRemedy(
				"cli",
				"BACKUP_CORRUPTED",
				fmt.Sprintf("Backup binary %s failed SHA-256 verification (expected %s, got %s).", meta.BackupPath, meta.BackupSHA256, actualHash),
				"Refusing to restore a corrupted backup binary.",
				exitcode.ExitInstallFailed,
				"",
			)
		}
	}

	targetPath := execPath
	if strings.TrimSpace(meta.ExecutablePath) != "" {
		targetPath = meta.ExecutablePath
	}
	if err := atomicReplaceBinary(meta.BackupPath, targetPath, opts.goos); err != nil {
		return nil, err
	}

	if opts.verifyBinaryFn != nil {
		if err := opts.verifyBinaryFn(targetPath); err != nil {
			return nil, exitcode.NewEnvUnavailable(fmt.Sprintf("Restored binary failed verification: %v", err))
		}
	}

	if opts.syncSkillsFn != nil {
		_ = opts.syncSkillsFn(targetPath)
	}

	return map[string]interface{}{
		"ok":               true,
		"action":           "rollback",
		"rolled_back":      true,
		"restored_version": meta.PreviousVersion,
		"executable_path":  targetPath,
		"backup_path":      meta.BackupPath,
	}, nil
}

var upgradeCmd = &cobra.Command{
	Use:   "upgrade",
	Short: "Check for updates, self-upgrade with SHA-256 verification, or rollback",
	RunE: func(cmd *cobra.Command, args []string) error {
		if upgradeCheck && upgradeRollback {
			return exitcode.NewInvalidArgs("--check and --rollback cannot be used together.")
		}

		opts := defaultUpgradeOptions()
		res, err := runUpgrade(opts, upgradeCheck, upgradeRollback)
		if err != nil {
			return err
		}

		if output.IsJSONMode() {
			return output.PrintJSON(res)
		}

		switch res["action"] {
		case "check":
			output.PrintTextLine("Current version: %v", res["current_version"])
			output.PrintTextLine("Latest version : %v", res["latest_version"])
			if avail, _ := res["update_available"].(bool); avail {
				output.PrintTextLine("Update available! Run 'loopie upgrade' to install.")
			} else {
				output.PrintTextLine("You are already on the latest version.")
			}
		case "rollback":
			output.PrintTextLine("Rolled back successfully to %v (%v)", res["restored_version"], res["executable_path"])
		default:
			if upgraded, _ := res["upgraded"].(bool); upgraded {
				output.PrintTextLine("Upgraded Loopie CLI: %v -> %v (%v)", res["previous_version"], res["new_version"], res["executable_path"])
				output.PrintTextLine("Backup saved at: %v", res["backup_path"])
			} else {
				output.PrintTextLine("%v", res["message"])
			}
		}
		return nil
	},
}

func init() {
	upgradeCmd.Flags().BoolVar(&upgradeCheck, "check", false, "Check for updates without downloading or modifying files")
	upgradeCmd.Flags().BoolVar(&upgradeRollback, "rollback", false, "Rollback to the previously backed up CLI version")
	RootCmd.AddCommand(upgradeCmd)
}
