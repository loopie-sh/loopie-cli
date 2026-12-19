package semanticv4

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var (
	// ScanExtensions matches source_inventory.py EXTENSIONS (v4.8 including .coffee and server-rendered HTML templates).
	ScanExtensions = map[string]bool{
		".vue": true, ".svelte": true, ".jsx": true, ".tsx": true,
		".html": true, ".htm": true, ".ejs": true, ".hbs": true,
		".njk": true, ".jinja": true, ".jinja2": true, ".twig": true, ".erb": true,
		".js": true, ".ts": true,
		".mjs": true, ".cjs": true, ".mts": true, ".cts": true,
		".astro": true, ".coffee": true,
	}

	// ServerTemplateExts lists HTML-compatible server-rendered template extensions.
	ServerTemplateExts = map[string]bool{
		".html": true, ".htm": true, ".ejs": true, ".hbs": true,
		".njk": true, ".jinja": true, ".jinja2": true, ".twig": true, ".erb": true,
	}

	testSpecFileRE = regexp.MustCompile(`\.(?:test|spec)\.[^.]+$`)

	// Signal definitions ordered deterministically to match source_inventory.py v4.8.
	signalOrder = []string{
		"native_control",
		"custom_component",
		"event_binding",
		"navigation",
		"interactive_attribute",
		"imperative_event",
		"library_control",
		"render_call",
		"ui_configuration",
		"htmx_action",
		"stimulus_binding",
		"turbo_attribute",
		"form_action",
	}

	signalRegexes = map[string]*regexp.Regexp{
		// Terminated by [\s/>] without lookahead; match end is trimmed by 1 byte to exclude terminator.
		"native_control":        regexp.MustCompile(`<(?:button|input|select|textarea|summary|a)[\s/>]`),
		"custom_component":      regexp.MustCompile(`<(?:[A-Z][\w.]*|[a-z][\w]*-[\w-]+)\b`),
		"event_binding":         regexp.MustCompile(`\b(?:on[A-Z]\w*|on(?:click|change|input|submit|keydown|pointerdown))\s*=|(?:@|v-on:|on:)[\w:.-]+(?:\.[\w.-]+)*\s*=`),
		"navigation":            regexp.MustCompile(`\b(?:href|to|routerLink)\s*=`),
		"interactive_attribute": regexp.MustCompile(`\b(?:role|tab[Ii]ndex|content[Ee]ditable)\s*=|\bv-model(?::[\w-]+)?(?:\.[\w-]+)*\s*=`),
		"imperative_event":      regexp.MustCompile(`\.addEventListener\s*\(|\.addEventListener\s+['"]|\.(?:on|bind)\s*\(\s*['"](?:click|change|input|keydown|pointerdown)\b|\.(?:on|bind)\s+['"](?:click|change|input|keydown|pointerdown)\b`),
		"library_control":       regexp.MustCompile(`\b(?:defaultControls|addControl|addControls)\s*\(|\bcontrols\s*:`),
		"render_call":           regexp.MustCompile(`\b(?:h|createElement|render)\s*\(`),
		"ui_configuration":      regexp.MustCompile(`\b(?:options|items|actions)\s*[:=]`),
		"htmx_action":           regexp.MustCompile(`\bhx-(?:get|post|put|patch|delete)\s*=`),
		"stimulus_binding":      regexp.MustCompile(`\bdata-(?:controller|action)\s*=`),
		"turbo_attribute":       regexp.MustCompile(`\bdata-turbo(?:-[\w-]+)?\s*=`),
		"form_action":           regexp.MustCompile(`<form\b[^>]*\baction\s*=`),
	}

	interactiveRenderRE = regexp.MustCompile(`(?i)^\s*(?:[\w.]*(?:Link|Button|Input|Select|Textarea|Checkbox|Radio|MenuItem)|["'](?:button|a|input|select|textarea|summary)["'])\s*[,)]`)

	// CONDITIONS without lookahead; trailing '<' or '(' on branch 4 is trimmed by 1 byte.
	conditionsRE = regexp.MustCompile(`\bv-(?:if|else-if|show)\s*=\s*(?:"[^"]*"|'[^']*')|(?:v-bind:|:)(?:show|open|visible)\s*=\s*(?:"[^"]*"|'[^']*')|\b(?:open|visible)\s*=\s*\{[^}\n]*\}|(?:&&|\?)\s*[<(]`)

	preCodeOpenRE  = regexp.MustCompile(`(?i)<(pre|code)\b[^>]*>`)
	preCloseRE     = regexp.MustCompile(`(?i)</pre\s*>`)
	codeCloseRE    = regexp.MustCompile(`(?i)</code\s*>`)
	appRouteRE     = regexp.MustCompile(`(?:^|/)(?:src/)?app/(.+?)/page\.(?:tsx|jsx|ts|js)$`)
	appRootRouteRE = regexp.MustCompile(`(?:^|/)(?:src/)?app/page\.(?:tsx|jsx|ts|js)$`)
	pagesRouteRE   = regexp.MustCompile(`(?:^|/)(?:src/)?pages/(.+?)(?:/index)?\.(?:tsx|jsx|ts|js)$`)
	nuxtRouteRE    = regexp.MustCompile(`(?:^|/)(?:src/)?pages/(.+?)(?:/index)?\.vue$`)
	svelteRouteRE  = regexp.MustCompile(`(?:^|/)src/routes(?:/(.+?))?/\+page\.(?:svelte|ts|js)$`)
	astroRouteRE   = regexp.MustCompile(`(?:^|/)src/pages/(.+?)(?:/index)?\.astro$`)

	reactRouterSignalRE = regexp.MustCompile(`\b(?:createBrowserRouter|createHashRouter|BrowserRouter|HashRouter|RouterProvider)\b`)
	hashRouterSignalRE  = regexp.MustCompile(`\b(?:createHashRouter|HashRouter|createWebHashHistory)\b|window\.location\.hash`)
	inlineHashRouteRE   = regexp.MustCompile(`["']((?:/?)#/[A-Za-z0-9_./:?=&%-]*)["']`)
	configRoutePathRE   = regexp.MustCompile(`\bpath\s*:\s*["']([^"'\n]+)["']`)

	h6ComponentExts = map[string]bool{
		".tsx": true, ".jsx": true, ".vue": true, ".svelte": true, ".astro": true,
	}
	h6HTMLExts = map[string]bool{
		".html": true, ".htm": true,
	}
)

// NormalizeRelPath converts a relative path to clean POSIX form with '/' separators
// and no leading "./" or Windows backslashes.
func NormalizeRelPath(p string) string {
	s := strings.ReplaceAll(p, `\`, "/")
	s = path.Clean(s)
	s = strings.TrimPrefix(s, "./")
	if s == "." {
		return ""
	}
	return s
}

// NormalizeText strips a leading UTF-8 BOM (0xEF 0xBB 0xBF) and normalizes CRLF/CR to LF.
// It never uses splitlines-style splitting on exotic Unicode line separators.
func NormalizeText(raw []byte) string {
	trimmed := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	s := string(trimmed)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

// DigestBytes returns the lowercase hex SHA-256 digest of raw bytes.
func DigestBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ComputeSourceTreeHash computes a deterministic SHA-256 hash over participating files.
// Files are sorted by normalized POSIX path so the result is invariant to filesystem walk order.
func ComputeSourceTreeHash(files []SourceFile) string {
	sorted := make([]SourceFile, len(files))
	copy(sorted, files)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Path < sorted[j].Path
	})
	h := sha256.New()
	for _, f := range sorted {
		h.Write([]byte(NormalizeRelPath(f.Path)))
		h.Write([]byte{0})
		h.Write([]byte(f.SHA256))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// WindowAround returns a bounded [a, b) rune-offset window containing [start, end)
// clipped to [lower, upper). If the hit itself >= limit, the full hit is preserved.
func WindowAround(start, end, limit, lower, upper int) (int, int) {
	if start < lower {
		start = lower
	}
	if end > upper {
		end = upper
	}
	if end < start {
		end = start
	}
	size := end - start
	if size >= limit {
		return start, end
	}
	room := limit - size
	before := minInt(start-lower, room/2)
	after := minInt(upper-end, room-before)
	before = minInt(start-lower, room-after)
	return start - before, end + after
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ScanInventory performs a deterministic static source inventory scan on root.
func ScanInventory(root string, opts ScanOptions) (*InventoryResult, error) {
	result, _, _, err := scanInventoryWithTexts(root, opts)
	return result, err
}

// scanInventoryWithTexts also returns the normalized texts and raw byte sizes of
// participating files so later stages can reuse them without re-reading disk.
func scanInventoryWithTexts(root string, opts ScanOptions) (*InventoryResult, map[string]string, map[string]int, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("semanticv4: resolve root: %w", err)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("semanticv4: eval root symlinks: %w", err)
	}
	info, err := os.Stat(realRoot)
	if err != nil || !info.IsDir() {
		return nil, nil, nil, fmt.Errorf("semanticv4: root must be an existing directory: %s", root)
	}

	evidenceChars := opts.EvidenceChars
	if evidenceChars <= 0 {
		evidenceChars = DefaultEvidenceChars
	}

	normalizedExcludes := make([]string, 0, len(opts.Excludes))
	for _, ex := range opts.Excludes {
		if filepath.IsAbs(ex) {
			return nil, nil, nil, fmt.Errorf("semanticv4: exclude must be a project-relative path: %s", ex)
		}
		clean := NormalizeRelPath(ex)
		if clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
			return nil, nil, nil, fmt.Errorf("semanticv4: exclude must not escape root: %s", ex)
		}
		if clean != "" {
			normalizedExcludes = append(normalizedExcludes, clean)
		}
	}

	prefilterEnabled := os.Getenv("T32_PREFILTER") != "0"
	if opts.Prefilter != nil {
		prefilterEnabled = *opts.Prefilter
	}

	var relPaths []string
	walkErr := filepath.WalkDir(realRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p == realRoot {
			return nil
		}
		name := d.Name()
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if SkipDirs[name] || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(realRoot, p)
		if relErr != nil {
			return nil
		}
		normRel := NormalizeRelPath(rel)
		if normRel == "" {
			return nil
		}
		relPaths = append(relPaths, normRel)
		return nil
	})
	if walkErr != nil {
		return nil, nil, nil, fmt.Errorf("semanticv4: walk root: %w", walkErr)
	}
	sort.Strings(relPaths)

	result := &InventoryResult{
		SchemaVersion:  InventorySchemaVersion,
		RulesVersion:   InventoryRulesVersion,
		Root:           filepath.ToSlash(realRoot),
		Excludes:       normalizedExcludes,
		EvidenceChars:  evidenceChars,
		Files:          []SourceFile{},
		Candidates:     []SignalCandidate{},
		ConditionHints: []ConditionHint{},
		Dropped:        []DroppedFile{},
		Routes:         []RouteCandidate{},
	}

	textsByPath := make(map[string]string)
	rawLenByPath := make(map[string]int)
	candidateFiles := make(map[string]bool)

	for _, rel := range relPaths {
		if isExcludedRel(rel, normalizedExcludes) {
			continue
		}
		base := path.Base(rel)
		ext := strings.ToLower(path.Ext(base))
		if !ScanExtensions[ext] {
			continue
		}
		if testSpecFileRE.MatchString(base) {
			continue
		}

		fullPath := filepath.Join(realRoot, filepath.FromSlash(rel))
		resolved, err := filepath.EvalSymlinks(fullPath)
		if err != nil {
			continue
		}
		if !isPathWithinRoot(realRoot, resolved) {
			return nil, nil, nil, fmt.Errorf("semanticv4: source outside root: %s", rel)
		}

		raw, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}

		if prefilterEnabled {
			keep, dropRule, dropStats := PrefilterBytes(rel, raw)
			if !keep {
				result.Dropped = append(result.Dropped, DroppedFile{
					Path:  rel,
					Rule:  dropRule,
					Stats: dropStats,
				})
				continue
			}
		}

		sha := DigestBytes(raw)
		source := NormalizeText(raw)
		lang := DetectFileLanguage(rel)

		result.Files = append(result.Files, SourceFile{
			Path:     rel,
			SHA256:   sha,
			Bytes:    len(raw),
			Language: lang,
		})
		textsByPath[rel] = source
		rawLenByPath[rel] = len(raw)

		ridx := NewRuneIndex(source)
		var preCodeSpans [][2]int
		if prefilterEnabled && (ext == ".html" || ext == ".htm") {
			preCodeSpans = findPreCodeSpans(source, ridx)
		}

		for _, kind := range signalOrder {
			rx := signalRegexes[kind]
			matches := rx.FindAllStringIndex(source, -1)
			for _, m := range matches {
				bStart, bEnd := m[0], m[1]
				if kind == "native_control" && bEnd > bStart {
					// Exclude the trailing terminator [\s/>] so match equals "<button" etc.
					bEnd--
				}
				rStart := ridx.ByteToRune(bStart)
				rEnd := ridx.ByteToRune(bEnd)
				if inAnySpan(rStart, preCodeSpans) {
					continue
				}

				line := ridx.LineAtRune(rStart)
				lineStart := ridx.LineStartRune(line)
				lineEnd := ridx.LineEndRune(line)
				wStart, wEnd := WindowAround(rStart, rEnd, evidenceChars, lineStart, maxInt(lineEnd, rEnd))
				ctx := ridx.SliceRunes(wStart, wEnd)
				ctxRunes := wEnd - wStart

				cand := SignalCandidate{
					CandidateID: makeCandidateID(rel, sha, rStart, kind),
					Path:        rel,
					SHA256:      sha,
					Line:        line,
					Offset:      rStart,
					Kind:        kind,
					Match:       source[bStart:bEnd],
					Context:     ctx,
				}
				if wStart > lineStart || wEnd < lineEnd {
					cand.ContextTruncated = true
					cand.ContextSpan = []int{wStart, wEnd}
					cand.LineChars = lineEnd - lineStart
				}
				if ctxRunes > evidenceChars {
					cand.ContextOverBudget = true
					cand.ContextChars = ctxRunes
				}
				if kind == "render_call" {
					ir := interactiveRenderRE.MatchString(source[bEnd:])
					cand.InteractiveRender = &ir
				}

				result.Candidates = append(result.Candidates, cand)
				candidateFiles[rel] = true
			}
		}

		condMatches := conditionsRE.FindAllStringIndex(source, -1)
		for _, m := range condMatches {
			bStart, bEnd := m[0], m[1]
			matched := source[bStart:bEnd]
			if (strings.HasPrefix(matched, "&&") || strings.HasPrefix(matched, "?")) &&
				(strings.HasSuffix(matched, "<") || strings.HasSuffix(matched, "(")) {
				bEnd--
			}
			rStart := ridx.ByteToRune(bStart)
			rEnd := ridx.ByteToRune(bEnd)
			if rEnd <= rStart {
				continue
			}
			startLine := ridx.LineAtRune(rStart)
			endLine := ridx.LineAtRune(rEnd - 1)
			spanStart := ridx.LineStartRune(startLine)
			spanEnd := maxInt(ridx.LineEndRune(endLine), rEnd)
			wStart, wEnd := WindowAround(rStart, rEnd, evidenceChars, spanStart, spanEnd)
			snippet := ridx.SliceRunes(wStart, wEnd)
			snippetRunes := wEnd - wStart

			hint := ConditionHint{
				Path:       rel,
				SHA256:     sha,
				Expression: source[bStart:bEnd],
				Offset:     rStart,
				StartLine:  startLine,
				EndLine:    endLine,
				Snippet:    snippet,
			}
			if wStart > spanStart || wEnd < spanEnd {
				hint.SnippetTruncated = true
				hint.SnippetSpan = []int{wStart, wEnd}
				hint.StartOffset = spanStart
				hint.EndOffset = spanEnd
			}
			if snippetRunes > evidenceChars {
				hint.SnippetOverBudget = true
				hint.SnippetChars = snippetRunes
			}
			result.ConditionHints = append(result.ConditionHints, hint)
		}
	}

	result.SourceTreeHash = ComputeSourceTreeHash(result.Files)
	result.ParticipatingCount = len(result.Files)
	result.DroppedCount = len(result.Dropped)
	result.CandidateFileCount = len(candidateFiles)

	routeFacts := buildRouteFacts(textsByPath)
	result.Frameworks = detectFrameworksWithFacts(result.Files, routeFacts)
	if len(result.Frameworks) > 0 {
		result.Framework = result.Frameworks[0]
	} else {
		result.Framework = FrameworkUnknown
	}
	result.Routes = discoverRoutesWithFacts(result.Files, routeFacts)
	result.H6Grade = DetectH6Grade(result, realRoot)

	return result, textsByPath, rawLenByPath, nil
}

// DetectFileLanguage determines the source language by file suffix, matching ast_index.parse_module.
func DetectFileLanguage(rel string) string {
	ext := strings.ToLower(path.Ext(rel))
	switch ext {
	case ".vue":
		return "vue"
	case ".astro":
		return "astro"
	case ".svelte":
		return "svelte"
	case ".html", ".htm", ".ejs", ".hbs", ".njk", ".jinja", ".jinja2", ".twig", ".erb":
		return "html"
	default:
		return "jsx"
	}
}

func isExcludedRel(rel string, excludes []string) bool {
	for _, ex := range excludes {
		if rel == ex || strings.HasPrefix(rel, ex+"/") {
			return true
		}
	}
	return false
}

func isPathWithinRoot(realRoot, target string) bool {
	rel, err := filepath.Rel(realRoot, target)
	if err != nil {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func makeCandidateID(rel, sha string, offset int, kind string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode([]any{rel, sha, offset, kind})
	payload := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	return "signal:" + DigestBytes(payload)
}

func findPreCodeSpans(source string, ridx *RuneIndex) [][2]int {
	var spans [][2]int
	pos := 0
	for pos < len(source) {
		loc := preCodeOpenRE.FindStringSubmatchIndex(source[pos:])
		if loc == nil {
			break
		}
		openStart := pos + loc[0]
		openEnd := pos + loc[1]
		tagName := strings.ToLower(source[pos+loc[2] : pos+loc[3]])
		closeRE := preCloseRE
		if tagName == "code" {
			closeRE = codeCloseRE
		}
		closeLoc := closeRE.FindStringIndex(source[openEnd:])
		if closeLoc == nil {
			pos = openEnd
			continue
		}
		closeEnd := openEnd + closeLoc[1]
		spans = append(spans, [2]int{ridx.ByteToRune(openStart), ridx.ByteToRune(closeEnd)})
		pos = closeEnd
	}
	return spans
}

func inAnySpan(off int, spans [][2]int) bool {
	for _, s := range spans {
		if off >= s[0] && off < s[1] {
			return true
		}
	}
	return false
}

// routeFileFacts caches per-file route/framework text signals so inventory,
// framework detection and route discovery scan each file body only once.
type routeFileFacts struct {
	reactRouter      bool
	hashRouter       bool
	inlineHash       []string
	angularComponent bool
	configSignal     bool
	configPaths      []string
}

func buildRouteFacts(texts map[string]string) map[string]*routeFileFacts {
	facts := make(map[string]*routeFileFacts, len(texts))
	for p, text := range texts {
		f := &routeFileFacts{
			reactRouter:      reactRouterSignalRE.MatchString(text),
			hashRouter:       hashRouterSignalRE.MatchString(text),
			angularComponent: strings.Contains(text, "@Component("),
		}
		for _, m := range inlineHashRouteRE.FindAllStringSubmatch(text, -1) {
			f.inlineHash = append(f.inlineHash, m[1])
		}
		if f.reactRouter || strings.Contains(text, "createRouter") || strings.Contains(text, "routes") {
			f.configSignal = true
			for _, m := range configRoutePathRE.FindAllStringSubmatch(text, -1) {
				f.configPaths = append(f.configPaths, m[1])
			}
		}
		facts[p] = f
	}
	return facts
}

// DetectFrameworks identifies frameworks present in the repository in deterministic priority order.
func DetectFrameworks(files []SourceFile, texts map[string]string) []FrameworkKind {
	return detectFrameworksWithFacts(files, buildRouteFacts(texts))
}

func detectFrameworksWithFacts(files []SourceFile, facts map[string]*routeFileFacts) []FrameworkKind {
	var found []FrameworkKind
	add := func(fw FrameworkKind) {
		for _, existing := range found {
			if existing == fw {
				return
			}
		}
		found = append(found, fw)
	}

	hasAppRouter := false
	hasPagesRouter := false
	hasNuxtPages := false
	hasVue := false
	hasSvelteKit := false
	hasSvelte := false
	hasAstroPages := false
	hasAstro := false
	hasAngular := false
	hasReactJSX := false
	hasReactRouter := false
	hasHashRouter := false
	hasHTML := false
	hasViteConfig := false
	hasNextConfig := false

	for _, f := range files {
		p := f.Path
		lower := strings.ToLower(p)
		ext := path.Ext(lower)
		if strings.HasSuffix(lower, ".d.ts") {
			continue
		}
		baseName := path.Base(lower)
		if strings.HasPrefix(baseName, "vite.config.") {
			hasViteConfig = true
		}
		if strings.HasPrefix(baseName, "next.config.") {
			hasNextConfig = true
		}
		if appRouteRE.MatchString(p) || appRootRouteRE.MatchString(p) {
			hasAppRouter = true
		}
		if m := pagesRouteRE.FindStringSubmatch(p); m != nil &&
			m[1] != "_app" && m[1] != "_document" {
			hasPagesRouter = true
		}
		if nuxtRouteRE.MatchString(p) {
			hasNuxtPages = true
		}
		if ext == ".vue" {
			hasVue = true
		}
		if svelteRouteRE.MatchString(p) {
			hasSvelteKit = true
		}
		if ext == ".svelte" {
			hasSvelte = true
		}
		if astroRouteRE.MatchString(p) {
			hasAstroPages = true
		}
		if ext == ".astro" {
			hasAstro = true
		}
		if strings.HasSuffix(lower, ".component.html") || strings.HasSuffix(lower, ".component.ts") {
			hasAngular = true
		}
		if ext == ".tsx" || ext == ".jsx" {
			hasReactJSX = true
		}
		if ServerTemplateExts[ext] {
			hasHTML = true
		}

		if rf := facts[p]; rf != nil {
			if rf.reactRouter {
				hasReactRouter = true
			}
			if rf.hashRouter || len(rf.inlineHash) > 0 {
				hasHashRouter = true
			}
			if rf.angularComponent {
				hasAngular = true
			}
		}
	}

	// Evidence-driven priority order (blueprint_2A.md §2.3.3), refined with vite.config.* / next.config.*
	// so Vite+React SPAs containing src/pages/*.tsx are not misclassified as Next.js Pages Router.
	if hasViteConfig && !hasNextConfig {
		hasPagesRouter = false
	}
	if hasAppRouter {
		add(FrameworkNextAppRouter)
	}
	if hasPagesRouter {
		add(FrameworkNextPagesRouter)
	}
	if hasNuxtPages {
		add(FrameworkNuxt)
	} else if hasVue {
		add(FrameworkVue)
	}
	if hasSvelteKit {
		add(FrameworkSvelteKit)
	} else if hasSvelte {
		add(FrameworkSvelte)
	}
	if hasAstroPages || hasAstro {
		add(FrameworkAstro)
	}
	if hasAngular {
		add(FrameworkAngular)
	}
	if hasReactRouter || (hasReactJSX && !hasAppRouter && !hasPagesRouter) || (hasViteConfig && !hasNextConfig && hasReactJSX) {
		add(FrameworkViteReact)
	}
	if hasHashRouter {
		add(FrameworkHashRouter)
	}
	if hasHTML && len(found) == 0 {
		add(FrameworkPlainHTML)
	}
	return found
}

// NormalizeRoutePath normalizes a route URL path while STRICTLY preserving hash routes (#).
// Examples:
//   - "/#/settings"     -> "/#/settings"
//   - "#/settings/"     -> "/#/settings"
//   - "/#/settings?a=1" -> "/#/settings"
//   - "/users/"         -> "/users"
//   - ""                -> "/"
func NormalizeRoutePath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "/"
	}
	// Strip scheme+host if a full URL was passed.
	if idx := strings.Index(s, "://"); idx >= 0 {
		rest := s[idx+3:]
		if slash := strings.Index(rest, "/"); slash >= 0 {
			s = rest[slash:]
		} else {
			s = "/"
		}
	}

	// Handle hash route explicitly so '#' is NEVER truncated!
	if hashIdx := strings.Index(s, "#"); hashIdx >= 0 {
		before := s[:hashIdx]
		after := s[hashIdx+1:]
		// Strip query params from the hash fragment and pre-hash path.
		if q := strings.Index(before, "?"); q >= 0 {
			before = before[:q]
		}
		if q := strings.Index(after, "?"); q >= 0 {
			after = after[:q]
		}
		before = strings.TrimSpace(before)
		if before == "" {
			before = "/"
		} else if !strings.HasPrefix(before, "/") {
			before = "/" + before
		}
		if len(before) > 1 {
			before = strings.TrimRight(before, "/")
		}
		after = strings.TrimSpace(after)
		if after == "" {
			return before
		}
		if !strings.HasPrefix(after, "/") {
			after = "/" + after
		}
		if len(after) > 1 {
			after = strings.TrimRight(after, "/")
		}
		if before == "/" {
			return "/#" + after
		}
		return before + "#" + after
	}

	// Non-hash route: strip query string only.
	if q := strings.Index(s, "?"); q >= 0 {
		s = s[:q]
	}
	if !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	// Collapse redundant slashes without touching protocol (already stripped).
	for strings.Contains(s, "//") {
		s = strings.ReplaceAll(s, "//", "/")
	}
	if len(s) > 1 {
		s = strings.TrimRight(s, "/")
	}
	return s
}

// RouteDirs collects real App/Pages Router directory patterns from repository file paths,
// matching source_inventory.py route_dirs().
func RouteDirs(files []string) []string {
	dirSet := make(map[string]bool)
	for _, rel := range files {
		norm := NormalizeRelPath(rel)
		if norm == "" || strings.HasSuffix(strings.ToLower(norm), ".d.ts") {
			continue
		}
		if m := appRouteRE.FindStringSubmatch(norm); m != nil {
			dirSet[m[1]] = true
		}
		if m := pagesRouteRE.FindStringSubmatch(norm); m != nil {
			seg := m[1]
			if seg != "_app" && seg != "_document" && seg != "index" {
				dirSet[seg] = true
			}
		}
	}
	out := make([]string, 0, len(dirSet))
	for d := range dirSet {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// DiscoverRoutes extracts file-based and inline/hash route candidates deterministically.
func DiscoverRoutes(files []SourceFile, texts map[string]string) []RouteCandidate {
	return discoverRoutesWithFacts(files, buildRouteFacts(texts))
}

func discoverRoutesWithFacts(files []SourceFile, facts map[string]*routeFileFacts) []RouteCandidate {
	seen := make(map[string]bool)
	var routes []RouteCandidate

	addRoute := func(rc RouteCandidate) {
		rc.Path = NormalizeRoutePath(rc.Path)
		rc.IsHashRoute = strings.Contains(rc.Path, "#")
		key := rc.Path + "\x00" + rc.EntryFile
		if seen[key] {
			return
		}
		seen[key] = true
		routes = append(routes, rc)
	}

	for _, f := range files {
		p := f.Path
		lower := strings.ToLower(p)
		if strings.HasSuffix(lower, ".d.ts") {
			continue
		}

		addFileRoute := func(routePath, routerType string, fw FrameworkKind, confidence string) {
			addRoute(RouteCandidate{Path: routePath, EntryFile: p, Framework: fw, RouterType: routerType, Confidence: confidence})
		}

		// 1. Next.js App Router
		if appRootRouteRE.MatchString(p) {
			addFileRoute("/", "nextjs-app-router", FrameworkNextAppRouter, "high")
		} else if m := appRouteRE.FindStringSubmatch(p); m != nil {
			addFileRoute(cleanAppRouterSegments(m[1]), "nextjs-app-router", FrameworkNextAppRouter, "high")
		}

		// 2. Next.js Pages Router
		if m := pagesRouteRE.FindStringSubmatch(p); m != nil {
			seg := m[1]
			if !strings.HasPrefix(seg, "_") && seg != "_app" && seg != "_document" {
				routePath := "/" + seg
				if seg == "index" {
					routePath = "/"
				}
				addFileRoute(routePath, "nextjs-pages-router", FrameworkNextPagesRouter, "high")
			}
		}

		// 3. Nuxt / Vue file-based routing
		if m := nuxtRouteRE.FindStringSubmatch(p); m != nil {
			seg := m[1]
			routePath := "/" + seg
			if seg == "index" {
				routePath = "/"
			}
			addFileRoute(routePath, "nuxt-pages", FrameworkNuxt, "high")
		}

		// 4. SvelteKit file-based routing
		if m := svelteRouteRE.FindStringSubmatch(p); m != nil {
			routePath := cleanAppRouterSegments(m[1])
			addFileRoute(routePath, "sveltekit-routes", FrameworkSvelteKit, "high")
		}

		// 5. Astro file-based routing
		if m := astroRouteRE.FindStringSubmatch(p); m != nil {
			seg := m[1]
			routePath := "/" + seg
			if seg == "index" {
				routePath = "/"
			}
			addFileRoute(routePath, "astro-pages", FrameworkAstro, "high")
		}

		// 6. Plain HTML / server-rendered template pages
		ext := path.Ext(lower)
		if ServerTemplateExts[ext] && !strings.HasSuffix(lower, ".component.html") {
			routePath := "/" + p
			if lower == "index.html" || lower == "index.htm" || strings.HasSuffix(lower, "/index.html") {
				dir := path.Dir(p)
				if dir == "." {
					routePath = "/"
				} else {
					routePath = "/" + dir
				}
			}
			addFileRoute(routePath, "html-page", FrameworkPlainHTML, "medium")
		}

		// 7. Inline hash routes and SPA router config paths
		if rf := facts[p]; rf != nil {
			for _, route := range rf.inlineHash {
				addRoute(RouteCandidate{
					Path:        route,
					EntryFile:   p,
					Framework:   FrameworkHashRouter,
					RouterType:  "hash-router",
					IsHashRoute: true,
					Confidence:  "medium",
				})
			}
			if rf.configSignal {
				for _, candidate := range rf.configPaths {
					candidate = strings.TrimSpace(candidate)
					if candidate == "" || candidate == "*" || strings.HasPrefix(candidate, "http") {
						continue
					}
					if strings.HasPrefix(candidate, "/") || strings.HasPrefix(candidate, "#/") {
						routerType := "spa-config"
						fw := FrameworkViteReact
						if strings.Contains(candidate, "#") {
							routerType = "hash-router"
							fw = FrameworkHashRouter
						}
						addRoute(RouteCandidate{
							Path:       candidate,
							EntryFile:  p,
							Framework:  fw,
							RouterType: routerType,
							Confidence: "medium",
						})
					}
				}
			}
		}
	}

	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Path != routes[j].Path {
			return routes[i].Path < routes[j].Path
		}
		return routes[i].EntryFile < routes[j].EntryFile
	})
	return routes
}

// cleanAppRouterSegments strips Next.js / SvelteKit route groups "(group)" and parallel slots "@slot".
func cleanAppRouterSegments(raw string) string {
	if raw == "" {
		return "/"
	}
	parts := strings.Split(raw, "/")
	var kept []string
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		if (strings.HasPrefix(seg, "(") && strings.HasSuffix(seg, ")")) || strings.HasPrefix(seg, "@") {
			continue
		}
		kept = append(kept, seg)
	}
	if len(kept) == 0 {
		return "/"
	}
	return "/" + strings.Join(kept, "/")
}

// DetectH6Grade implements source_inventory.py detect_h6_grade (A / B / C).
func DetectH6Grade(inv *InventoryResult, root string) string {
	if inv == nil {
		return "A"
	}
	hasComponents := false
	for _, f := range inv.Files {
		if h6ComponentExts[strings.ToLower(path.Ext(f.Path))] {
			hasComponents = true
			break
		}
	}
	hasPkgJSON := false
	if root != "" {
		if info, err := os.Stat(filepath.Join(root, "package.json")); err == nil && !info.IsDir() {
			hasPkgJSON = true
		}
	}
	inlineEvents := 0
	for _, cand := range inv.Candidates {
		if cand.Kind == "event_binding" && h6HTMLExts[strings.ToLower(path.Ext(cand.Path))] {
			inlineEvents++
		}
	}
	if hasComponents && inlineEvents > 0 {
		return "C"
	}
	if hasComponents {
		return "A"
	}
	if !hasPkgJSON {
		return "B"
	}
	if inlineEvents > 0 {
		return "C"
	}
	return "A"
}
