//go:build dev

package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/loopie/cli/pkg/assets"
)

const isManualDevMode = true

func getDashboardAsset(targetWd string, filename string) ([]byte, error) {
	for _, root := range []string{targetWd, "."} {
		if data, err := os.ReadFile(filepath.Join(root, "pkg", "assets", "manual", filename)); err == nil {
			return data, nil
		}
	}
	return assets.DashboardFS.ReadFile("manual/" + filename)
}

// getManualHTML loads the UI HTML asset from local disk first to enable zero-rebuild hot reload during development.
// Falls back to embedded assets if disk files are not present.
func getManualHTML(targetWd string) ([]byte, error) {
	candidates := []string{
		filepath.Join(targetWd, "pkg", "assets", "manual", "index.html"),
		filepath.Join(targetWd, "manual", "index.html"),
		filepath.Join(targetWd, "..", "manual", "index.html"),
		filepath.Join(targetWd, "..", "..", "manual", "index.html"),
	}
	for _, cand := range candidates {
		if data, err := os.ReadFile(cand); err == nil && len(data) > 0 {
			return data, nil
		}
	}
	if len(assets.ManualHTML) > 0 {
		return assets.ManualHTML, nil
	}
	return nil, errors.New("manual UI asset not found")
}

// getManualLocale loads locale JSON dictionaries from local disk first to enable zero-rebuild hot reload during development.
// Falls back to embedded assets if disk files are not present.
func getManualLocale(targetWd string, filename string) ([]byte, error) {
	candidates := []string{
		filepath.Join(targetWd, "pkg", "assets", "manual", "locales", filename),
		filepath.Join(targetWd, "manual", "locales", filename),
		filepath.Join(targetWd, "..", "manual", "locales", filename),
		filepath.Join(targetWd, "..", "..", "manual", "locales", filename),
		filepath.Join(targetWd, "locales", filename),
	}
	for _, cand := range candidates {
		if data, err := os.ReadFile(cand); err == nil && len(data) > 0 {
			return data, nil
		}
	}
	lang := strings.TrimSuffix(filename, ".json")
	if data, err := assets.GetLocale(lang); err == nil && len(data) > 0 {
		return data, nil
	}
	embeddedPath := "manual/locales/" + filename
	if data, err := assets.LocalesFS.ReadFile(embeddedPath); err == nil && len(data) > 0 {
		return data, nil
	}
	return nil, errors.New("locale asset not found")
}
