package semanticv4

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var (
	astResolveSuffixes = []string{
		"", ".tsx", ".jsx", ".ts", ".js", ".mts", ".cts", ".mjs", ".cjs", ".vue", ".astro", ".svelte",
	}

	astSourceSuffixes = map[string]bool{
		".tsx": true, ".jsx": true, ".ts": true, ".mts": true, ".cts": true,
		".js": true, ".mjs": true, ".cjs": true, ".vue": true, ".astro": true, ".svelte": true,
	}

	pascalIdentRE  = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)
	handlerIdentRE = regexp.MustCompile(`^(?:handle[A-Z]|on[A-Z])`)

	// Script extraction for SFCs
	astroFrontmatterRE  = regexp.MustCompile(`(?s)\A[ \t]*---[ \t]*\n([\s\S]*?)\n[ \t]*---[ \t]*(?:\n|\z)`)
	trailingCommaJSONRE = regexp.MustCompile(`,(\s*[}\]])`)

	// Import / Export / Re-export patterns (executed on comment-stripped JS/TS script)
	importFromRE     = regexp.MustCompile(`(?m)\bimport\s+(type\s+)?([\s\S]*?)\s+from\s+['"]([^'"\n]+)['"]`)
	importSideEffRE  = regexp.MustCompile(`(?m)^\s*import\s+['"]([^'"\n]+)['"]`)
	requireCallRE    = regexp.MustCompile(`(?m)\b(?:const|let|var)\s+(\{[^}]+\}|[A-Za-z_$][\w$]*)\s*=\s*require\s*\(\s*['"]([^'"\n]+)['"]\s*\)`)
	dynamicImportRE  = regexp.MustCompile(`\bimport\s*\(\s*['"]([^'"\n]+)['"]\s*\)`)
	reexportStarRE   = regexp.MustCompile(`(?m)\bexport\s+\*\s+(?:as\s+([A-Za-z_$][\w$]*)\s+)?from\s+['"]([^'"\n]+)['"]`)
	reexportNamedRE  = regexp.MustCompile(`(?m)\bexport\s+(?:type\s+)?\{([^}]+)\}\s+from\s+['"]([^'"\n]+)['"]`)
	exportNamedRE    = regexp.MustCompile(`(?m)\bexport\s+(?:type\s+)?\{([^}]+)\}\s*(?:;|$|\n)`)
	exportDefaultRE  = regexp.MustCompile(`(?m)\bexport\s+default\s+(?:async\s+)?(?:function\s+([A-Za-z_$][\w$]*)|class\s+([A-Za-z_$][\w$]*)|([A-Za-z_$][\w$]*))`)
	funcDeclRE       = regexp.MustCompile(`(?m)^[ \t]*(export\s+(?:default\s+)?)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)\s*(?:<[^>]*>)?\s*\(([^)]*)\)`)
	classDeclRE      = regexp.MustCompile(`(?m)^[ \t]*(export\s+(?:default\s+)?)?class\s+([A-Za-z_$][\w$]*)`)
	arrowConstDeclRE = regexp.MustCompile(`(?m)^[ \t]*(export\s+)?(?:const|let|var)\s+([A-Za-z_$][\w$]*)(?:\s*:\s*[^=\n]+)?\s*=\s*(?:async\s+)?(?:\(([^)]*)\)|([A-Za-z_$][\w$]*))\s*(?::\s*[^=\n]+)?=>`)
	namedExprDeclRE  = regexp.MustCompile(`(?m)^[ \t]*(export\s+)?(?:const|let|var)\s+([A-Z][A-Za-z0-9_$]*)\s*=\s*(?:React\.)?(?:memo|forwardRef|lazy|styled)\b`)
	svelteAliasRE    = regexp.MustCompile(`['"]([^'"\n]+)['"]\s*:\s*['"]([^'"\n]+)['"]`)
)

// ParseModuleIndex parses a single frontend source file into lightweight deterministic structural facts.
func ParseModuleIndex(relPath, text string, maxBytes int) *ASTFileIndex {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxASTFileBytes
	}
	normRel := NormalizeRelPath(relPath)
	lang := DetectFileLanguage(normRel)
	size := len(text)

	idx := &ASTFileIndex{
		Path:     normRel,
		Language: lang,
		Bytes:    size,
	}
	if size > maxBytes {
		idx.TooLarge = true
		return idx
	}

	normText := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	maxLine := 0
	for _, line := range strings.Split(normText, "\n") {
		if rc := utf8.RuneCountInString(line); rc > maxLine {
			maxLine = rc
		}
	}
	idx.MaxLineChars = maxLine
	if maxLine >= GeneratedLineCharsThreshold {
		idx.Generated = true
	}

	scriptText, baseLineOffset := extractScriptSource(lang, normText)
	if strings.TrimSpace(scriptText) == "" {
		idx.Parsed = true
		return idx
	}

	cleaned := StripComments(scriptText)
	ridx := NewRuneIndex(cleaned)

	idx.Imports = parseImports(cleaned, ridx, baseLineOffset)
	idx.Reexports = parseReexports(cleaned, ridx, baseLineOffset)
	idx.Exports = parseExports(cleaned, ridx, baseLineOffset)
	defs, handlers := parseDefinitionsAndHandlers(cleaned, ridx, baseLineOffset)
	idx.Definitions = defs
	idx.Handlers = handlers
	idx.Parsed = true
	return idx
}

func extractScriptSource(lang, normText string) (string, int) {
	switch lang {
	case "vue", "svelte":
		matches := markupScriptRE.FindAllStringSubmatchIndex(normText, -1)
		if len(matches) == 0 {
			return "", 0
		}
		var parts []string
		firstLineOffset := 0
		for i, loc := range matches {
			contentStart, contentEnd := loc[2], loc[3]
			if i == 0 {
				firstLineOffset = strings.Count(normText[:contentStart], "\n")
			}
			parts = append(parts, normText[contentStart:contentEnd])
		}
		return strings.Join(parts, "\n"), firstLineOffset
	case "astro":
		if m := astroFrontmatterRE.FindStringSubmatchIndex(normText); m != nil {
			contentStart, contentEnd := m[2], m[3]
			return normText[contentStart:contentEnd], strings.Count(normText[:contentStart], "\n")
		}
		return "", 0
	case "html":
		return "", 0
	default:
		return normText, 0
	}
}

func parseImports(cleaned string, ridx *RuneIndex, lineOffset int) []ImportBinding {
	var out []ImportBinding

	// ES module `import ... from '...'`
	for _, loc := range importFromRE.FindAllStringSubmatchIndex(cleaned, -1) {
		line := ridx.LineAtRune(ridx.ByteToRune(loc[0])) + lineOffset
		isType := loc[2] >= 0 && loc[3] > loc[2]
		clause := strings.TrimSpace(cleaned[loc[4]:loc[5]])
		mod := cleaned[loc[6]:loc[7]]
		out = append(out, parseImportClause(clause, mod, line, isType)...)
	}

	// Side-effect `import '...'`
	for _, loc := range importSideEffRE.FindAllStringSubmatchIndex(cleaned, -1) {
		line := ridx.LineAtRune(ridx.ByteToRune(loc[0])) + lineOffset
		mod := cleaned[loc[2]:loc[3]]
		out = append(out, ImportBinding{
			Module: mod,
			Kind:   "side_effect",
			Line:   line,
		})
	}

	// CommonJS `const X = require('...')`
	for _, loc := range requireCallRE.FindAllStringSubmatchIndex(cleaned, -1) {
		line := ridx.LineAtRune(ridx.ByteToRune(loc[0])) + lineOffset
		lhs := strings.TrimSpace(cleaned[loc[2]:loc[3]])
		mod := cleaned[loc[4]:loc[5]]
		if strings.HasPrefix(lhs, "{") && strings.HasSuffix(lhs, "}") {
			inner := lhs[1 : len(lhs)-1]
			for _, item := range strings.Split(inner, ",") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				imported, local := item, item
				if parts := strings.SplitN(item, ":", 2); len(parts) == 2 {
					imported = strings.TrimSpace(parts[0])
					local = strings.TrimSpace(parts[1])
				}
				out = append(out, ImportBinding{
					Local:    local,
					Imported: imported,
					Module:   mod,
					Kind:     "require",
					Line:     line,
				})
			}
		} else {
			out = append(out, ImportBinding{
				Local:    lhs,
				Imported: "default",
				Module:   mod,
				Kind:     "require",
				Line:     line,
			})
		}
	}

	// Dynamic `import('...')`
	for _, loc := range dynamicImportRE.FindAllStringSubmatchIndex(cleaned, -1) {
		line := ridx.LineAtRune(ridx.ByteToRune(loc[0])) + lineOffset
		mod := cleaned[loc[2]:loc[3]]
		out = append(out, ImportBinding{
			Module: mod,
			Kind:   "dynamic",
			Line:   line,
		})
	}

	return out
}

func parseImportClause(clause, mod string, line int, isType bool) []ImportBinding {
	var out []ImportBinding
	clause = strings.TrimSpace(clause)
	if clause == "" {
		return out
	}

	// Handle named `{ ... }` block
	if braceStart := strings.Index(clause, "{"); braceStart >= 0 {
		if braceEnd := strings.LastIndex(clause, "}"); braceEnd > braceStart {
			prefix := strings.TrimSpace(strings.TrimRight(clause[:braceStart], ","))
			if prefix != "" && !strings.HasPrefix(prefix, "*") {
				out = append(out, ImportBinding{
					Local:    prefix,
					Imported: "default",
					Module:   mod,
					Kind:     "default",
					Line:     line,
					IsType:   isType,
				})
			}
			named := clause[braceStart+1 : braceEnd]
			for _, part := range strings.Split(named, ",") {
				part = strings.TrimSpace(part)
				if part == "" {
					continue
				}
				itemType := isType
				if strings.HasPrefix(part, "type ") {
					itemType = true
					part = strings.TrimSpace(strings.TrimPrefix(part, "type "))
				}
				imported, local := splitAsAlias(part)
				if local != "" {
					out = append(out, ImportBinding{
						Local:    local,
						Imported: imported,
						Module:   mod,
						Kind:     "named",
						Line:     line,
						IsType:   itemType,
					})
				}
			}
			return out
		}
	}

	// Handle namespace `* as Ns` (optionally preceded by `Default,`)
	if starIdx := strings.Index(clause, "*"); starIdx >= 0 {
		prefix := strings.TrimSpace(strings.TrimRight(clause[:starIdx], ","))
		if prefix != "" {
			out = append(out, ImportBinding{
				Local:    prefix,
				Imported: "default",
				Module:   mod,
				Kind:     "default",
				Line:     line,
				IsType:   isType,
			})
		}
		_, local := splitAsAlias(strings.TrimSpace(clause[starIdx:]))
		out = append(out, ImportBinding{
			Local:    local,
			Imported: "*",
			Module:   mod,
			Kind:     "namespace",
			Line:     line,
			IsType:   isType,
		})
		return out
	}

	// Simple default import `import Foo from '...'`
	out = append(out, ImportBinding{
		Local:    clause,
		Imported: "default",
		Module:   mod,
		Kind:     "default",
		Line:     line,
		IsType:   isType,
	})
	return out
}

func splitAsAlias(s string) (string, string) {
	fields := strings.Fields(s)
	if len(fields) == 3 && fields[1] == "as" {
		return fields[0], fields[2]
	}
	if len(fields) == 1 {
		return fields[0], fields[0]
	}
	return s, s
}

func parseReexports(cleaned string, ridx *RuneIndex, lineOffset int) []ReexportBinding {
	var out []ReexportBinding
	for _, loc := range reexportStarRE.FindAllStringSubmatchIndex(cleaned, -1) {
		line := ridx.LineAtRune(ridx.ByteToRune(loc[0])) + lineOffset
		alias := ""
		if loc[2] >= 0 && loc[3] > loc[2] {
			alias = cleaned[loc[2]:loc[3]]
		}
		mod := cleaned[loc[4]:loc[5]]
		if alias != "" {
			out = append(out, ReexportBinding{
				Module: mod,
				Star:   false,
				Names:  []ReexportName{{Imported: "*", Exported: alias}},
				Line:   line,
			})
		} else {
			out = append(out, ReexportBinding{
				Module: mod,
				Star:   true,
				Line:   line,
			})
		}
	}

	for _, loc := range reexportNamedRE.FindAllStringSubmatchIndex(cleaned, -1) {
		line := ridx.LineAtRune(ridx.ByteToRune(loc[0])) + lineOffset
		body := cleaned[loc[2]:loc[3]]
		mod := cleaned[loc[4]:loc[5]]
		var names []ReexportName
		for _, part := range strings.Split(body, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			part = strings.TrimSpace(strings.TrimPrefix(part, "type "))
			imp, exp := splitAsAlias(part)
			if imp != "" && exp != "" {
				names = append(names, ReexportName{Imported: imp, Exported: exp})
			}
		}
		if len(names) > 0 {
			out = append(out, ReexportBinding{
				Module: mod,
				Star:   false,
				Names:  names,
				Line:   line,
			})
		}
	}
	return out
}

func parseExports(cleaned string, ridx *RuneIndex, lineOffset int) []ExportBinding {
	var out []ExportBinding
	for _, loc := range exportNamedRE.FindAllStringSubmatchIndex(cleaned, -1) {
		// Ensure this isn't followed by `from` (already handled by reexportNamedRE)
		tail := strings.TrimSpace(cleaned[loc[1]:])
		if strings.HasPrefix(tail, "from ") || strings.HasPrefix(tail, "from'") || strings.HasPrefix(tail, `from"`) {
			continue
		}
		line := ridx.LineAtRune(ridx.ByteToRune(loc[0])) + lineOffset
		body := cleaned[loc[2]:loc[3]]
		for _, part := range strings.Split(body, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			part = strings.TrimSpace(strings.TrimPrefix(part, "type "))
			local, exported := splitAsAlias(part)
			if local != "" && exported != "" {
				out = append(out, ExportBinding{
					Local:    local,
					Exported: exported,
					Kind:     "named",
					Line:     line,
				})
			}
		}
	}

	for _, loc := range exportDefaultRE.FindAllStringSubmatchIndex(cleaned, -1) {
		line := ridx.LineAtRune(ridx.ByteToRune(loc[0])) + lineOffset
		local := ""
		for _, pair := range [][2]int{{loc[2], loc[3]}, {loc[4], loc[5]}, {loc[6], loc[7]}} {
			if pair[0] >= 0 && pair[1] > pair[0] {
				local = cleaned[pair[0]:pair[1]]
				break
			}
		}
		if local != "" && local != "function" && local != "class" {
			out = append(out, ExportBinding{
				Local:    local,
				Exported: "default",
				Kind:     "default",
				Line:     line,
			})
		}
	}
	return out
}

func parseDefinitionsAndHandlers(cleaned string, ridx *RuneIndex, lineOffset int) ([]SymbolDefinition, []SymbolDefinition) {
	seen := make(map[string]bool)
	var defs []SymbolDefinition
	var handlers []SymbolDefinition

	addDef := func(d SymbolDefinition) {
		key := d.Name + "\x00" + d.Kind
		if seen[key] {
			return
		}
		seen[key] = true
		defs = append(defs, d)
		if d.IsHandler {
			handlers = append(handlers, d)
		}
	}

	lineOf := func(byteOff int) int { return ridx.LineAtRune(ridx.ByteToRune(byteOff)) + lineOffset }
	addAt := func(name, kind string, exported bool, startByte, endByte int, params []string, isComp, isHandler bool) {
		rStart := ridx.ByteToRune(startByte)
		endRune := findBodyEndRune(cleaned, ridx, endByte)
		addDef(SymbolDefinition{
			Name: name, Kind: kind, Exported: exported,
			Line: lineOf(startByte), EndLine: ridx.LineAtRune(maxInt(endRune-1, rStart)) + lineOffset,
			Start: rStart, End: endRune, Params: params,
			IsComponent: isComp, IsHandler: isHandler,
		})
	}

	// Function declarations
	for _, loc := range funcDeclRE.FindAllStringSubmatchIndex(cleaned, -1) {
		name := cleaned[loc[4]:loc[5]]
		addAt(name, "function", loc[2] >= 0 && loc[3] > loc[2], loc[0], loc[1],
			splitParamList(cleaned[loc[6]:loc[7]]), pascalIdentRE.MatchString(name), handlerIdentRE.MatchString(name))
	}

	// Arrow function const/let/var declarations
	for _, loc := range arrowConstDeclRE.FindAllStringSubmatchIndex(cleaned, -1) {
		name := cleaned[loc[4]:loc[5]]
		rawParams := ""
		if loc[6] >= 0 && loc[7] > loc[6] {
			rawParams = cleaned[loc[6]:loc[7]]
		} else if loc[8] >= 0 && loc[9] > loc[8] {
			rawParams = cleaned[loc[8]:loc[9]]
		}
		addAt(name, "arrow", loc[2] >= 0 && loc[3] > loc[2], loc[0], loc[1],
			splitParamList(rawParams), pascalIdentRE.MatchString(name), handlerIdentRE.MatchString(name))
	}

	// Class declarations
	for _, loc := range classDeclRE.FindAllStringSubmatchIndex(cleaned, -1) {
		name := cleaned[loc[4]:loc[5]]
		addAt(name, "class", loc[2] >= 0 && loc[3] > loc[2], loc[0], loc[1],
			nil, pascalIdentRE.MatchString(name), false)
	}

	// React.memo / forwardRef / lazy / styled component wrappers
	for _, loc := range namedExprDeclRE.FindAllStringSubmatchIndex(cleaned, -1) {
		name := cleaned[loc[4]:loc[5]]
		rStart := ridx.ByteToRune(loc[0])
		line := lineOf(loc[0])
		addDef(SymbolDefinition{
			Name: name, Kind: "const", Exported: loc[2] >= 0 && loc[3] > loc[2],
			Line: line, EndLine: line, Start: rStart, End: ridx.ByteToRune(loc[1]), IsComponent: true,
		})
	}

	sort.Slice(defs, func(i, j int) bool {
		return defs[i].Start < defs[j].Start
	})
	sort.Slice(handlers, func(i, j int) bool {
		return handlers[i].Start < handlers[j].Start
	})
	return defs, handlers
}

func splitParamList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []string
	depth := 0
	start := 0
	for i, r := range raw {
		switch r {
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				if p := strings.TrimSpace(raw[start:i]); p != "" {
					out = append(out, p)
				}
				start = i + 1
			}
		}
	}
	if p := strings.TrimSpace(raw[start:]); p != "" {
		out = append(out, p)
	}
	return out
}

func findBodyEndRune(cleaned string, ridx *RuneIndex, afterByte int) int {
	runes := ridx.Runes()
	n := len(runes)
	rPos := ridx.ByteToRune(afterByte)
	for rPos < n && (runes[rPos] == ' ' || runes[rPos] == '\t' || runes[rPos] == '\n') {
		rPos++
	}
	if rPos < n && (runes[rPos] == '{' || runes[rPos] == '(') {
		return matchDelimitersRunes(runes, rPos)
	}
	for rPos < n && runes[rPos] != '\n' && runes[rPos] != ';' {
		rPos++
	}
	return rPos
}

// ScanASTTree scans a source directory and builds ASTFileIndex entries respecting byte budgets.
func ScanASTTree(root string, maxBytes int) (map[string]*ASTFileIndex, error) {
	return scanASTTree(root, maxBytes, nil, nil)
}

// scanASTTree reuses already-loaded normalized texts/raw sizes when provided,
// falling back to disk reads for files not present in the maps.
func scanASTTree(root string, maxBytes int, texts map[string]string, rawLens map[string]int) (map[string]*ASTFileIndex, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxASTFileBytes
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	var rels []string
	err = filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || p == absRoot {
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
			if astSkipDirs[name] || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(path.Ext(name))
		if !astSourceSuffixes[ext] || testSpecFileRE.MatchString(name) {
			return nil
		}
		rel, rerr := filepath.Rel(absRoot, p)
		if rerr == nil {
			rels = append(rels, NormalizeRelPath(rel))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(rels)

	result := make(map[string]*ASTFileIndex, len(rels))
	consumed := 0
	for _, rel := range rels {
		var text string
		rawLen := 0
		if t, ok := texts[rel]; ok {
			text = t
			rawLen = rawLens[rel]
			if rawLen == 0 {
				rawLen = len(t)
			}
		} else {
			full := filepath.Join(absRoot, filepath.FromSlash(rel))
			raw, rerr := os.ReadFile(full)
			if rerr != nil {
				continue
			}
			rawLen = len(raw)
			if rawLen > maxBytes {
				result[rel] = &ASTFileIndex{
					Path:     rel,
					Language: DetectFileLanguage(rel),
					Bytes:    rawLen,
					TooLarge: true,
				}
				continue
			}
			text = NormalizeText(raw)
		}
		if rawLen > maxBytes {
			result[rel] = &ASTFileIndex{
				Path:     rel,
				Language: DetectFileLanguage(rel),
				Bytes:    rawLen,
				TooLarge: true,
			}
			continue
		}
		if consumed+rawLen > DefaultMaxASTTotalBytes {
			continue
		}
		consumed += rawLen
		result[rel] = ParseModuleIndex(rel, text, maxBytes)
	}
	return result, nil
}

// LoadPathAliases reads compilerOptions.paths from tsconfig.json / jsconfig.json / tsconfig.base.json
// and SvelteKit alias config (defaulting $lib/* -> src/lib/* when src/lib exists).
func LoadPathAliases(root string) map[string][]string {
	aliases := make(map[string][]string)

	for _, cfgName := range []string{"tsconfig.json", "jsconfig.json", "tsconfig.base.json"} {
		cfgPath := filepath.Join(root, cfgName)
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			continue
		}
		cleaned := StripComments(NormalizeText(raw))
		cleaned = trailingCommaJSONRE.ReplaceAllString(cleaned, "$1")
		var doc struct {
			CompilerOptions struct {
				BaseURL string              `json:"baseUrl"`
				Paths   map[string][]string `json:"paths"`
			} `json:"compilerOptions"`
		}
		if err := json.Unmarshal([]byte(cleaned), &doc); err != nil {
			continue
		}
		baseURL := doc.CompilerOptions.BaseURL
		if baseURL == "" {
			baseURL = "."
		}
		for prefix, targets := range doc.CompilerOptions.Paths {
			var mapped []string
			for _, t := range targets {
				joined := NormalizeRelPath(path.Join(NormalizeRelPath(baseURL), NormalizeRelPath(t)))
				if joined != "" {
					mapped = append(mapped, joined)
				}
			}
			if len(mapped) > 0 {
				aliases[prefix] = mapped
			}
		}
		if len(aliases) > 0 {
			break
		}
	}

	// SvelteKit default $lib/* -> src/lib/*
	if _, exists := aliases["$lib/*"]; !exists {
		if info, err := os.Stat(filepath.Join(root, "src", "lib")); err == nil && info.IsDir() {
			aliases["$lib/*"] = []string{"src/lib/*"}
		}
	}
	for _, svelteCfg := range []string{"svelte.config.js", "svelte.config.mjs", "svelte.config.ts"} {
		raw, err := os.ReadFile(filepath.Join(root, svelteCfg))
		if err != nil {
			continue
		}
		text := NormalizeText(raw)
		if idx := strings.Index(text, "alias"); idx >= 0 {
			if braceIdx := strings.Index(text[idx:], "{"); braceIdx >= 0 {
				start := idx + braceIdx
				startRune := utf8.RuneCountInString(text[:start])
				end := MatchDelimiters(text, startRune)
				ridx := NewRuneIndex(text)
				block := ridx.SliceRunes(startRune, end)
				for _, m := range svelteAliasRE.FindAllStringSubmatch(block, -1) {
					k, v := strings.TrimSpace(m[1]), NormalizeRelPath(strings.TrimSpace(m[2]))
					if k != "" && v != "" {
						aliases[k] = []string{v}
						if !strings.HasSuffix(k, "/*") {
							aliases[k+"/*"] = []string{strings.TrimRight(v, "/") + "/*"}
						}
					}
				}
			}
		}
	}

	return aliases
}

// ResolveSpecifier resolves an import specifier from importer against known repo paths
// and declared path aliases. Returns "" when unresolved (never guesses).
func ResolveSpecifier(spec, importer string, known map[string]bool, aliases map[string][]string) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	importer = NormalizeRelPath(importer)
	var bases []string

	switch {
	case strings.HasPrefix(spec, "."):
		dir := path.Dir(importer)
		if dir == "." {
			dir = ""
		}
		bases = append(bases, NormalizeRelPath(path.Join(dir, spec)))
	case strings.HasPrefix(spec, "@/"):
		tail := spec[2:]
		bases = append(bases, NormalizeRelPath(tail), NormalizeRelPath(path.Join("src", tail)))
	case strings.HasPrefix(spec, "~/"):
		tail := spec[2:]
		bases = append(bases, NormalizeRelPath(tail), NormalizeRelPath(path.Join("src", tail)))
	case strings.HasPrefix(spec, "#/"):
		bases = append(bases, NormalizeRelPath(spec[2:]))
	}

	if len(aliases) > 0 {
		// Sort alias keys for deterministic resolution order.
		keys := make([]string, 0, len(aliases))
		for k := range aliases {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, prefix := range keys {
			targets := aliases[prefix]
			if strings.HasSuffix(prefix, "*") && strings.HasPrefix(spec, prefix[:len(prefix)-1]) {
				tail := strings.TrimLeft(spec[len(prefix)-1:], "/")
				for _, target := range targets {
					bases = append(bases, NormalizeRelPath(strings.ReplaceAll(target, "*", tail)))
				}
			} else if spec == prefix {
				for _, target := range targets {
					bases = append(bases, NormalizeRelPath(target))
				}
			}
		}
	}

	if len(bases) == 0 {
		return ""
	}

	for _, base := range bases {
		base = strings.TrimPrefix(NormalizeRelPath(base), "./")
		for _, suffix := range astResolveSuffixes {
			cand := strings.TrimPrefix(base+suffix, "./")
			if known[cand] {
				return cand
			}
		}
		for _, suffix := range astResolveSuffixes[1:] {
			cand := strings.TrimPrefix(base+"/index"+suffix, "./")
			if known[cand] {
				return cand
			}
		}
	}
	return ""
}

// ResolveSymbol follows barrel re-exports and local aliases from rel to locate the
// defining file of symbol name. Enforces cycle detection and MaxSymbolResolveDepth (12).
// Returns (resolvedPath, note). When unresolved, resolvedPath is "" and note states why.
func ResolveSymbol(
	index map[string]*ASTFileIndex,
	rel, name string,
	known map[string]bool,
	aliases map[string][]string,
) (string, string) {
	seen := make(map[string]bool)
	return resolveSymbolRecursive(index, NormalizeRelPath(rel), name, known, aliases, 0, seen)
}

func resolveSymbolRecursive(
	index map[string]*ASTFileIndex,
	rel, name string,
	known map[string]bool,
	aliases map[string][]string,
	depth int,
	seen map[string]bool,
) (string, string) {
	if depth > MaxSymbolResolveDepth {
		return "", "reexport_depth_exceeded"
	}
	key := rel + "\x00" + name
	if seen[key] {
		return "", "reexport_cycle"
	}
	seen[key] = true

	item := index[rel]
	if item == nil || !item.Parsed {
		return "", "module_not_parsed"
	}

	for _, def := range item.Definitions {
		if def.Name == name {
			return rel, "direct"
		}
	}

	for _, exp := range item.Exports {
		if exp.Exported == name && exp.Local != "" && exp.Local != name {
			target, note := resolveSymbolRecursive(index, rel, exp.Local, known, aliases, depth+1, seen)
			if target != "" {
				return target, "alias:" + note
			}
		}
	}

	for _, reexp := range item.Reexports {
		targetPath := ResolveSpecifier(reexp.Module, rel, known, aliases)
		if targetPath == "" {
			continue
		}
		if reexp.Star {
			target, note := resolveSymbolRecursive(index, targetPath, name, known, aliases, depth+1, seen)
			if target != "" {
				return target, "reexport:" + note
			}
			if note == "reexport_cycle" || note == "reexport_depth_exceeded" {
				return "", note
			}
			continue
		}
		for _, entry := range reexp.Names {
			if entry.Exported == name {
				if entry.Imported == "*" {
					return targetPath, "namespace_reexport"
				}
				if entry.Imported == "default" {
					return targetPath, "default_reexport"
				}
				target, note := resolveSymbolRecursive(index, targetPath, entry.Imported, known, aliases, depth+1, seen)
				if target != "" {
					return target, "reexport:" + note
				}
				if note == "reexport_cycle" || note == "reexport_depth_exceeded" {
					return "", note
				}
			}
		}
	}

	if name == "default" {
		return rel, "module_default"
	}
	return "", "symbol_not_found"
}
