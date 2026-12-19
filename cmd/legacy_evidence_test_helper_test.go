package cmd

import (
	"os"
	"path/filepath"

	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/extractor"
	"github.com/loopie/cli/pkg/scanner"
)

func buildLegacyEvidenceForTest(rootDir, outContextsDir, appID, appName, framework string) (*evidence.EvidenceIndex, string, error) {
	detected := scanner.DetectProject(rootDir)
	pages := scanner.DetectProjectPages(rootDir)
	catalog := extractor.NewI18nCatalog()
	catalog.LoadI18n(rootDir)
	catalog.LoadToolDefinitions(rootDir)
	return evidence.BuildAndSaveEvidenceIndexFromScan(rootDir, outContextsDir, appID, appName, framework, detected, pages, catalog)
}

func loadOrBuildEvidenceIndex(wd, appID string) (*evidence.EvidenceIndex, error) {
	if err := evidence.ValidateAppID(appID); err != nil {
		return nil, err
	}
	contextsDir := filepath.Join(wd, ".loopie", "contexts")
	evidencePath := filepath.Join(contextsDir, appID+".evidence.json")
	if _, err := os.Stat(evidencePath); err == nil {
		return evidence.LoadEvidenceIndex(evidencePath)
	}
	localCfg, _ := config.GetLocalConfig(wd)
	appName := contextName
	if appName == "" && localCfg != nil {
		appName = localCfg.AppName
	}
	framework := contextFramework
	if framework == "" && localCfg != nil {
		framework = localCfg.Framework
	}
	if framework == "" {
		framework = scanner.DetectProject(wd).Framework
	}
	idx, _, err := buildLegacyEvidenceForTest(wd, contextsDir, appID, appName, framework)
	return idx, err
}
