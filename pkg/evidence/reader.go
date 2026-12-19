package evidence

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// ReadByEvidenceID retrieves full details, context code snippet, and associated metadata for a specific Evidence ID
func ReadByEvidenceID(index *EvidenceIndex, rootDir, evidenceID string) (*EvidenceDetail, error) {
	if index == nil {
		return nil, fmt.Errorf("evidence index is nil")
	}
	evidenceID = strings.TrimSpace(evidenceID)
	if evidenceID == "" {
		return nil, fmt.Errorf("evidence_id cannot be empty")
	}

	// 1. Search in Controls
	for _, ctrl := range index.Controls {
		if ctrl.EvidenceID == evidenceID {
			detail := &EvidenceDetail{
				OK:                 true,
				EvidenceID:         ctrl.EvidenceID,
				Type:               "control",
				ContentHash:        ctrl.ContentHash,
				SourceFile:         extractFilePath(ctrl.SourceLoc),
				LineRange:          ctrl.LineRange,
				Item:               ctrl,
				AssociatedHandlers: ctrl.Handlers,
			}
			// Find associated gaps for this control / source location
			for _, gap := range index.Gaps {
				if gap.RoutePath == ctrl.RoutePath && (gap.SourceLoc == ctrl.SourceLoc || extractFilePath(gap.SourceLoc) == detail.SourceFile) {
					detail.FactGaps = append(detail.FactGaps, gap)
				}
			}
			if rootDir != "" && detail.SourceFile != "" {
				code, _ := readSnippetAround(rootDir, detail.SourceFile, ctrl.LineRange[0], ctrl.LineRange[1], 5)
				detail.ContextCode = code
			}
			return detail, nil
		}
	}

	// 2. Search in Routes
	for _, route := range index.Routes {
		if route.EvidenceID == evidenceID {
			detail := &EvidenceDetail{
				OK:          true,
				EvidenceID:  route.EvidenceID,
				Type:        "route",
				ContentHash: route.ContentHash,
				SourceFile:  route.FilePath,
				LineRange:   route.LineRange,
				Item:        route,
			}
			for _, gap := range index.Gaps {
				if gap.RoutePath == route.RoutePath {
					detail.FactGaps = append(detail.FactGaps, gap)
				}
			}
			if rootDir != "" && detail.SourceFile != "" {
				code, _ := readSnippetAround(rootDir, detail.SourceFile, route.LineRange[0], route.LineRange[1], 5)
				detail.ContextCode = code
			}
			return detail, nil
		}
	}

	// 3. Search in Components
	for _, comp := range index.Components {
		if comp.EvidenceID == evidenceID {
			detail := &EvidenceDetail{
				OK:          true,
				EvidenceID:  comp.EvidenceID,
				Type:        "component",
				ContentHash: comp.ContentHash,
				SourceFile:  comp.FilePath,
				LineRange:   comp.LineRange,
				Item:        comp,
			}
			if rootDir != "" && detail.SourceFile != "" {
				code, _ := readSnippetAround(rootDir, detail.SourceFile, comp.LineRange[0], comp.LineRange[1], 5)
				detail.ContextCode = code
			}
			return detail, nil
		}
	}

	// 4. Search in FactGaps
	for _, gap := range index.Gaps {
		if gap.EvidenceID == evidenceID || gap.GapID == evidenceID {
			detail := &EvidenceDetail{
				OK:          true,
				EvidenceID:  gap.EvidenceID,
				Type:        "gap",
				ContentHash: gap.ContentHash,
				SourceFile:  extractFilePath(gap.SourceLoc),
				Item:        gap,
				FactGaps:    []FactGapEvidence{gap},
			}
			line := extractLineNum(gap.SourceLoc)
			detail.LineRange = [2]int{line, line}
			if rootDir != "" && detail.SourceFile != "" {
				code, _ := readSnippetAround(rootDir, detail.SourceFile, line, line, 5)
				detail.ContextCode = code
			}
			return detail, nil
		}
	}

	// 5. Search in AuthorClaims
	for _, claim := range index.AuthorClaims {
		if claim.EvidenceID == evidenceID {
			detail := &EvidenceDetail{
				OK:          true,
				EvidenceID:  claim.EvidenceID,
				Type:        "author_claim",
				ContentHash: claim.ContentHash,
				SourceFile:  extractFilePath(claim.SourceLoc),
				Item:        claim,
			}
			line := extractLineNum(claim.SourceLoc)
			detail.LineRange = [2]int{line, line}
			if rootDir != "" && detail.SourceFile != "" {
				code, _ := readSnippetAround(rootDir, detail.SourceFile, line, line, 5)
				detail.ContextCode = code
			}
			return detail, nil
		}
	}

	// 6. Search in ProjectIdentity
	if index.ProjectIdentity.EvidenceID == evidenceID {
		return &EvidenceDetail{
			OK:          true,
			EvidenceID:  index.ProjectIdentity.EvidenceID,
			Type:        "project_identity",
			ContentHash: index.ProjectIdentity.ContentHash,
			Item:        index.ProjectIdentity,
		}, nil
	}

	return nil, fmt.Errorf("evidence ID %q not found in index", evidenceID)
}

// ReadRoutePaginated fetches controls, components, and gaps for a specific route with pagination
func ReadRoutePaginated(index *EvidenceIndex, routePath string, page, limit int) (*PaginatedRouteResult, error) {
	if index == nil {
		return nil, fmt.Errorf("evidence index is nil")
	}

	cleanRoute := strings.TrimSpace(routePath)
	if !strings.HasPrefix(cleanRoute, "/") && cleanRoute != "" {
		cleanRoute = "/" + cleanRoute
	}

	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	} else if limit > 100 {
		limit = 100
	}

	// Filter matching controls
	var matchingControls []ControlEvidence
	for _, ctrl := range index.Controls {
		if routeMatches(ctrl.RoutePath, cleanRoute) {
			matchingControls = append(matchingControls, ctrl)
		}
	}

	// Filter matching components
	var matchingComponents []ComponentEvidence
	for _, comp := range index.Components {
		if routeMatches(comp.RoutePath, cleanRoute) {
			matchingComponents = append(matchingComponents, comp)
		}
	}

	// Filter matching gaps
	var matchingGaps []FactGapEvidence
	for _, gap := range index.Gaps {
		if routeMatches(gap.RoutePath, cleanRoute) {
			matchingGaps = append(matchingGaps, gap)
		}
	}

	totalItems := len(matchingControls)
	if totalItems == 0 {
		return &PaginatedRouteResult{
			OK:        true,
			RoutePath: cleanRoute,
			Pagination: RoutePagination{
				Page:       page,
				Limit:      limit,
				TotalItems: 0,
				TotalPages: 0,
				HasMore:    false,
				NextPage:   0,
			},
			Items:      []ControlEvidence{},
			Components: matchingComponents,
			Gaps:       matchingGaps,
		}, nil
	}

	totalPages := (totalItems + limit - 1) / limit

	// Overflow guard: if page > 1000000 or (totalItems > 0 && page > totalPages), return empty items
	if page > 1000000 || page > totalPages {
		return &PaginatedRouteResult{
			OK:        true,
			RoutePath: cleanRoute,
			Pagination: RoutePagination{
				Page:       page,
				Limit:      limit,
				TotalItems: totalItems,
				TotalPages: totalPages,
				HasMore:    false,
				NextPage:   0,
			},
			Items:      []ControlEvidence{},
			Components: matchingComponents,
			Gaps:       matchingGaps,
		}, nil
	}

	startIdx := (page - 1) * limit
	if startIdx < 0 {
		startIdx = 0
	}
	if startIdx > totalItems {
		startIdx = totalItems
	}

	endIdx := startIdx + limit
	if endIdx < startIdx || endIdx > totalItems {
		endIdx = totalItems
	}

	var pagedItems []ControlEvidence
	if startIdx <= endIdx {
		pagedItems = matchingControls[startIdx:endIdx]
	}
	if pagedItems == nil {
		pagedItems = []ControlEvidence{}
	}

	hasMore := page < totalPages
	nextPage := 0
	if hasMore {
		nextPage = page + 1
	}

	return &PaginatedRouteResult{
		OK:        true,
		RoutePath: cleanRoute,
		Pagination: RoutePagination{
			Page:       page,
			Limit:      limit,
			TotalItems: totalItems,
			TotalPages: totalPages,
			HasMore:    hasMore,
			NextPage:   nextPage,
		},
		Items:      pagedItems,
		Components: matchingComponents,
		Gaps:       matchingGaps,
	}, nil
}

func normalizeRouteForMatch(r string) string {
	r = strings.TrimSpace(strings.ToLower(r))
	if r == "" {
		return ""
	}
	if !strings.HasPrefix(r, "/") {
		r = "/" + r
	}
	if len(r) > 1 {
		r = strings.TrimRight(r, "/")
	}
	return r
}

func routeMatches(itemRoute, targetRoute string) bool {
	normItem := normalizeRouteForMatch(itemRoute)
	normTarget := normalizeRouteForMatch(targetRoute)
	if normItem == normTarget {
		return true
	}
	// Never match "/" and "/root" through Slugify("/" -> "root")
	if normItem == "/" || normTarget == "/" {
		return false
	}
	return Slugify(normItem) == Slugify(normTarget)
}

// ReadFileSlice reads a line-bounded slice of a file in the project with traversal protection
func ReadFileSlice(rootDir, relPath string, startLine, endLine int) (*FileSliceResult, error) {
	if rootDir == "" {
		rootDir = "."
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("invalid project root %s: %w", rootDir, err)
	}
	cleanRel := filepath.Clean(relPath)
	if filepath.IsAbs(cleanRel) || strings.HasPrefix(relPath, "/") || strings.HasPrefix(relPath, "\\") {
		return nil, fmt.Errorf("security violation: absolute paths are denied: %s", relPath)
	}

	fullPath := filepath.Clean(filepath.Join(absRoot, cleanRel))
	relToRoot, err := filepath.Rel(absRoot, fullPath)
	if err != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("security violation: directory traversal outside project root is denied: %s", relPath)
	}

	realRoot := absRoot
	if resolvedRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		realRoot = resolvedRoot
	}
	if resolvedTarget, err := filepath.EvalSymlinks(fullPath); err == nil {
		realRel, err := filepath.Rel(realRoot, resolvedTarget)
		if err != nil || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("security violation: symlink escapes project root: %s", relPath)
		}
	}

	file, err := os.Open(fullPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open file %s: %w", cleanRel, err)
	}
	defer file.Close()

	var lines []string
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed reading file %s: %w", cleanRel, err)
	}

	totalLines := len(lines)
	if totalLines == 0 {
		return &FileSliceResult{
			OK:          true,
			FilePath:    cleanRel,
			StartLine:   1,
			EndLine:     0,
			TotalLines:  0,
			Content:     "",
			ContentHash: ComputeContentHash(""),
		}, nil
	}

	if startLine <= 0 {
		startLine = 1
	}
	if endLine <= 0 || endLine > totalLines {
		endLine = totalLines
	}
	if startLine > endLine {
		startLine = endLine
	}

	var sb strings.Builder
	for i := startLine - 1; i < endLine; i++ {
		lineNum := i + 1
		sb.WriteString(fmt.Sprintf("%4d | %s\n", lineNum, lines[i]))
	}

	content := sb.String()
	return &FileSliceResult{
		OK:          true,
		FilePath:    cleanRel,
		StartLine:   startLine,
		EndLine:     endLine,
		TotalLines:  totalLines,
		Content:     content,
		ContentHash: ComputeContentHash(content),
	}, nil
}

func extractFilePath(loc string) string {
	if idx := strings.LastIndex(loc, ":"); idx > 0 {
		return loc[:idx]
	}
	return loc
}

func extractLineNum(loc string) int {
	if idx := strings.LastIndex(loc, ":"); idx > 0 {
		if n, err := strconv.Atoi(loc[idx+1:]); err == nil {
			return n
		}
	}
	return 1
}

func readSnippetAround(rootDir, relPath string, startLine, endLine, contextLines int) (string, error) {
	if startLine <= 0 {
		startLine = 1
	}
	if endLine < startLine {
		endLine = startLine
	}
	start := startLine - contextLines
	if start < 1 {
		start = 1
	}
	end := endLine + contextLines

	res, err := ReadFileSlice(rootDir, relPath, start, end)
	if err != nil {
		return "", err
	}
	return res.Content, nil
}
