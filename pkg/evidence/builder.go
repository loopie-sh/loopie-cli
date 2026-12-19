package evidence

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/extractor"
	"github.com/loopie/cli/pkg/scanner"
)

const (
	maxComponentWalkDepth   = 12
	maxComponentFileSize    = 1 << 20 // 1MB
	maxComponentFiles       = 500
	maxComponentWalkEntries = 5000
)

var skippedComponentDirs = map[string]bool{
	"node_modules": true,
	".git":         true,
	"dist":         true,
	"build":        true,
	".next":        true,
	".nuxt":        true,
	"vendor":       true,
	".loopie":      true,
	"coverage":     true,
	"out":          true,
	".cache":       true,
	"__pycache__":  true,
}

// BuildEvidenceIndexFromScan constructs an EvidenceIndex reusing already-scanned project facts, pages, and i18n catalog.
func BuildEvidenceIndexFromScan(rootDir, appID, appName, framework string, detected scanner.DetectedProject, pages []scanner.PageDefinition, catalog *extractor.I18nCatalog) (*EvidenceIndex, error) {
	if rootDir == "" {
		rootDir = "."
	}
	if appID == "" {
		appID = "app_default"
	}
	if appName == "" {
		appName = appID
	}
	if framework == "" {
		framework = detected.Framework
	}
	if catalog == nil {
		catalog = extractor.NewI18nCatalog()
		catalog.LoadI18n(rootDir)
		catalog.LoadToolDefinitions(rootDir)
	}

	index := &EvidenceIndex{
		SchemaVersion: SchemaVersion,
		AppID:         appID,
		AppName:       appName,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		Summary:       EvidenceSummary{},
		Routes:        []RouteEvidence{},
		Components:    []ComponentEvidence{},
		Controls:      []ControlEvidence{},
		AuthorClaims:  []AuthorClaimEvidence{},
		Gaps:          []FactGapEvidence{},
	}

	// 1. Build Project Identity
	commit, branch, remote := resolveGitInfo(rootDir)
	index.SourceCommit = commit
	var entryFiles []string
	if detected.EntryFile != "" {
		entryFiles = append(entryFiles, detected.EntryFile)
	}
	index.ProjectIdentity = ProjectIdentity{
		EvidenceID:     ComputeEvidenceID("project_identity", "root", "project", 1, appID),
		GitCommit:      commit,
		GitBranch:      branch,
		GitRemote:      remote,
		Framework:      framework,
		PackageManager: detected.PackageManager,
		EntryFiles:     entryFiles,
		Dependencies:   readPackageDependencies(rootDir),
	}
	index.ProjectIdentity.ContentHash = ComputeContentHash(
		appID, framework, commit, remote, fmt.Sprintf("%v", entryFiles),
	)

	// 2. Scan Pages and Routes
	if pages == nil {
		pages = scanner.DetectProjectPages(rootDir)
	}
	seenCtrlIDs := make(map[string]bool)
	seenCompIDs := make(map[string]bool)

	for _, page := range pages {
		relFile := safeRel(rootDir, page.FilePath)
		routeEviID := ComputeEvidenceID("route", page.Path, relFile, 1, page.Name)
		routeEvi := RouteEvidence{
			EvidenceID: routeEviID,
			RoutePath:  page.Path,
			RouteName:  page.Name,
			RouterType: page.ViewType,
			FilePath:   relFile,
			LineRange:  [2]int{1, 1},
		}

		var pageElements []extractor.InteractiveElement
		var pageCompIDs []string
		var pageCtrlIDs []string
		var pageGapIDs []string

		var pageCodeStr string
		// Extract page source elements
		if page.FilePath != "" {
			if content, err := readFileWithinLimit(page.FilePath, maxComponentFileSize); err == nil {
				pageCodeStr = string(content)
				lineCount := countLines(pageCodeStr)
				routeEvi.LineRange = [2]int{1, lineCount}
				routeEvi.ContentHash = ComputeContentHash(page.Path, relFile, pageCodeStr)

				els := extractor.ExtractInteractiveElementsWithCatalog(pageCodeStr, relFile, catalog)
				pageElements = append(pageElements, els...)
			}
		}
		if routeEvi.ContentHash == "" {
			routeEvi.ContentHash = ComputeContentHash(page.Path, relFile, page.ViewType)
		}

		// Check and scan related components in subdirectories
		subFiles := discoverRelatedComponents(rootDir, page, len(pages))
		for _, compFile := range subFiles {
			relComp := safeRel(rootDir, compFile)
			compName := strings.TrimSuffix(filepath.Base(compFile), filepath.Ext(compFile))
			compID := ComputeEvidenceID("component", page.Path, relComp, 1, compName)

			if !seenCompIDs[compID] {
				seenCompIDs[compID] = true
				compContent, err := readFileWithinLimit(compFile, maxComponentFileSize)
				compLines := 1
				compHash := ""
				if err == nil {
					compLines = countLines(string(compContent))
					compHash = ComputeContentHash(relComp, string(compContent))
					subEls := extractor.ExtractInteractiveElementsWithCatalog(string(compContent), relComp, catalog)
					pageElements = append(pageElements, subEls...)
				} else {
					compHash = ComputeContentHash(relComp)
				}

				compEvi := ComponentEvidence{
					EvidenceID:    compID,
					Name:          compName,
					FilePath:      relComp,
					RoutePath:     page.Path,
					ComponentType: "subcomponent",
					LineRange:     [2]int{1, compLines},
					ContentHash:   compHash,
				}
				index.Components = append(index.Components, compEvi)
				pageCompIDs = append(pageCompIDs, compID)
			}
		}

		// Sort elements deterministically
		sort.Slice(pageElements, func(i, j int) bool {
			if pageElements[i].Text != pageElements[j].Text {
				return pageElements[i].Text < pageElements[j].Text
			}
			return pageElements[i].Tag < pageElements[j].Tag
		})

		// Convert interactive elements into ControlEvidence
		routePrefix := generateRoutePrefix(page.Path)
		for idx, el := range pageElements {
			stableID := normalizeControlID(el, routePrefix, seenCtrlIDs)
			loc := el.SourceLoc
			if loc == "" {
				loc = fmt.Sprintf("%s:%d", relFile, idx+1)
			}
			lineNum := extractLine(loc)

			ctrlID := ComputeEvidenceID("control", page.Path, extractFilePath(loc), lineNum, stableID)
			legacyRole := inferLegacyRole(el)

			ctrlStatus := "verified_positive"
			if el.Text == "" || el.Text == "Action Button" || el.Text == "Navigation Link" {
				// Mark as gap_present if lacks inline text
				ctrlStatus = "gap_present"
				// Declare FactGap for icon/textless control
				gapID := fmt.Sprintf("gap_icon_%s_%s", Slugify(page.Path), ComputeFingerprint(loc, el.Tag))
				gapEviID := ComputeEvidenceID("gap", page.Path, extractFilePath(loc), lineNum, "icon_without_label")
				gap := FactGapEvidence{
					GapID:             gapID,
					EvidenceID:        gapEviID,
					GapType:           GapTypeIconWithoutLabel,
					RoutePath:         page.Path,
					SourceLoc:         loc,
					EnclosingTag:      fmt.Sprintf("<%s>", el.Tag),
					ObjectFingerprint: ComputeFingerprint(loc, el.Tag),
					Reason:            "ICON_WITHOUT_TEXT",
					DetectedHints:     []string{el.ActionHint, el.ClickHandler},
					Status:            "unresolved",
					ContentHash:       ComputeContentHash(gapID, loc, el.Tag, el.ActionHint),
				}
				index.Gaps = append(index.Gaps, gap)
				pageGapIDs = append(pageGapIDs, gapID)
			}

			handlers := []HandlerEvidence{}
			if el.ClickHandler != "" {
				handlers = append(handlers, HandlerEvidence{
					Event:       "click",
					HandlerExpr: el.ClickHandler,
					NavTarget:   el.ActionHint,
				})
			}

			ctrl := ControlEvidence{
				EvidenceID:     ctrlID,
				RoutePath:      page.Path,
				Tag:            el.Tag,
				RawSnippet:     el.ActionHint,
				SourceLoc:      loc,
				LineRange:      [2]int{lineNum, lineNum},
				StaticText:     el.Text,
				Handlers:       handlers,
				LegacyRoleHint: fmt.Sprintf("legacy_hint:%s", legacyRole),
				Status:         ctrlStatus,
				ContentHash:    ComputeContentHash(ctrlID, loc, el.Tag, el.Text, el.ClickHandler),
			}

			index.Controls = append(index.Controls, ctrl)
			pageCtrlIDs = append(pageCtrlIDs, ctrlID)
		}

		// Detect Canvas / Workspace FactGap when 0 interactive controls found
		lowerPageCode := strings.ToLower(pageCodeStr)
		hasCanvasContent := strings.Contains(lowerPageCode, "<canvas") || strings.Contains(lowerPageCode, "dicom")
		if len(pageElements) == 0 && (hasCanvasContent || page.ViewType == "canvas_workspace" || page.ViewType == "viewer_workspace" || strings.Contains(strings.ToLower(relFile), "canvas")) {
			gapID := fmt.Sprintf("gap_canvas_%s_%s", Slugify(page.Path), ComputeFingerprint(relFile, "canvas"))
			gapEviID := ComputeEvidenceID("gap", page.Path, relFile, 1, "canvas_workspace")
			hints := []string{page.ViewType, "canvas_workspace"}
			if strings.Contains(lowerPageCode, "<canvas") {
				hints = append(hints, "<canvas>")
			}
			gap := FactGapEvidence{
				GapID:             gapID,
				EvidenceID:        gapEviID,
				GapType:           GapTypeCanvasWorkspace,
				RoutePath:         page.Path,
				SourceLoc:         fmt.Sprintf("%s:1", relFile),
				EnclosingTag:      "<canvas>",
				ObjectFingerprint: ComputeFingerprint(relFile, "canvas"),
				Reason:            "CANVAS_NO_STATIC_DOM",
				DetectedHints:     hints,
				Status:            "unresolved",
				ContentHash:       ComputeContentHash(gapID, relFile, page.ViewType),
			}
			index.Gaps = append(index.Gaps, gap)
			pageGapIDs = append(pageGapIDs, gapID)
		}

		routeEvi.ComponentIDs = pageCompIDs
		routeEvi.ControlIDs = pageCtrlIDs
		routeEvi.FactGapIDs = pageGapIDs
		index.Routes = append(index.Routes, routeEvi)
	}

	// 3. Scan Author Claims (Doc Features from README)
	features := scanner.ExtractReadmeFeatures(rootDir)
	for idx, feat := range features {
		claimEviID := ComputeEvidenceID("author_claim", "root", "README.md", idx+1, feat.Name)
		claim := AuthorClaimEvidence{
			EvidenceID:  claimEviID,
			Source:      feat.Source,
			SourceLoc:   fmt.Sprintf("README.md:%d", idx+1),
			Name:        feat.Name,
			Description: feat.Description,
			Category:    feat.Category,
			Keywords:    feat.Keywords,
			ContentHash: ComputeContentHash(claimEviID, feat.Name, feat.Description, feat.Category),
		}
		index.AuthorClaims = append(index.AuthorClaims, claim)
	}

	// 4. Check and apply .loopie/overrides.json if available
	overridesPath := filepath.Join(rootDir, ".loopie", "overrides.json")
	if fi, err := os.Stat(overridesPath); err == nil && !fi.IsDir() {
		_, _ = ApplyOverrides(index, overridesPath)
	}

	// 5. Compute summary metrics
	index.Summary = EvidenceSummary{
		TotalPages:      len(index.Routes),
		TotalComponents: len(index.Components),
		TotalControls:   len(index.Controls),
		TotalGaps:       len(index.Gaps),
	}

	return index, nil
}

// ValidateAppID validates that appID is non-empty and does not contain path traversal characters or invalid path separators
func ValidateAppID(appID string) error {
	trimmed := strings.TrimSpace(appID)
	if trimmed == "" {
		return fmt.Errorf("app_id cannot be empty")
	}
	if strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, "/\\:?*\"<>|") {
		return fmt.Errorf("invalid app-id %q: path traversal characters or path separators not allowed", trimmed)
	}
	return nil
}

// ValidateContextTargetPath verifies that targetPath stays directly inside contextsDir as a single path segment.
func ValidateContextTargetPath(contextsDir, targetPath, appID string) error {
	cleanTarget := filepath.Clean(targetPath)
	cleanDir := filepath.Clean(contextsDir)
	rel, err := filepath.Rel(cleanDir, cleanTarget)
	if err != nil || strings.HasPrefix(rel, "..") || rel == "." || strings.Contains(rel, "/") || strings.Contains(rel, "\\") {
		return fmt.Errorf("invalid app-id %q: path traversal escape detected outside contexts directory", appID)
	}
	return nil
}

// BuildAndSaveEvidenceIndexFromScan builds and writes <appID>.evidence.json using a pre-scanned workspace state.
func BuildAndSaveEvidenceIndexFromScan(rootDir, outContextsDir, appID, appName, framework string, detected scanner.DetectedProject, pages []scanner.PageDefinition, catalog *extractor.I18nCatalog) (*EvidenceIndex, string, error) {
	if err := ValidateAppID(appID); err != nil {
		return nil, "", err
	}

	if outContextsDir == "" {
		outContextsDir = filepath.Join(rootDir, ".loopie", "contexts")
	}

	targetPath := filepath.Join(outContextsDir, fmt.Sprintf("%s.evidence.json", appID))
	if err := ValidateContextTargetPath(outContextsDir, targetPath, appID); err != nil {
		return nil, "", err
	}
	cleanTarget := filepath.Clean(targetPath)

	idx, err := BuildEvidenceIndexFromScan(rootDir, appID, appName, framework, detected, pages, catalog)
	if err != nil {
		return nil, "", err
	}

	if err := SaveEvidenceIndex(idx, cleanTarget); err != nil {
		return idx, "", err
	}

	return idx, cleanTarget, nil
}

// SaveEvidenceIndex serializes the EvidenceIndex to a destination path
func SaveEvidenceIndex(index *EvidenceIndex, outputPath string) error {
	if index == nil {
		return fmt.Errorf("evidence index is nil")
	}

	dir := filepath.Dir(outputPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory %s: %w", dir, err)
	}

	data, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal evidence index: %w", err)
	}

	return os.WriteFile(outputPath, data, 0644)
}

// LoadEvidenceIndex reads and unmarshals an EvidenceIndex from disk
func LoadEvidenceIndex(filePath string) (*EvidenceIndex, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read evidence index file at %s: %w", filePath, err)
	}

	var index EvidenceIndex
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, fmt.Errorf("failed to parse evidence index JSON at %s: %w", filePath, err)
	}

	return &index, nil
}

func safeRel(rootDir, fullPath string) string {
	if fullPath == "" {
		return ""
	}
	rel, err := filepath.Rel(rootDir, fullPath)
	if err != nil {
		return filepath.ToSlash(fullPath)
	}
	return filepath.ToSlash(rel)
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	lines := strings.Split(s, "\n")
	return len(lines)
}

func extractLine(loc string) int {
	if idx := strings.LastIndex(loc, ":"); idx > 0 {
		var l int
		if _, err := fmt.Sscanf(loc[idx+1:], "%d", &l); err == nil && l > 0 {
			return l
		}
	}
	return 1
}

func resolveGitInfo(rootDir string) (commit, branch, remote string) {
	c := exec.Command("git", "rev-parse", "HEAD")
	c.Dir = rootDir
	if out, err := c.Output(); err == nil {
		commit = strings.TrimSpace(string(out))
	}

	b := exec.Command("git", "rev-parse", "--abbrev-ref", "HEAD")
	b.Dir = rootDir
	if out, err := b.Output(); err == nil {
		branch = strings.TrimSpace(string(out))
	}

	r := exec.Command("git", "config", "--get", "remote.origin.url")
	r.Dir = rootDir
	if out, err := r.Output(); err == nil {
		remote = strings.TrimSpace(string(out))
	}

	return commit, branch, remote
}

func readPackageDependencies(rootDir string) map[string]string {
	deps := make(map[string]string)
	pkgPath := filepath.Join(rootDir, "package.json")
	data, err := os.ReadFile(pkgPath)
	if err != nil {
		return deps
	}

	var parsed struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(data, &parsed); err == nil {
		for k, v := range parsed.Dependencies {
			deps[k] = v
		}
		for k, v := range parsed.DevDependencies {
			deps[k] = v
		}
	}
	return deps
}

func readFileWithinLimit(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("path is a directory: %s", path)
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return nil, fmt.Errorf("file size %d exceeds limit %d: %s", info.Size(), maxBytes, path)
	}
	return os.ReadFile(path)
}

func discoverRelatedComponents(rootDir string, page scanner.PageDefinition, totalPages int) []string {
	var scanDirs []string
	if page.FilePath != "" && page.FilePath != rootDir {
		fi, err := os.Stat(page.FilePath)
		if err == nil && fi.IsDir() {
			scanDirs = append(scanDirs, page.FilePath)
		} else {
			scanDirs = append(scanDirs, filepath.Dir(page.FilePath))
		}
	}

	routeSub := strings.Trim(page.Path, "/")
	if routeSub != "" {
		for _, segment := range routeModuleSegments(routeSub) {
			for _, cand := range []string{
				filepath.Join(rootDir, "src", "modules", segment),
				filepath.Join(rootDir, "modules", segment),
				filepath.Join(rootDir, "src", "components", segment),
				filepath.Join(rootDir, "components", segment),
			} {
				if fi, err := os.Stat(cand); err == nil && fi.IsDir() {
					scanDirs = append(scanDirs, cand)
				}
			}
		}
	}

	if totalPages <= 1 {
		if fi, err := os.Stat(filepath.Join(rootDir, "src")); err == nil && fi.IsDir() {
			scanDirs = append(scanDirs, filepath.Join(rootDir, "src"))
		}
	}

	var files []string
	seen := make(map[string]bool)
	seenDirs := make(map[string]bool)
	exts := []string{".vue", ".tsx", ".jsx", ".ts", ".js", ".html", ".blade.php", ".twig", ".php"}
	visitedEntries := 0

	for _, dir := range scanDirs {
		cleanDir := filepath.Clean(dir)
		if seenDirs[cleanDir] {
			continue
		}
		seenDirs[cleanDir] = true
		if visitedEntries >= maxComponentWalkEntries || len(files) >= maxComponentFiles {
			break
		}

		_ = filepath.WalkDir(cleanDir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}

			visitedEntries++
			if visitedEntries > maxComponentWalkEntries || len(files) >= maxComponentFiles {
				return filepath.SkipAll
			}

			depth := 0
			if rel, relErr := filepath.Rel(cleanDir, p); relErr == nil && rel != "." {
				depth = strings.Count(filepath.ToSlash(rel), "/") + 1
			}

			if d.IsDir() {
				if p != cleanDir && skippedComponentDirs[strings.ToLower(d.Name())] {
					return filepath.SkipDir
				}
				if depth > maxComponentWalkDepth {
					return filepath.SkipDir
				}
				return nil
			}

			if depth > maxComponentWalkDepth {
				return nil
			}
			if p == page.FilePath {
				return nil
			}

			matched := false
			lowerPath := strings.ToLower(p)
			for _, ext := range exts {
				if strings.HasSuffix(lowerPath, ext) {
					matched = true
					break
				}
			}
			if !matched {
				return nil
			}

			info, infoErr := d.Info()
			if infoErr != nil || info.Size() > maxComponentFileSize {
				return nil
			}

			if !seen[p] {
				seen[p] = true
				files = append(files, p)
				if len(files) >= maxComponentFiles {
					return filepath.SkipAll
				}
			}
			return nil
		})
	}

	return files
}

func routeModuleSegments(routePath string) []string {
	parts := strings.Split(strings.Trim(routePath, "/"), "/")
	var segments []string
	for _, p := range parts {
		if p == "" || strings.HasPrefix(p, "[") || strings.HasPrefix(p, "(") || strings.HasPrefix(p, "@") {
			continue
		}
		segments = append(segments, p)
	}
	return segments
}

func generateRoutePrefix(routePath string) string {
	if routePath == "" || routePath == "/" || routePath == "/index" || routePath == "/home" {
		return "home"
	}
	clean := strings.Trim(routePath, "/")
	parts := strings.Split(clean, "/")
	var validParts []string
	for _, p := range parts {
		if strings.HasPrefix(p, "@") || strings.HasPrefix(p, "[") || strings.HasPrefix(p, "(") {
			continue
		}
		validParts = append(validParts, p)
	}
	if len(validParts) == 0 {
		return "home"
	}
	return Slugify(strings.Join(validParts, "_"))
}

func normalizeControlID(btn extractor.InteractiveElement, routePrefix string, seenIds map[string]bool) string {
	actionSlug := ""
	label := strings.TrimSpace(btn.Label)
	rawId := strings.TrimSpace(btn.ID)
	clickHandler := strings.TrimSpace(btn.ClickHandler)
	vModel := strings.TrimSpace(btn.VModel)
	rawText := strings.TrimSpace(btn.Text)

	if rawId != "" && !strings.HasPrefix(rawId, "btn_") && !strings.HasPrefix(rawId, "button_") {
		actionSlug = Slugify(rawId)
	} else if label != "" {
		actionSlug = Slugify(label)
	} else if clickHandler != "" {
		cleanH := clickHandler
		if idx := strings.Index(cleanH, "("); idx > 0 {
			cleanH = cleanH[:idx]
		}
		cleanH = strings.TrimPrefix(cleanH, "on")
		cleanH = strings.TrimPrefix(cleanH, "handle")
		actionSlug = Slugify(cleanH)
	} else if vModel != "" {
		actionSlug = Slugify(vModel)
	} else if rawText != "" {
		actionSlug = Slugify(rawText)
	}
	if actionSlug == "" {
		actionSlug = "action"
	}

	candidate := fmt.Sprintf("btn_%s_%s", routePrefix, actionSlug)
	candidate = strings.ReplaceAll(candidate, "btn_btn_", "btn_")
	finalId := candidate
	counter := 2
	for seenIds[finalId] {
		finalId = fmt.Sprintf("%s_%d", candidate, counter)
		counter++
	}
	seenIds[finalId] = true
	return finalId
}

func inferLegacyRole(btn extractor.InteractiveElement) string {
	t := extractor.ActionText(btn.Text)
	tag := strings.ToLower(btn.Tag)
	handler := strings.ToLower(btn.ClickHandler)
	roleType := strings.ToLower(btn.RoleType)

	if strings.Contains(t, "cart") || strings.Contains(t, "bag") ||
		strings.Contains(handler, "cart") || strings.Contains(handler, "bag") {
		return "Core Conversion"
	}
	if strings.Contains(t, "download") || strings.Contains(t, "export") || strings.Contains(t, "copy") ||
		strings.Contains(t, "convert") || strings.Contains(t, "buy") || strings.Contains(t, "checkout") ||
		strings.Contains(t, "save") || strings.Contains(t, "submit") ||
		strings.Contains(handler, "download") || strings.Contains(handler, "export") || strings.Contains(handler, "save") {
		if !strings.Contains(t, "country") && !strings.Contains(t, "province") && !strings.Contains(t, "profile") {
			return "Core Conversion"
		}
	}
	if roleType == "link" || tag == "a" || strings.Contains(tag, "link") || strings.Contains(t, "github") || strings.Contains(t, "about") {
		return "Navigation"
	}
	if roleType == "upload" || strings.Contains(tag, "upload") || strings.Contains(t, "upload") {
		return "Core Input"
	}
	if roleType == "input" || roleType == "textarea" || strings.Contains(tag, "input") || strings.Contains(tag, "textarea") {
		return "Auxiliary Config"
	}
	return "Auxiliary Config"
}
