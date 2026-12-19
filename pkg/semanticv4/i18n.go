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
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	// MaxI18nDictBytes caps individual JSON locale file size (1.5 MB).
	MaxI18nDictBytes = 1_500_000
	// MaxI18nTextRunes truncates cleaned i18n text to 70 code points.
	MaxI18nTextRunes = 70
)

var (
	localeCodeRE = regexp.MustCompile(`^[a-z]{2}(?:[-_][A-Za-z]{2,4})?$`)
	localeDirs   = map[string]bool{
		"locale": true, "locales": true, "i18n": true, "lang": true, "langs": true,
		"messages": true, "translations": true, "translation": true, "l10n": true, "intl": true,
	}
	langPriority = []string{"en", "en-us", "en-gb", "en_ca"}

	trailingKeySegments = map[string]bool{
		"title": true, "label": true, "placeholder": true, "description": true,
		"text": true, "tooltip": true, "shortcut": true, "aria": true,
	}

	// Call prefix patterns (without RE2-unsupported backreferences or lookbehinds).
	callDollarTRE   = regexp.MustCompile(`\$t\s*\(\s*`)
	callI18nTRE     = regexp.MustCompile(`\bi18n\s*\.\s*(?:global\s*\.\s*)?t\s*\(\s*`)
	callTranslateRE = regexp.MustCompile(`\btranslate\s*\(\s*`)
	callBareTRE     = regexp.MustCompile(`t\s*\(\s*`)
	defaultObjKeyRE = regexp.MustCompile(`^\s*,\s*\{[^}]*?\b(?:defaultValue|default|message)\s*:\s*`)
	inlineDefaultRE = regexp.MustCompile(`\bdefaultMessage\s*:\s*`)
	inlineIDRE      = regexp.MustCompile(`\bid\s*:\s*`)
	fallbackOpRE    = regexp.MustCompile(`\|\||&&|\?\?|\?`)
	placeholderRE   = regexp.MustCompile(`\{[^{}<>]*\}|<[^<>]*>`)
	emptyBracketsRE = regexp.MustCompile(`\(\s*\)|\[\s*\]|"\s*"`)
	callArgPrefixRE = regexp.MustCompile(`[\w$.\)\]]\s*\(\s*$`)
	formattedMsgRE  = regexp.MustCompile(`(?s)<FormattedMessage\b[^>]*>`)
	fmDefaultAttrRE = regexp.MustCompile(`\bdefaultMessage\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	fmIDAttrRE      = regexp.MustCompile(`\bid\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

// I18nResolver lazily loads committed JSON locale files under a project root and resolves
// translation calls with strict priority: inline default > local dictionary > readable key.
type I18nResolver struct {
	root   string
	mu     sync.Mutex
	loaded bool
	dicts  []map[string]any
	files  []string
}

// NewI18nResolver creates a new lazy I18nResolver rooted at root.
func NewI18nResolver(root string) *I18nResolver {
	return &I18nResolver{root: root}
}

var (
	defaultI18nMu sync.RWMutex
	defaultI18n   = NewI18nResolver("")
)

// ConfigureI18n points the package-level i18n resolver at root.
func ConfigureI18n(root string) *I18nResolver {
	r := NewI18nResolver(root)
	defaultI18nMu.Lock()
	defaultI18n = r
	defaultI18nMu.Unlock()
	return r
}

// CurrentI18n returns the package-level i18n resolver.
func CurrentI18n() *I18nResolver {
	defaultI18nMu.RLock()
	r := defaultI18n
	defaultI18nMu.RUnlock()
	return r
}

// ResolveExpression resolves an expression using the package-level i18n resolver.
func ResolveExpression(raw string) I18nResolution {
	return CurrentI18n().ResolveExpression(raw)
}

// MarkupText resolves `<FormattedMessage .../>` or `{t('...')}` inside a markup body
// using the package-level i18n resolver.
func MarkupText(body string) I18nResolution {
	return CurrentI18n().MarkupText(body)
}

// Files returns the loaded locale JSON file paths (triggers lazy load).
func (r *I18nResolver) Files() []string {
	r.ensureLoaded()
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.files))
	copy(out, r.files)
	return out
}

// Lookup searches loaded locale dictionaries in priority order for key.
func (r *I18nResolver) Lookup(key string) string {
	if key == "" {
		return ""
	}
	r.ensureLoaded()
	r.mu.Lock()
	dicts := r.dicts
	r.mu.Unlock()
	for _, d := range dicts {
		if hit := walkI18nDict(d, key); hit != "" {
			return hit
		}
	}
	return ""
}

func (r *I18nResolver) ensureLoaded() {
	r.mu.Lock()
	if r.loaded {
		r.mu.Unlock()
		return
	}
	r.loaded = true
	root := r.root
	r.mu.Unlock()

	if root == "" {
		return
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return
	}

	candidates := discoverLocaleCandidates(root)
	var loadedDicts []map[string]any
	var loadedFiles []string
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		text := NormalizeText(raw)
		var data map[string]any
		if err := json.Unmarshal([]byte(text), &data); err != nil {
			continue
		}
		if len(data) > 0 {
			loadedDicts = append(loadedDicts, data)
			loadedFiles = append(loadedFiles, filepath.ToSlash(p))
		}
	}

	r.mu.Lock()
	r.dicts = loadedDicts
	r.files = loadedFiles
	r.mu.Unlock()
}

type localeCandidate struct {
	langRank  int
	depth     int
	lowerPath string
	fullPath  string
}

func langRank(filename string) int {
	stem := strings.ToLower(strings.TrimSuffix(filename, path.Ext(filename)))
	for i, code := range langPriority {
		if stem == code {
			return i
		}
	}
	head := strings.Split(strings.Split(stem, "-")[0], "_")[0]
	if head == "en" {
		return len(langPriority)
	}
	return len(langPriority) + 1
}

func isAllLowerLetters(s string) bool {
	hasLetter := false
	for _, r := range s {
		if unicode.IsUpper(r) {
			return false
		}
		if unicode.IsLetter(r) {
			hasLetter = true
		}
	}
	return hasLetter
}

func discoverLocaleCandidates(root string) []string {
	var seen []localeCandidate
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if i18nSkipDirs[strings.ToLower(name)] || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(name), ".json") {
			return nil
		}
		stem := name[:len(name)-5]
		relDir, rerr := filepath.Rel(root, filepath.Dir(p))
		if rerr != nil {
			return nil
		}
		normDir := NormalizeRelPath(relDir)
		var dirParts []string
		if normDir != "" {
			dirParts = strings.Split(normDir, "/")
		}
		inLocaleDir := false
		for _, part := range dirParts {
			if localeDirs[strings.ToLower(part)] {
				inLocaleDir = true
				break
			}
		}
		if !(localeCodeRE.MatchString(stem) || (inLocaleDir && isAllLowerLetters(stem))) {
			return nil
		}
		info, serr := d.Info()
		if serr != nil || info.Size() > MaxI18nDictBytes {
			return nil
		}
		slashPath := filepath.ToSlash(p)
		seen = append(seen, localeCandidate{
			langRank:  langRank(name),
			depth:     len(dirParts),
			lowerPath: strings.ToLower(slashPath),
			fullPath:  p,
		})
		return nil
	})

	sort.Slice(seen, func(i, j int) bool {
		if seen[i].langRank != seen[j].langRank {
			return seen[i].langRank < seen[j].langRank
		}
		if seen[i].depth != seen[j].depth {
			return seen[i].depth < seen[j].depth
		}
		if seen[i].lowerPath != seen[j].lowerPath {
			return seen[i].lowerPath < seen[j].lowerPath
		}
		return seen[i].fullPath < seen[j].fullPath
	})

	out := make([]string, len(seen))
	for i, c := range seen {
		out[i] = c.fullPath
	}
	return out
}

func walkI18nDict(node map[string]any, key string) string {
	if hit, ok := node[key]; ok {
		if val := coerceI18nLeaf(hit); val != "" {
			return val
		}
	}
	parts := strings.Split(key, ".")
	var cur any = node
	for _, part := range parts {
		if part == "" {
			continue
		}
		m, ok := cur.(map[string]any)
		if !ok {
			cur = nil
			break
		}
		next, exists := m[part]
		if !exists {
			cur = nil
			break
		}
		cur = next
	}
	return coerceI18nLeaf(cur)
}

func coerceI18nLeaf(val any) string {
	switch v := val.(type) {
	case string:
		return v
	case map[string]any:
		for _, field := range []string{"translation", "defaultMessage", "message", "value", "text"} {
			if inner, ok := v[field].(string); ok && inner != "" {
				return inner
			}
		}
	}
	return ""
}

// CleanI18nText strips runtime placeholders and empty brackets, collapses whitespace,
// and truncates to 70 runes.
func CleanI18nText(text string) string {
	if text == "" {
		return ""
	}
	cleaned := placeholderRE.ReplaceAllString(text, " ")
	cleaned = emptyBracketsRE.ReplaceAllString(cleaned, " ")
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	if cleaned == "" {
		return ""
	}
	runes := []rune(cleaned)
	if len(runes) > MaxI18nTextRunes {
		return string(runes[:MaxI18nTextRunes])
	}
	return cleaned
}

// KeyLabel converts a literal i18n key (e.g. "customBanner.editInfo.title") into a readable label ("editInfo").
func KeyLabel(key string) string {
	replaced := strings.ReplaceAll(key, "::", ".")
	rawParts := strings.Split(replaced, ".")
	var parts []string
	for _, p := range rawParts {
		if p != "" {
			parts = append(parts, p)
		}
	}
	parts = trimTrailingKeySegments(parts, func(s string) bool { return trailingKeySegments[s] })
	label := key
	if len(parts) > 0 {
		label = parts[len(parts)-1]
	}
	if colonIdx := strings.LastIndex(label, ":"); colonIdx >= 0 {
		label = label[colonIdx+1:]
	}
	label = strings.NewReplacer("_", " ", "-", " ", "/", " ").Replace(label)
	return strings.Join(strings.Fields(label), " ")
}

type i18nCall struct {
	pos          int
	key          string
	inlineDef    string
	hasInlineDef bool
}

// matchQuotedLiteralAt matches a single-line `'...'`, `"..."`, or “ `...` “ string starting at pos.
// Rejects backtick templates containing `${` as dynamic expressions.
func matchQuotedLiteralAt(s string, pos int) (content string, end int, ok bool) {
	if pos < 0 || pos >= len(s) {
		return "", pos, false
	}
	quote := s[pos]
	if quote != '\'' && quote != '"' && quote != '`' {
		return "", pos, false
	}
	i := pos + 1
	for i < len(s) {
		ch := s[i]
		if ch == '\\' {
			i += 2
			continue
		}
		if ch == '\n' {
			return "", pos, false
		}
		if ch == quote {
			body := s[pos+1 : i]
			if quote == '`' && strings.Contains(body, "${") {
				return "", pos, false
			}
			return body, i + 1, true
		}
		i++
	}
	return "", pos, false
}

func prevCharNotWordDotDollar(s string, pos int) bool {
	if pos <= 0 {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(s[:pos])
	if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$' || r == '.' {
		return false
	}
	return true
}

func iterI18nCalls(expr string) []i18nCall {
	type patEntry struct {
		rx       *regexp.Regexp
		bareOnly bool
	}
	patterns := []patEntry{
		{callDollarTRE, false},
		{callI18nTRE, false},
		{callTranslateRE, false},
		{callBareTRE, true},
	}

	var found []i18nCall
	seenPos := make(map[int]bool)
	for _, p := range patterns {
		for _, loc := range p.rx.FindAllStringIndex(expr, -1) {
			if p.bareOnly && !prevCharNotWordDotDollar(expr, loc[0]) {
				continue
			}
			if seenPos[loc[0]] {
				continue
			}
			key, endPos, ok := matchQuotedLiteralAt(expr, loc[1])
			if !ok || key == "" || strings.Contains(key, "/") || strings.Contains(strings.TrimSpace(key), " ") {
				continue
			}
			seenPos[loc[0]] = true

			tail := expr[endPos:]
			inlineDef := ""
			hasDef := false

			// Check 2nd string argument: t('k', 'Default') (excluding `, {`)
			trimmedTail := strings.TrimLeft(tail, " \t\r\n")
			if strings.HasPrefix(trimmedTail, ",") {
				afterComma := strings.TrimLeft(trimmedTail[1:], " \t\r\n")
				if !strings.HasPrefix(afterComma, "{") {
					if val, _, matched := matchQuotedLiteralAt(afterComma, 0); matched {
						inlineDef = val
						hasDef = true
					}
				}
			}
			// Check options object: t('k', { defaultValue: 'Default' })
			if !hasDef {
				if objLoc := defaultObjKeyRE.FindStringIndex(tail); objLoc != nil {
					if val, _, matched := matchQuotedLiteralAt(tail, objLoc[1]); matched {
						inlineDef = val
						hasDef = true
					}
				}
			}

			found = append(found, i18nCall{
				pos:          loc[0],
				key:          key,
				inlineDef:    inlineDef,
				hasInlineDef: hasDef,
			})
		}
	}

	sort.Slice(found, func(i, j int) bool {
		return found[i].pos < found[j].pos
	})
	return found
}

func stripOuterBraces(expr string) string {
	return stripOuterDelims(expr, '{', '}', func(s string) bool {
		return balancedBraces(s[1 : len(s)-1])
	}, false)
}

func balancedBraces(text string) bool {
	var quote rune
	depth := 0
	for _, ch := range text {
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'', '`':
			quote = ch
		case '{':
			depth++
		case '}':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0 && quote == 0
}

type literalSpan struct {
	start int
	end   int
	value string
}

func findNonEmptyLiterals(expr string) []literalSpan {
	var out []literalSpan
	i := 0
	for i < len(expr) {
		ch := expr[i]
		if ch == '\'' || ch == '"' || ch == '`' {
			val, end, ok := matchQuotedLiteralAt(expr, i)
			if ok {
				if strings.TrimSpace(val) != "" {
					out = append(out, literalSpan{start: i, end: end, value: val})
				}
				i = end
				continue
			}
		}
		i++
	}
	return out
}

func isCallArgument(expr string, pos int) bool {
	return callArgPrefixRE.MatchString(expr[:pos])
}

// ResolveExpression resolves a template or attribute expression into (Text, Source, Key).
// Priority: i18n_inline > i18n_dict > i18n_key > literal.
// Dynamic keys (e.g. `$t(name)`, `t(`item.${id}`)`) return an empty I18nResolution.
func (r *I18nResolver) ResolveExpression(raw string) I18nResolution {
	if raw == "" {
		return I18nResolution{}
	}
	expr := stripOuterBraces(raw)
	if expr == "" {
		return I18nResolution{}
	}

	// 1. Translation function calls: $t / i18n.t / translate / t
	for _, call := range iterI18nCalls(expr) {
		if call.hasInlineDef && call.inlineDef != "" {
			return I18nResolution{Text: CleanI18nText(call.inlineDef), Source: "i18n_inline", Key: call.key}
		}
		if hit := r.Lookup(call.key); hit != "" {
			return I18nResolution{Text: CleanI18nText(hit), Source: "i18n_dict", Key: call.key}
		}
		return I18nResolution{Text: KeyLabel(call.key), Source: "i18n_key", Key: call.key}
	}

	// 1b. react-intl descriptor form: formatMessage({ id: 'k', defaultMessage: 'X' })
	var descID, descDefault string
	if loc := inlineIDRE.FindStringIndex(expr); loc != nil {
		if val, _, ok := matchQuotedLiteralAt(expr, loc[1]); ok {
			descID = val
		}
	}
	if loc := inlineDefaultRE.FindStringIndex(expr); loc != nil {
		if val, _, ok := matchQuotedLiteralAt(expr, loc[1]); ok {
			descDefault = val
		}
	}
	if descDefault != "" && descID != "" {
		return I18nResolution{Text: CleanI18nText(descDefault), Source: "i18n_inline", Key: descID}
	}
	if descID != "" && strings.Contains(expr, "formatMessage") {
		if hit := r.Lookup(descID); hit != "" {
			return I18nResolution{Text: CleanI18nText(hit), Source: "i18n_dict", Key: descID}
		}
		return I18nResolution{Text: KeyLabel(descID), Source: "i18n_key", Key: descID}
	}

	// 2. Single string literal fallback (bare literal or fallback branch `a || 'Text'`)
	literals := findNonEmptyLiterals(expr)
	var operands []literalSpan
	for _, lit := range literals {
		if !isCallArgument(expr, lit.start) {
			operands = append(operands, lit)
		}
	}
	if len(operands) == 1 {
		hit := operands[0]
		bare := strings.TrimSpace(expr[hit.start:hit.end]) == strings.TrimSpace(expr)
		around := expr[:hit.start] + expr[hit.end:]
		if bare || fallbackOpRE.MatchString(around) {
			return I18nResolution{Text: CleanI18nText(hit.value), Source: "literal"}
		}
	}
	return I18nResolution{}
}

// MarkupText resolves `<FormattedMessage .../>` or `{t('...')}` inside a markup body.
// Only accepts i18n_inline / i18n_dict / i18n_key (never plain literals).
func (r *I18nResolver) MarkupText(body string) I18nResolution {
	if body == "" {
		return I18nResolution{}
	}
	for _, tag := range formattedMsgRE.FindAllString(body, -1) {
		if m := fmDefaultAttrRE.FindStringSubmatch(tag); m != nil {
			val := m[1]
			if val == "" {
				val = m[2]
			}
			if cleaned := CleanI18nText(val); cleaned != "" {
				key := ""
				if im := fmIDAttrRE.FindStringSubmatch(tag); im != nil {
					key = im[1]
					if key == "" {
						key = im[2]
					}
				}
				return I18nResolution{Text: cleaned, Source: "i18n_inline", Key: key}
			}
		}
		if m := fmIDAttrRE.FindStringSubmatch(tag); m != nil {
			id := m[1]
			if id == "" {
				id = m[2]
			}
			if id != "" {
				if hit := r.Lookup(id); hit != "" {
					return I18nResolution{Text: CleanI18nText(hit), Source: "i18n_dict", Key: id}
				}
				return I18nResolution{Text: KeyLabel(id), Source: "i18n_key", Key: id}
			}
		}
	}

	for _, m := range braceExprRE.FindAllStringSubmatch(body, -1) {
		res := r.ResolveExpression(m[1])
		if res.Text != "" && (res.Source == "i18n_inline" || res.Source == "i18n_dict" || res.Source == "i18n_key") {
			return res
		}
	}
	return I18nResolution{}
}
