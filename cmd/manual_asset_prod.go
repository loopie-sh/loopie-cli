//go:build !dev

package cmd

import (
	"errors"
	"strings"

	"github.com/loopie/cli/pkg/assets"
)

const isManualDevMode = false

func getDashboardAsset(_ string, filename string) ([]byte, error) {
	return assets.DashboardFS.ReadFile("manual/" + filename)
}

// getManualHTML loads the Cockpit/Manual UI HTML asset directly from embedded binary memory.
// In production builds (default), local disk search is physically stripped.
func getManualHTML(_ string) ([]byte, error) {
	if len(assets.ManualHTML) == 0 {
		return nil, errors.New("manual UI asset not found in binary")
	}
	return assets.ManualHTML, nil
}

// getManualLocale loads locale JSON dictionaries directly from embedded binary memory.
// In production builds (default), local disk search is physically stripped.
func getManualLocale(_ string, filename string) ([]byte, error) {
	lang := strings.TrimSuffix(filename, ".json")
	if data, err := assets.GetLocale(lang); err == nil && len(data) > 0 {
		return data, nil
	}
	embeddedPath := "manual/locales/" + filename
	if data, err := assets.LocalesFS.ReadFile(embeddedPath); err == nil && len(data) > 0 {
		return data, nil
	}
	return nil, errors.New("locale asset not found in binary")
}
