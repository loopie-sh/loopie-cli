package agentproto

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/loopie/cli/pkg/evidence"
)

const (
	contextSummarySchemaVersion    = 1
	maxContextSummaryFileBytes     = 1_500_000
	maxContextSummaryFiles         = 400
	maxContextSummaryArrayBody     = 20_000
	maxContextSummaryItems         = 5
	maxContextSummaryArraysPerFile = 12
)

var (
	contextSummaryExts = map[string]bool{
		".html": true, ".htm": true, ".vue": true, ".svelte": true,
		".jsx": true, ".tsx": true, ".astro": true,
	}

	ctxHTMLCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
	ctxTagARe        = regexp.MustCompile(`(?i)<a\b[^>]*?\bhref\s*=\s*["'][^"']*["']`)
	ctxTagInputRe    = regexp.MustCompile(`(?i)<input\b[^>]*>`)
	ctxHiddenInputRe = regexp.MustCompile(`(?i)<input\b[^>]*\btype\s*=\s*["']hidden["']`)
	ctxTagSelectRe   = regexp.MustCompile(`(?i)<select\b`)
	ctxTagTextareaRe = regexp.MustCompile(`(?i)<textarea\b`)
	ctxLiteralArrRe  = regexp.MustCompile(`\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*\[`)
)

// ContextSummaryLiteralArray describes one statically parseable literal array in source.
type ContextSummaryLiteralArray struct {
	Name       string   `json:"name"`
	Length     int      `json:"length"`
	FirstItems []string `json:"first_items,omitempty"`
	HasSpread  bool     `json:"has_spread"`
	Line       int      `json:"line"`
	Basis      string   `json:"basis"`
}

// ContextSummaryPage summarizes objective static facts for one route/page.
type ContextSummaryPage struct {
	RoutePath       string   `json:"route_path"`
	RouteName       string   `json:"route_name,omitempty"`
	EntryFile       string   `json:"entry_file,omitempty"`
	ControlCount    int      `json:"control_count"`
	GapCount        int      `json:"gap_count"`
	SourceFileCount int      `json:"source_file_count"`
	SourceFiles     []string `json:"source_files,omitempty"`
}

// ContextSummaryFile summarizes objective static element counts for one source file.
type ContextSummaryFile struct {
	Path          string                       `json:"path"`
	Links         int                          `json:"links"`
	FormControls  int                          `json:"form_controls"`
	LiteralArrays []ContextSummaryLiteralArray `json:"literal_arrays,omitempty"`
	Basis         string                       `json:"basis"`
}

// ContextSummaryTotals aggregates project-wide verifiable static counts.
type ContextSummaryTotals struct {
	RouteCount      int `json:"route_count"`
	PageCount       int `json:"page_count"`
	SourceFileCount int `json:"source_file_count"`
	ControlCount    int `json:"control_count"`
	GapCount        int `json:"gap_count"`
}

// ContextSummary is the objective static context bundle attached to semantic tasks
// (Context not Control: supply provable facts without guessing layout or runtime counts).
type ContextSummary struct {
	SchemaVersion int                  `json:"schema_version"`
	Basis         string               `json:"basis"`
	Totals        ContextSummaryTotals `json:"totals"`
	Pages         []ContextSummaryPage `json:"pages"`
	Files         []ContextSummaryFile `json:"files"`
	Notes         []string             `json:"notes"`
}

// BuildContextSummary builds an objective static context summary from rootDir and EvidenceIndex.
func BuildContextSummary(rootDir string, idx *evidence.EvidenceIndex) *ContextSummary {
	summary := &ContextSummary{
		SchemaVersion: contextSummarySchemaVersion,
		Basis:         "static source text only; no rendering, no guessing",
		Pages:         []ContextSummaryPage{},
		Files:         []ContextSummaryFile{},
		Notes: []string{
			"control_count and gap_count are static candidate counts from source code, not runtime rendered totals.",
			"links and form_controls are counted by source tag occurrences; loop-rendered items (v-for / .map / {#each}) are counted once in source.",
			"literal_arrays only includes statically parseable const/let/var arrays; unparseable arrays are omitted rather than guessed.",
			"This summary contains no spatial layout directions (top/bottom/left/right)—do not guess positions without screenshots or runtime coordinates.",
		},
	}

	ctrlByRoute := map[string]int{}
	gapByRoute := map[string]int{}
	filesByRoute := map[string]map[string]bool{}
	discoveredFiles := map[string]bool{}

	addRouteFile := func(routePath, file string) {
		file = filepath.ToSlash(strings.TrimSpace(file))
		if file == "" || file == "." {
			return
		}
		if filesByRoute[routePath] == nil {
			filesByRoute[routePath] = map[string]bool{}
		}
		filesByRoute[routePath][file] = true
		if contextSummaryExts[strings.ToLower(filepath.Ext(file))] {
			discoveredFiles[file] = true
		}
	}

	if idx != nil {
		summary.Totals.RouteCount = len(idx.Routes)
		summary.Totals.ControlCount = len(idx.Controls)
		summary.Totals.GapCount = len(idx.Gaps)

		for _, ctrl := range idx.Controls {
			ctrlByRoute[ctrl.RoutePath]++
			f, _, _ := splitSourceLoc(ctrl.SourceLoc)
			addRouteFile(ctrl.RoutePath, f)
		}
		for _, gap := range idx.Gaps {
			gapByRoute[gap.RoutePath]++
			f, _, _ := splitSourceLoc(gap.SourceLoc)
			addRouteFile(gap.RoutePath, f)
		}
		for _, comp := range idx.Components {
			addRouteFile(comp.RoutePath, comp.FilePath)
		}

		seenRoutes := map[string]bool{}
		for _, route := range idx.Routes {
			if route.RoutePath == "" {
				continue
			}
			entry := filepath.ToSlash(strings.TrimSpace(route.FilePath))
			addRouteFile(route.RoutePath, entry)
			if seenRoutes[route.RoutePath] {
				continue
			}
			seenRoutes[route.RoutePath] = true
			srcFiles := sortedBoolKeys(filesByRoute[route.RoutePath])
			summary.Pages = append(summary.Pages, ContextSummaryPage{
				RoutePath:       route.RoutePath,
				RouteName:       route.RouteName,
				EntryFile:       entry,
				ControlCount:    ctrlByRoute[route.RoutePath],
				GapCount:        gapByRoute[route.RoutePath],
				SourceFileCount: len(srcFiles),
				SourceFiles:     srcFiles,
			})
		}
		sort.Slice(summary.Pages, func(i, j int) bool {
			return summary.Pages[i].RoutePath < summary.Pages[j].RoutePath
		})
	}

	if strings.TrimSpace(rootDir) != "" {
		_ = filepath.WalkDir(rootDir, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if entry.IsDir() {
				if semanticSourceSkipDirs[entry.Name()] {
					return filepath.SkipDir
				}
				return nil
			}
			if !contextSummaryExts[strings.ToLower(filepath.Ext(entry.Name()))] {
				return nil
			}
			rel, relErr := filepath.Rel(rootDir, path)
			if relErr != nil {
				return nil
			}
			discoveredFiles[filepath.ToSlash(rel)] = true
			if len(discoveredFiles) >= maxContextSummaryFiles {
				return filepath.SkipAll
			}
			return nil
		})
	}

	allFiles := sortedBoolKeys(discoveredFiles)
	if len(allFiles) > maxContextSummaryFiles {
		allFiles = allFiles[:maxContextSummaryFiles]
	}
	for _, rel := range allFiles {
		if strings.TrimSpace(rootDir) == "" {
			break
		}
		if facts, ok := extractFileFacts(rootDir, rel); ok {
			summary.Files = append(summary.Files, facts)
		}
	}

	summary.Totals.PageCount = len(summary.Pages)
	if len(summary.Files) > 0 {
		summary.Totals.SourceFileCount = len(summary.Files)
	} else {
		summary.Totals.SourceFileCount = len(allFiles)
	}
	return summary
}

func extractFileFacts(rootDir, relPath string) (ContextSummaryFile, bool) {
	_, abs, err := resolveProjectPath(rootDir, relPath)
	if err != nil {
		return ContextSummaryFile{}, false
	}
	raw, err := os.ReadFile(abs)
	if err != nil || len(raw) > maxContextSummaryFileBytes {
		return ContextSummaryFile{}, false
	}
	text := strings.TrimPrefix(string(raw), "\xef\xbb\xbf")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	cleaned := ctxHTMLCommentRe.ReplaceAllString(text, " ")

	links := len(ctxTagARe.FindAllStringIndex(cleaned, -1))
	inputs := ctxTagInputRe.FindAllString(cleaned, -1)
	visibleInputs := 0
	for _, inp := range inputs {
		if !ctxHiddenInputRe.MatchString(inp) {
			visibleInputs++
		}
	}
	formControls := visibleInputs + len(ctxTagSelectRe.FindAllStringIndex(cleaned, -1)) + len(ctxTagTextareaRe.FindAllStringIndex(cleaned, -1))

	return ContextSummaryFile{
		Path:          filepath.ToSlash(relPath),
		Links:         links,
		FormControls:  formControls,
		LiteralArrays: extractLiteralArrays(cleaned),
		Basis:         "<a href> and <input|select|textarea> (excluding hidden) counted by source tag occurrences; loop-rendered tags count once",
	}, true
}

func extractLiteralArrays(text string) []ContextSummaryLiteralArray {
	matches := ctxLiteralArrRe.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return nil
	}
	var found []ContextSummaryLiteralArray
	seen := map[int]bool{}
	for _, m := range matches {
		name := text[m[2]:m[3]]
		openIdx := m[1] - 1
		if seen[openIdx] {
			continue
		}
		seen[openIdx] = true

		body, ok := sliceBracketBody(text, openIdx)
		if !ok || len(body) > maxContextSummaryArrayBody {
			continue
		}
		length, hasSpread := countArrayItems(body)
		chunks := splitArrayItems(body)
		var items []string
		for _, chunk := range chunks {
			if s, ok := firstStringLiteral(chunk); ok && s != "" {
				items = append(items, s)
				if len(items) >= maxContextSummaryItems {
					break
				}
			}
		}
		line := strings.Count(text[:m[0]], "\n") + 1
		found = append(found, ContextSummaryLiteralArray{
			Name:       name,
			Length:     length,
			FirstItems: items,
			HasSpread:  hasSpread,
			Line:       line,
			Basis:      "static array literal; length counts top-level items",
		})
		if len(found) >= maxContextSummaryArraysPerFile {
			break
		}
	}
	return found
}

func sliceBracketBody(text string, start int) (string, bool) {
	if start < 0 || start >= len(text) || text[start] != '[' {
		return "", false
	}
	depth := 0
	var quote byte
	for i := start; i < len(text); i++ {
		if i-start > maxContextSummaryArrayBody {
			return "", false
		}
		ch := text[i]
		if quote != 0 {
			if ch == '\\' {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"', '`':
			quote = ch
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return text[start+1 : i], true
			}
		}
	}
	return "", false
}

func countArrayItems(body string) (int, bool) {
	if strings.TrimSpace(body) == "" {
		return 0, false
	}
	depth := 0
	count := 0
	hasSpread := false
	var quote byte
	for i := 0; i < len(body); i++ {
		ch := body[i]
		if quote != 0 {
			if ch == '\\' {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"', '`':
			quote = ch
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case '.':
			if i+2 < len(body) && body[i+1] == '.' && body[i+2] == '.' {
				hasSpread = true
			}
		case ',':
			if depth == 0 {
				count++
			}
		}
	}
	if strings.HasSuffix(strings.TrimRight(body, " \t\r\n"), ",") {
		return count, hasSpread
	}
	return count + 1, hasSpread
}

func splitArrayItems(body string) []string {
	var items []string
	depth := 0
	var quote byte
	start := 0
	for i := 0; i < len(body); i++ {
		ch := body[i]
		if quote != 0 {
			if ch == '\\' {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"', '`':
			quote = ch
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				items = append(items, body[start:i])
				start = i + 1
			}
		}
	}
	tail := body[start:]
	if strings.TrimSpace(tail) != "" {
		items = append(items, tail)
	}
	return items
}

func firstStringLiteral(item string) (string, bool) {
	for i := 0; i < len(item); i++ {
		ch := item[i]
		if ch != '\'' && ch != '"' {
			continue
		}
		quote := ch
		var sb strings.Builder
		for j := i + 1; j < len(item); j++ {
			c := item[j]
			if c == '\\' && j+1 < len(item) {
				sb.WriteByte(c)
				sb.WriteByte(item[j+1])
				j++
				continue
			}
			if c == quote {
				return sb.String(), true
			}
			sb.WriteByte(c)
		}
		return "", false
	}
	return "", false
}

func sortedBoolKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var semanticSourceSkipDirs = map[string]bool{
	"node_modules": true, ".git": true, "dist": true, "build": true, ".next": true,
	".nuxt": true, "coverage": true, "out": true, "vendor": true, ".loopie": true,
	"__pycache__": true, ".venv": true, ".cache": true, ".test_artifacts": true,
}

func splitSourceLoc(loc string) (string, int, bool) {
	loc = strings.TrimSpace(loc)
	idx := strings.LastIndex(loc, ":")
	if idx > 0 {
		if n, err := strconv.Atoi(loc[idx+1:]); err == nil && n > 0 {
			return strings.TrimSpace(loc[:idx]), n, true
		}
	}
	return loc, 0, false
}

func resolveProjectPath(root, raw string) (string, string, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", "", fmt.Errorf("invalid project root")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", fmt.Errorf("empty source path")
	}
	candidate := filepath.FromSlash(raw)
	if filepath.IsAbs(candidate) {
		candidate = filepath.Clean(candidate)
	} else {
		candidate = filepath.Clean(filepath.Join(rootAbs, candidate))
	}
	rel, err := filepath.Rel(rootAbs, candidate)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("source path escapes or matches project root: %s", raw)
	}
	realRoot := rootAbs
	if resolvedRoot, err := filepath.EvalSymlinks(rootAbs); err == nil {
		realRoot = resolvedRoot
	}
	if resolvedCandidate, err := filepath.EvalSymlinks(candidate); err == nil {
		realRel, err := filepath.Rel(realRoot, resolvedCandidate)
		if err != nil || realRel == "." || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) {
			return "", "", fmt.Errorf("source path symlink escapes project root: %s", raw)
		}
	}
	return filepath.ToSlash(rel), candidate, nil
}
