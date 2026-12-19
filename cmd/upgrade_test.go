package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildTestCLIBinary(t *testing.T, outPath, versionLabel string) []byte {
	t.Helper()
	srcDir := t.TempDir()
	src := fmt.Sprintf(`package main
import (
	"fmt"
	"os"
)
func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Printf("{\"ok\":true,\"version\":\"%s\"}\n", %q)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "skill" {
		fmt.Println("{\"ok\":true,\"synced\":true}")
		return
	}
	fmt.Println("ok")
}
`, versionLabel, versionLabel)
	mainGo := filepath.Join(srcDir, "main.go")
	if err := os.WriteFile(mainGo, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", outPath, mainGo)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to compile test binary %s: %v\n%s", outPath, err, string(out))
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func sha256HexBytes(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestUpgradeSemVerParsingAndComparison(t *testing.T) {
	v1, err := parseSemVer("v2.3.3")
	if err != nil {
		t.Fatal(err)
	}
	v2, err := parseSemVer("2.4.0")
	if err != nil {
		t.Fatal(err)
	}
	if compareSemVer(v1, v2) >= 0 {
		t.Fatalf("expected 2.3.3 < 2.4.0")
	}
	if compareSemVer(v1, v1) != 0 {
		t.Fatalf("expected v2.3.3 == v2.3.3")
	}
	pre, err := parseSemVer("v2.4.0-rc.1")
	if err != nil {
		t.Fatal(err)
	}
	if compareSemVer(pre, v2) >= 0 {
		t.Fatalf("expected 2.4.0-rc.1 < 2.4.0")
	}
	if _, err := parseSemVer("not-a-semver"); err == nil {
		t.Fatal("expected invalid semver to return error")
	}
}

func TestUpgradeCheckModeAndAlreadyUpToDate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	assetName, err := platformAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}

	var tagToServe = "v2.4.0"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(githubRelease{
			TagName: tagToServe,
			HTMLURL: "https://github.com/loopie-sh/loopie-cli/releases/tag/" + tagToServe,
			Assets: []githubReleaseAsset{
				{Name: assetName, BrowserDownloadURL: "http://127.0.0.1/unused"},
			},
		})
	}))
	defer srv.Close()

	execDir := t.TempDir()
	execPath := filepath.Join(execDir, "loopie")
	if runtime.GOOS == "windows" {
		execPath += ".exe"
	}
	if err := os.WriteFile(execPath, []byte("original-binary"), 0755); err != nil {
		t.Fatal(err)
	}

	opts := defaultUpgradeOptions()
	opts.releaseAPIURL = srv.URL + "/releases/latest"
	opts.execPath = execPath
	opts.currentVersion = "2.3.3"

	// 1. Check when update available
	res, err := runUpgrade(opts, true, false)
	if err != nil {
		t.Fatalf("upgrade --check failed: %v", err)
	}
	if res["update_available"] != true || res["latest_version"] != "v2.4.0" || res["current_version"] != "v2.3.3" {
		t.Fatalf("unexpected check response: %+v", res)
	}
	// Must not touch executable or create backup
	gotBin, _ := os.ReadFile(execPath)
	if string(gotBin) != "original-binary" {
		t.Fatalf("--check modified executable")
	}
	if _, err := os.Stat(getUpgradeBackupMetaPath()); !os.IsNotExist(err) {
		t.Fatalf("--check created backup metadata unexpectedly")
	}

	// 2. Check when version matches -> update_available: false
	tagToServe = "v2.3.3"
	resSame, err := runUpgrade(opts, true, false)
	if err != nil {
		t.Fatalf("upgrade --check (same version) failed: %v", err)
	}
	if resSame["update_available"] != false {
		t.Fatalf("expected update_available=false when current == latest, got %+v", resSame)
	}

	// 3. Full upgrade when current == latest -> no-op
	resNoop, err := runUpgrade(opts, false, false)
	if err != nil {
		t.Fatalf("upgrade (same version) failed: %v", err)
	}
	if resNoop["upgraded"] != false || resNoop["update_available"] != false {
		t.Fatalf("expected upgraded=false, update_available=false, got %+v", resNoop)
	}
}

func TestUpgradeChecksumTamperBlockedAndFullUpgradeRollback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	assetName, err := platformAssetName(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}

	binDir := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	execPath := filepath.Join(binDir, "loopie"+ext)
	newBinStaging := filepath.Join(t.TempDir(), assetName)

	oldBytes := buildTestCLIBinary(t, execPath, "2.3.3")
	newBytes := buildTestCLIBinary(t, newBinStaging, "2.4.0")
	oldHash := sha256HexBytes(oldBytes)
	newHash := sha256HexBytes(newBytes)

	serveChecksum := newHash
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(githubRelease{
				TagName: "v2.4.0",
				HTMLURL: srvURL + "/releases/tag/v2.4.0",
				Assets: []githubReleaseAsset{
					{Name: assetName, BrowserDownloadURL: srvURL + "/download/" + assetName},
					{Name: "checksums.txt", BrowserDownloadURL: srvURL + "/download/checksums.txt"},
				},
			})
		case "/download/" + assetName:
			_, _ = w.Write(newBytes)
		case "/download/checksums.txt":
			_, _ = fmt.Fprintf(w, "%s  %s\n", serveChecksum, assetName)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	opts := defaultUpgradeOptions()
	opts.releaseAPIURL = srv.URL + "/releases/latest"
	opts.execPath = execPath
	opts.currentVersion = "2.3.3"

	// 1. Tampered checksum -> MUST block and keep v2.3.3 intact
	serveChecksum = strings.Repeat("0", 64)
	if _, err := runUpgrade(opts, false, false); err == nil {
		t.Fatal("expected SHA-256 mismatch to block upgrade")
	}
	curHash, err := computeFileSHA256(execPath)
	if err != nil || curHash != oldHash {
		t.Fatalf("binary was modified despite checksum mismatch: cur=%s old=%s err=%v", curHash, oldHash, err)
	}

	// 2. Valid checksum -> upgrades cleanly, backs up v2.3.3, verifies v2.4.0
	serveChecksum = newHash
	resUp, err := runUpgrade(opts, false, false)
	if err != nil {
		t.Fatalf("valid upgrade failed: %v", err)
	}
	if resUp["upgraded"] != true || resUp["new_version"] != "v2.4.0" || resUp["skill_synced"] != true {
		t.Fatalf("unexpected upgrade result: %+v", resUp)
	}
	curHash, err = computeFileSHA256(execPath)
	if err != nil || curHash != newHash {
		t.Fatalf("expected upgraded binary hash %s, got %s (err=%v)", newHash, curHash, err)
	}
	verOut, err := exec.Command(execPath, "version", "--json").Output()
	if err != nil || !strings.Contains(string(verOut), "2.4.0") {
		t.Fatalf("expected upgraded binary to report 2.4.0, got %q (err=%v)", string(verOut), err)
	}

	// 3. Rollback -> restores v2.3.3 cleanly
	resRb, err := runUpgrade(opts, false, true)
	if err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	if resRb["rolled_back"] != true || resRb["restored_version"] != "v2.3.3" {
		t.Fatalf("unexpected rollback result: %+v", resRb)
	}
	curHash, err = computeFileSHA256(execPath)
	if err != nil || curHash != oldHash {
		t.Fatalf("expected rolled-back binary hash %s, got %s (err=%v)", oldHash, curHash, err)
	}
	verOutAfter, err := exec.Command(execPath, "version", "--json").Output()
	if err != nil || !strings.Contains(string(verOutAfter), "2.3.3") {
		t.Fatalf("expected rolled-back binary to report 2.3.3, got %q (err=%v)", string(verOutAfter), err)
	}
}

func TestUpgradeRollbackWithoutBackupFails(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	opts := defaultUpgradeOptions()
	opts.execPath = filepath.Join(t.TempDir(), "loopie")
	if _, err := runUpgrade(opts, false, true); err == nil {
		t.Fatal("expected rollback without backup to fail with non-zero error")
	}
}
