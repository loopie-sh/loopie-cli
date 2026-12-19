package semanticv4

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/loopie/cli/pkg/assets"
)

const (
	// IdentityVersion pins the natural-key identity algorithm version.
	// Changing this value re-mints all element_id values.
	IdentityVersion = "1.1"

	// CanvasIdentityVersion pins the canvas/functional control identity version.
	CanvasIdentityVersion = "104.1"

	// TextPlaceholder replaces normalized display text inside structure anchors.
	TextPlaceholder = "{text}"

	// VarPlaceholder replaces dynamic interpolation expressions inside display text.
	VarPlaceholder = "{var}"

	// IdentitySentinel is the internal sentinel byte used while masking i18n expressions.
	IdentitySentinel = "\x00"
)

const trailingPunctRunes = ".!?;,:~-_/\\|"

var (
	whitespaceRe  = regexp.MustCompile(`\s+`)
	exprRe        = regexp.MustCompile(`\{+\s*([^{}]*?)\s*\}+`)
	tplExprRe     = regexp.MustCompile(`\$\{\s*([^{}]*?)\s*\}`)
	htmlTagRe     = regexp.MustCompile(`<[^>]+>`)
	openTagHeadRe = regexp.MustCompile(`^(\s*<[A-Za-z][A-Za-z0-9:._-]*)([\s\S]*?)(\/?>)`)
	closeTagRe    = regexp.MustCompile(`(</[A-Za-z][A-Za-z0-9:._-]*\s*>)\s*$`)

	// i18n call patterns inside template expressions:
	//   t('a.save'), $t("a.save"), i18n.t('a.save'), l`a.save`, msg({message:'key'}), formatMessage({id:'key'})
	i18nCallQuoteRe    = regexp.MustCompile(`^(?:[A-Za-z_$][A-Za-z0-9_$.]*\.)?(?:\$?t|tr|translate|i18n|__)\s*\(\s*['"]([^'"]+)['"](?:\s*,[\s\S]*)?\)\s*\)?\s*$`)
	i18nTagTickRe      = regexp.MustCompile(`^(?:[A-Za-z_$][A-Za-z0-9_$.]*\.)?(?:l|t)\s*` + "`([^`]+)`" + `\s*$`)
	i18nMsgObjRe       = regexp.MustCompile(`^(?:[A-Za-z_$][A-Za-z0-9_$.]*\.)?(?:msg|formatMessage|defineMessage)\s*\(\s*\{\s*[^}]*?(?:message|id)\s*:\s*['"]([^'"]+)['"][^}]*\}\s*\)\s*\)?\s*$`)
	i18nMsgObjBracedRe = regexp.MustCompile(`\{+\s*(?:[A-Za-z_$][A-Za-z0-9_$.]*\.)?(?:msg|formatMessage|defineMessage)\s*\(\s*\{\s*[^}]*?(?:message|id)\s*:\s*['"]([^'"]+)['"][^}]*\}\s*\)\s*\)?\s*\}+`)
)

// displayTextAttrs are the 5 display-only attributes masked to "{text}" in StructureAnchor
// and extracted into TextSignature. Behavioral attributes (onClick, href, disabled, v-if, etc.)
// are intentionally excluded so changing behavior always mints a new element_id.
var displayTextAttrs = []string{
	"aria-label",
	"label",
	"title",
	"placeholder",
	"alt",
}

var displayAttrRegexes = buildDisplayAttrRegexes()

type displayAttrMatcher struct {
	name string
	re   *regexp.Regexp
}

func buildDisplayAttrRegexes() []displayAttrMatcher {
	out := make([]displayAttrMatcher, 0, len(displayTextAttrs))
	for _, name := range displayTextAttrs {
		// Match attribute preceded by whitespace, supporting "...", '...', or {...} values.
		pattern := `(?i)(\s` + regexp.QuoteMeta(name) + `\s*=\s*)(?:"([^"]*)"|'([^']*)'|\{([^{}]*)\})`
		out = append(out, displayAttrMatcher{
			name: name,
			re:   regexp.MustCompile(pattern),
		})
	}
	return out
}

// ShaJSON encodes v as canonical UTF-8 JSON without HTML escaping and returns its SHA-256 hex digest.
// Callers must pass fixed-field structs (with alphabetically ordered JSON tags), strings, or ordered slices
// to guarantee deterministic cross-language hashing.
func ShaJSON(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", fmt.Errorf("sha_json encode: %w", err)
	}
	payload := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

// IsValidShortID reports whether id matches the embedded semantic dictionary short-ID format.
func IsValidShortID(id string) bool {
	return assets.IsValidShortID(id)
}

// CreateSafeShortID delegates to assets.CreateShortID while enforcing the cross-language
// key-order safety rule: multi-key maps are strictly rejected because Go sorts map keys
// alphabetically whereas JS JSON.stringify preserves insertion order.
// Pass a string, an ordered slice, or a fixed-field struct instead.
func CreateSafeShortID(identity any, salt *string) (string, error) {
	if err := validateShortIDIdentity(reflect.ValueOf(identity)); err != nil {
		return "", err
	}
	return assets.CreateShortID(identity, salt)
}

func validateShortIDIdentity(v reflect.Value) error {
	if !v.IsValid() {
		return nil
	}
	for v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Map:
		if v.Len() > 1 {
			return fmt.Errorf("short_id: multi-key map is forbidden for cross-language key order safety; use a fixed-field struct, string, or slice")
		}
		iter := v.MapRange()
		for iter.Next() {
			if err := validateShortIDIdentity(iter.Value()); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := validateShortIDIdentity(v.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				if err := validateShortIDIdentity(v.Field(i)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// PageKey has fields in alphabetical JSON tag order for deterministic canonical JSON hashing.
type PageKey struct {
	IdentityVersion string `json:"identity_version"`
	Kind            string `json:"kind"`
	ProjectID       string `json:"project_id"`
	Route           string `json:"route"`
}

// PageID computes the stable page identifier: "page:" + ShaJSON(PageKey).
func PageID(projectID, route string) (string, error) {
	key := PageKey{
		IdentityVersion: IdentityVersion,
		Kind:            "page",
		ProjectID:       projectID,
		Route:           route,
	}
	digest, err := ShaJSON(key)
	if err != nil {
		return "", err
	}
	return "page:" + digest, nil
}

// NaturalKey has fields in alphabetical JSON tag order for deterministic canonical JSON hashing.
// Explicitly excludes app_build_id, page_id, source_line, and display text.
type NaturalKey struct {
	IdentityVersion string `json:"identity_version"`
	Kind            string `json:"kind"`
	Ordinal         int    `json:"ordinal"`
	Path            string `json:"path"`
	ProjectID       string `json:"project_id"`
	Route           string `json:"route"`
	StructureAnchor string `json:"structure_anchor"`
}

// ElementID computes the stable DOM control identifier: "el:" + ShaJSON(NaturalKey).
func ElementID(key NaturalKey) (string, error) {
	if key.IdentityVersion == "" {
		key.IdentityVersion = IdentityVersion
	}
	digest, err := ShaJSON(key)
	if err != nil {
		return "", err
	}
	return "el:" + digest, nil
}

// CanvasKey has fields in alphabetical JSON tag order for functional/canvas controls.
// Strictly separated from DOM ElementID ("func:" vs "el:").
type CanvasKey struct {
	CharOffset      int    `json:"char_offset"`
	FileSHA256      string `json:"file_sha256"`
	IdentityVersion string `json:"identity_version"`
	Name            string `json:"name"`
	Path            string `json:"path"`
	ProjectID       string `json:"project_id"`
}

// CanvasID computes the functional/canvas control identifier: "func:" + ShaJSON(CanvasKey)[:16].
func CanvasID(projectID, path, fileSHA256 string, charOffset int, name string) (string, error) {
	key := CanvasKey{
		CharOffset:      charOffset,
		FileSHA256:      fileSHA256,
		IdentityVersion: CanvasIdentityVersion,
		Name:            name,
		Path:            path,
		ProjectID:       projectID,
	}
	digest, err := ShaJSON(key)
	if err != nil {
		return "", err
	}
	return "func:" + digest[:16], nil
}

// BuildID computes the source snapshot build identifier: "source-snapshot:" + sha_json(sorted(files))[:16].
// This value is metadata only and must never enter any PageKey or NaturalKey.
func BuildID(fileHashes map[string]string) (string, error) {
	pairs := sortedFilePairs(fileHashes)
	digest, err := ShaJSON(pairs)
	if err != nil {
		return "", err
	}
	return "source-snapshot:" + digest[:16], nil
}

func sortedFilePairs(fileHashes map[string]string) [][2]string {
	keys := make([]string, 0, len(fileHashes))
	for k := range fileHashes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([][2]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, [2]string{k, fileHashes[k]})
	}
	return pairs
}

// NormalizeDisplayText applies NFKC compatibility folding, whitespace collapse, and trailing punctuation stripping.
// Named NormalizeDisplayText to avoid colliding with inventory.go's NormalizeText([]byte) file decoder.
func NormalizeDisplayText(value string) string {
	folded := foldNFKC(value)
	collapsed := strings.TrimSpace(whitespaceRe.ReplaceAllString(folded, " "))
	trimmed := strings.TrimRight(collapsed, trailingPunctRunes)
	return strings.TrimSpace(trimmed)
}

// foldNFKC performs pure-Go NFKC-compatible normalization for common compatibility codepoints
// (fullwidth ASCII, ideographic/non-breaking spaces, compatibility punctuation, ligatures).
func foldNFKC(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 0xFF01 && r <= 0xFF5E:
			// Fullwidth ASCII variants (0xFF01..0xFF5E) -> ASCII ('!'..'~')
			b.WriteRune(r - 0xFEE0)
		case r == 0x3000 || r == 0x00A0 || r == 0x2007 || r == 0x202F || r == 0xFEFF:
			// Ideographic space, NBSP, figure space, narrow NBSP, BOM -> ASCII space
			b.WriteByte(' ')
		case r == 0x200B || r == 0x200C || r == 0x200D:
			// Zero-width spaces dropped
		case r == 0xFB00:
			b.WriteString("ff")
		case r == 0xFB01:
			b.WriteString("fi")
		case r == 0xFB02:
			b.WriteString("fl")
		case r == 0xFB03:
			b.WriteString("ffi")
		case r == 0xFB04:
			b.WriteString("ffl")
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// MaskExpressions masks dynamic template expressions ({count}, ${expr}, {{x}}) into "{var}",
// while preserving i18n translation keys (e.g., t('a.save'), l`a.save`, msg({message:'key'})).
func MaskExpressions(value string) string {
	if value == "" {
		return ""
	}
	var saved []string
	stash := func(key string) string {
		idx := len(saved)
		saved = append(saved, key)
		return IdentitySentinel + strconv.Itoa(idx) + IdentitySentinel
	}

	// First handle nested-brace i18n object calls: {msg({message:'key'})} / {formatMessage({id:'key'})}
	masked := i18nMsgObjBracedRe.ReplaceAllStringFunc(value, func(m string) string {
		sub := i18nMsgObjBracedRe.FindStringSubmatch(m)
		if len(sub) >= 2 && strings.TrimSpace(sub[1]) != "" {
			return stash(strings.TrimSpace(sub[1]))
		}
		return VarPlaceholder
	})

	// Next handle JS template literal expressions: ${...}
	masked = tplExprRe.ReplaceAllStringFunc(masked, func(m string) string {
		sub := tplExprRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return VarPlaceholder
		}
		if key, ok := extractI18nKey(sub[1]); ok {
			return stash(key)
		}
		return VarPlaceholder
	})

	// Then handle JSX/Vue/Svelte/Astro brace expressions: {...} / {{...}}
	masked = exprRe.ReplaceAllStringFunc(masked, func(m string) string {
		sub := exprRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return VarPlaceholder
		}
		if key, ok := extractI18nKey(sub[1]); ok {
			return stash(key)
		}
		return VarPlaceholder
	})

	// Restore stashed i18n keys from sentinels.
	for i, key := range saved {
		token := IdentitySentinel + strconv.Itoa(i) + IdentitySentinel
		masked = strings.ReplaceAll(masked, token, key)
	}
	return masked
}

func extractI18nKey(expr string) (string, bool) {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return "", false
	}
	for _, re := range []*regexp.Regexp{i18nCallQuoteRe, i18nTagTickRe, i18nMsgObjRe} {
		if m := re.FindStringSubmatch(trimmed); len(m) >= 2 && strings.TrimSpace(m[1]) != "" {
			return strings.TrimSpace(m[1]), true
		}
	}
	return "", false
}

// splitAnchorParts splits an element anchor string into (openHead, body, closeTag, ok).
func splitAnchorParts(anchor string) (string, string, string, bool) {
	collapsed := strings.TrimSpace(whitespaceRe.ReplaceAllString(anchor, " "))
	if collapsed == "" {
		return "", "", "", false
	}
	openLoc := openTagHeadRe.FindStringSubmatchIndex(collapsed)
	if openLoc == nil {
		return "", collapsed, "", false
	}
	openEnd := openLoc[1]
	openTag := collapsed[:openEnd]
	rest := collapsed[openEnd:]

	if strings.HasSuffix(openTag, "/>") || rest == "" {
		return openTag, "", "", true
	}

	closeLoc := closeTagRe.FindStringSubmatchIndex(rest)
	if closeLoc == nil {
		return openTag, rest, "", true
	}
	body := rest[:closeLoc[0]]
	closeTag := rest[closeLoc[0]:closeLoc[1]]
	return openTag, body, closeTag, true
}

// InnerText extracts and normalizes the visible inner text of an anchor snippet.
func InnerText(anchor string) string {
	_, body, _, ok := splitAnchorParts(anchor)
	if !ok {
		return NormalizeDisplayText(MaskExpressions(anchor))
	}
	if strings.TrimSpace(body) == "" {
		return ""
	}
	// Strip nested HTML/JSX tags before masking expressions so tag attributes aren't leaked into inner text.
	plain := htmlTagRe.ReplaceAllString(body, " ")
	return NormalizeDisplayText(MaskExpressions(plain))
}

// AttrTexts extracts normalized display text from the 5 display-only attributes on the opening tag.
func AttrTexts(anchor string) []string {
	openTag, _, _, ok := splitAnchorParts(anchor)
	if !ok || openTag == "" {
		return nil
	}
	var out []string
	for _, matcher := range displayAttrRegexes {
		matches := matcher.re.FindAllStringSubmatch(openTag, -1)
		for _, m := range matches {
			rawVal := m[2]
			if rawVal == "" && m[3] != "" {
				rawVal = m[3]
			}
			if rawVal == "" && m[4] != "" {
				rawVal = "{" + m[4] + "}"
			}
			norm := NormalizeDisplayText(MaskExpressions(rawVal))
			if norm != "" {
				out = append(out, norm)
			}
		}
	}
	return out
}

// TextSignature computes the comparison signature for a control's display copy.
// Copy edits change TextSignature without changing StructureAnchor or ElementID.
func TextSignature(anchor, name string) string {
	var parts []string
	if inner := InnerText(anchor); inner != "" {
		parts = append(parts, inner)
	}
	parts = append(parts, AttrTexts(anchor)...)
	if len(parts) == 0 {
		if fallback := NormalizeDisplayText(MaskExpressions(name)); fallback != "" {
			return fallback
		}
		return ""
	}
	return strings.Join(parts, " ")
}

// StructureAnchor normalizes an element snippet into its structural identity signature:
// - Whitespace is collapsed.
// - The 5 display attributes (aria-label, label, title, placeholder, alt) are masked to "{text}" (or "" if empty).
// - Behavioral attributes (onClick, href, disabled, v-if, etc.) are preserved verbatim.
// - Non-empty text/expression body is replaced with "{text}".
func StructureAnchor(anchor string) string {
	openTag, body, closeTag, ok := splitAnchorParts(anchor)
	if !ok {
		return strings.TrimSpace(whitespaceRe.ReplaceAllString(anchor, " "))
	}

	maskedOpen := maskTextAttributes(openTag)
	maskedBody := body
	if body != "" {
		plain := strings.TrimSpace(htmlTagRe.ReplaceAllString(body, ""))
		if plain != "" || exprRe.MatchString(body) || tplExprRe.MatchString(body) {
			maskedBody = TextPlaceholder
		} else {
			maskedBody = strings.TrimSpace(whitespaceRe.ReplaceAllString(body, " "))
		}
	}
	return maskedOpen + maskedBody + closeTag
}

func maskTextAttributes(openTag string) string {
	out := openTag
	for _, matcher := range displayAttrRegexes {
		out = matcher.re.ReplaceAllStringFunc(out, func(match string) string {
			sub := matcher.re.FindStringSubmatch(match)
			if len(sub) < 5 {
				return match
			}
			prefix := sub[1]
			val := sub[2]
			if val == "" && sub[3] != "" {
				val = sub[3]
			}
			if val == "" && sub[4] != "" {
				val = sub[4]
			}
			if strings.TrimSpace(val) == "" {
				return prefix + `""`
			}
			return prefix + `"` + TextPlaceholder + `"`
		})
	}
	return out
}

// OrdinalItem is an input element for AssignOrdinals.
type OrdinalItem struct {
	Route           string
	Path            string
	Kind            string
	StructureAnchor string
	Line            int
	Ordinal         int
}

// AssignOrdinals groups items by (Route, Path, Kind, StructureAnchor), sorts each group
// by (Line, original index) ascending, and assigns 1-based Ordinal values in place.
// Using source order instead of raw line numbers prevents ID drift when unrelated code is inserted above.
func AssignOrdinals(items []OrdinalItem) {
	type groupKey struct {
		route  string
		path   string
		kind   string
		anchor string
	}
	groups := make(map[groupKey][]int)
	for i := range items {
		k := groupKey{
			route:  items[i].Route,
			path:   items[i].Path,
			kind:   items[i].Kind,
			anchor: items[i].StructureAnchor,
		}
		groups[k] = append(groups[k], i)
	}
	for _, idxs := range groups {
		sort.SliceStable(idxs, func(a, b int) bool {
			ia, ib := idxs[a], idxs[b]
			if items[ia].Line != items[ib].Line {
				return items[ia].Line < items[ib].Line
			}
			return ia < ib
		})
		for ord, idx := range idxs {
			items[idx].Ordinal = ord + 1
		}
	}
}
