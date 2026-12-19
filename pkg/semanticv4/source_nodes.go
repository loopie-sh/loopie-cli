package semanticv4

import (
	"bytes"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	// InteractiveHintRE is the shared source of truth for JSX/TSX interactive attribute detection
	// (ported from source_nodes.py INTERACTIVE_HINT).
	InteractiveHintRE = regexp.MustCompile(`\b(on[A-Z][A-Za-z]*|on:[a-z]+|role=|tabIndex|href=|to=|type="(?:button|submit|checkbox|radio)"|controls=)`)

	// InteractiveSignalRE detects interactivity inside a component definition body.
	InteractiveSignalRE = regexp.MustCompile(
		`\bon[A-Z][A-Za-z]*\s*=` +
			`|\brole\s*=\s*["'](?:button|menuitem|menuitemcheckbox|option|checkbox|radio|tab|switch|link|listbox|combobox|toolbar|dialog|slider|spinbutton)` +
			`|\bhref\s*=|\bto\s*=\s*["']|\btabIndex\s*=|\bcontentEditable` +
			`|<(?:button|input|select|textarea|summary|a|dialog|details)\b` +
			`|\baddEventListener\s*\(|\buseNavigate\s*\(|\bnavigation\.(?:navigate|push|replace|go)\s*\(` +
			`|\b(?:Pressable|TouchableOpacity|TouchableHighlight|TouchableWithoutFeedback|TextInput)\b`,
	)

	// StandardControlTags matches source_inventory.SIGNALS['native_control'].
	StandardControlTags = map[string]bool{
		"button": true, "input": true, "select": true,
		"textarea": true, "summary": true, "a": true,
	}

	disabledAttrRE  = regexp.MustCompile(`^[A-Za-z-]+=\s*\{?\s*(?:false|"false"|'false')\s*\}?`)
	spreadRE        = regexp.MustCompile(`\{\s*\.\.\.\s*([^}]*)\}`)
	typeParamAttrRE = regexp.MustCompile(`[\w$:.-]\s*=\s*[{"']`)
)

// RuneIndex maps between UTF-8 byte offsets, Unicode code-point (rune) offsets,
// and 1-based LF-only (line, column) coordinates.
type RuneIndex struct {
	text       string
	runes      []rune
	runeToByte []int // len == len(runes)+1
	lineStarts []int // 0-based rune offsets of each 1-based line start
}

// NewRuneIndex builds a RuneIndex for LF-normalized text.
func NewRuneIndex(text string) *RuneIndex {
	nRunes := utf8.RuneCountInString(text)
	runes := make([]rune, 0, nRunes)
	runeToByte := make([]int, 0, nRunes+1)
	lineStarts := []int{0}

	rIdx := 0
	for bIdx, r := range text {
		runes = append(runes, r)
		runeToByte = append(runeToByte, bIdx)
		if r == '\n' {
			lineStarts = append(lineStarts, rIdx+1)
		}
		rIdx++
	}
	runeToByte = append(runeToByte, len(text))

	return &RuneIndex{
		text:       text,
		runes:      runes,
		runeToByte: runeToByte,
		lineStarts: lineStarts,
	}
}

// Len returns the total number of Unicode code points (runes).
func (ri *RuneIndex) Len() int {
	return len(ri.runes)
}

// Runes returns the underlying rune slice (read-only).
func (ri *RuneIndex) Runes() []rune {
	return ri.runes
}

// ByteToRune converts a byte offset in text to the corresponding rune offset.
func (ri *RuneIndex) ByteToRune(byteOff int) int {
	if byteOff <= 0 {
		return 0
	}
	if byteOff >= len(ri.text) {
		return len(ri.runes)
	}
	idx := sort.SearchInts(ri.runeToByte, byteOff)
	if idx < len(ri.runeToByte) && ri.runeToByte[idx] == byteOff {
		return idx
	}
	if idx > 0 {
		return idx - 1
	}
	return 0
}

// RuneToByte converts a rune offset to the corresponding byte offset.
func (ri *RuneIndex) RuneToByte(runeOff int) int {
	if runeOff <= 0 {
		return 0
	}
	if runeOff >= len(ri.runes) {
		return len(ri.text)
	}
	return ri.runeToByte[runeOff]
}

// LineAtRune returns the 1-based line number for a rune offset (equivalent to bisect_right).
func (ri *RuneIndex) LineAtRune(runeOff int) int {
	if runeOff < 0 {
		return 1
	}
	idx := sort.Search(len(ri.lineStarts), func(i int) bool {
		return ri.lineStarts[i] > runeOff
	})
	if idx < 1 {
		return 1
	}
	return idx
}

// ColumnAtRune returns the 1-based rune column for a rune offset.
func (ri *RuneIndex) ColumnAtRune(runeOff int) int {
	_, col := ri.LineColAtRune(runeOff)
	return col
}

// LineColAtRune returns 1-based (line, column) in rune coordinates.
func (ri *RuneIndex) LineColAtRune(runeOff int) (int, int) {
	line := ri.LineAtRune(runeOff)
	col := runeOff - ri.lineStarts[line-1] + 1
	if col < 1 {
		col = 1
	}
	return line, col
}

// LineStartRune returns the 0-based rune offset where 1-based line begins.
func (ri *RuneIndex) LineStartRune(line int) int {
	if line <= 1 {
		return 0
	}
	if line > len(ri.lineStarts) {
		return len(ri.runes)
	}
	return ri.lineStarts[line-1]
}

// LineEndRune returns the exclusive 0-based rune offset of the end of 1-based line
// (excluding the trailing '\n').
func (ri *RuneIndex) LineEndRune(line int) int {
	if line < 1 {
		line = 1
	}
	if line < len(ri.lineStarts) {
		end := ri.lineStarts[line] - 1
		if end < ri.lineStarts[line-1] {
			return ri.lineStarts[line-1]
		}
		return end
	}
	return len(ri.runes)
}

// SliceRunes extracts the substring for rune range [start, end).
func (ri *RuneIndex) SliceRunes(start, end int) string {
	if start < 0 {
		start = 0
	}
	if end > len(ri.runes) {
		end = len(ri.runes)
	}
	if end <= start {
		return ""
	}
	return ri.text[ri.runeToByte[start]:ri.runeToByte[end]]
}

// NodeID computes the deterministic R4 source node ID:
// "node:" + sha256(compactJSON([path, fileSHA, startRune, endRune, tag])).
func NodeID(filePath, fileSHA string, startRune, endRune int, tag string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode([]any{NormalizeRelPath(filePath), fileSHA, startRune, endRune, tag})
	payload := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	return "node:" + DigestBytes(payload)
}

// LexSpan represents a comment or string span in rune coordinates [Start, End).
type LexSpan struct {
	Start int
	End   int
	Kind  string // "line_comment", "block_comment", "string", "template"
}

// Lexed holds sorted non-overlapping comment and string spans for a source file.
type Lexed struct {
	runes []rune
	Spans []LexSpan
}

// NewLexed scans text into comment and string spans using rune offsets.
func NewLexed(text string) *Lexed {
	runes := []rune(text)
	l := &Lexed{runes: runes}
	l.Spans = scanLexSpans(runes)
	return l
}

// QuoteStartsString implements source_nodes.py _quote_starts_string:
// backticks always start a template; single/double quotes must close on the same line
// and follow an operator/opening punctuation (or start of file) so apostrophes like
// "Don't" in JSX text are never misclassified as strings.
func QuoteStartsString(runes []rune, index int) bool {
	if index < 0 || index >= len(runes) {
		return false
	}
	quote := runes[index]
	if quote == '`' {
		return true
	}
	if quote != '"' && quote != '\'' {
		return false
	}
	closes := false
	for j := index + 1; j < len(runes); j++ {
		ch := runes[j]
		if ch == '\\' {
			j++
			continue
		}
		if ch == quote {
			closes = true
			break
		}
		if ch == '\n' {
			break
		}
	}
	if !closes {
		return false
	}
	j := index - 1
	for j >= 0 && (runes[j] == ' ' || runes[j] == '\t' || runes[j] == '\r' || runes[j] == '\n') {
		j--
	}
	if j < 0 {
		return true
	}
	return strings.ContainsRune("=(:,[{!&|?+*/%<>~^", runes[j])
}

func scanLineCommentEnd(runes []rune, i int) int {
	j := i + 2
	for j < len(runes) && runes[j] != '\n' {
		j++
	}
	return j
}

func scanBlockCommentEnd(runes []rune, i int) int {
	n := len(runes)
	j := i + 2
	for j+1 < n && !(runes[j] == '*' && runes[j+1] == '/') {
		j++
	}
	if j+1 < n {
		return j + 2
	}
	return n
}

func scanStringEnd(runes []rune, i int) int {
	n := len(runes)
	quote := runes[i]
	j := i + 1
	for j < n {
		if runes[j] == '\\' {
			j += 2
			continue
		}
		if runes[j] == quote {
			j++
			break
		}
		if runes[j] == '\n' {
			break
		}
		j++
	}
	if j > n {
		return n
	}
	return j
}

func scanTemplateEnd(runes []rune, i int, nestedBraces bool) int {
	n := len(runes)
	j := i + 1
	for j < n {
		if runes[j] == '\\' {
			j += 2
			continue
		}
		if nestedBraces && runes[j] == '$' && j+1 < n && runes[j+1] == '{' {
			k, d := j+2, 1
			for k < n && d > 0 {
				if runes[k] == '{' {
					d++
				} else if runes[k] == '}' {
					d--
				}
				k++
			}
			j = k
			continue
		}
		if runes[j] == '`' {
			j++
			break
		}
		j++
	}
	if j > n {
		return n
	}
	return j
}

func scanLexSpans(runes []rune) []LexSpan {
	n := len(runes)
	var spans []LexSpan
	for i := 0; i < n; {
		ch := runes[i]
		switch {
		case ch == '/' && i+1 < n && runes[i+1] == '/' && (i == 0 || runes[i-1] != ':'):
			j := scanLineCommentEnd(runes, i)
			spans = append(spans, LexSpan{Start: i, End: j, Kind: "line_comment"})
			i = j
		case ch == '/' && i+1 < n && runes[i+1] == '*':
			j := scanBlockCommentEnd(runes, i)
			spans = append(spans, LexSpan{Start: i, End: j, Kind: "block_comment"})
			i = j
		case (ch == '"' || ch == '\'') && QuoteStartsString(runes, i):
			j := scanStringEnd(runes, i)
			spans = append(spans, LexSpan{Start: i, End: j, Kind: "string"})
			i = j
		case ch == '`':
			j := scanTemplateEnd(runes, i, true)
			spans = append(spans, LexSpan{Start: i, End: j, Kind: "template"})
			i = j
		default:
			i++
		}
	}
	return spans
}

// KindAt returns the span kind covering runeOffset, or "" if runeOffset is in code.
func (l *Lexed) KindAt(runeOffset int) string {
	if l == nil || len(l.Spans) == 0 {
		return ""
	}
	idx := sort.Search(len(l.Spans), func(i int) bool {
		return l.Spans[i].Start > runeOffset
	}) - 1
	if idx >= 0 {
		sp := l.Spans[idx]
		if runeOffset >= sp.Start && runeOffset < sp.End {
			return sp.Kind
		}
	}
	return ""
}

// StripComments replaces JS line/block comments, JSX `{/* ... */}`, and HTML `<!-- ... -->`
// with spaces while preserving '\n' so line numbers and rune offsets stay identical.
// String literals and URLs (`http://`) are preserved intact.
func StripComments(text string) string {
	runes := []rune(text)
	n := len(runes)
	out := append([]rune(nil), runes...)
	mask := func(start, end int) {
		for k := start; k < end && k < n; k++ {
			if out[k] != '\n' {
				out[k] = ' '
			}
		}
	}
	for i := 0; i < n; {
		ch := runes[i]
		switch {
		case ch == '"' || ch == '\'':
			if !QuoteStartsString(runes, i) {
				i++
				continue
			}
			i = scanStringEnd(runes, i)
		case ch == '`':
			i = scanTemplateEnd(runes, i, false)
		case ch == '<' && i+3 < n && runes[i+1] == '!' && runes[i+2] == '-' && runes[i+3] == '-':
			j := i + 4
			for j+2 < n && !(runes[j] == '-' && runes[j+1] == '-' && runes[j+2] == '>') {
				j++
			}
			if j+2 < n {
				j += 3
			} else {
				j = n
			}
			mask(i, j)
			i = j
		case ch == '{' && i+2 < n && runes[i+1] == '/' && runes[i+2] == '*':
			j := i + 3
			for j+1 < n && !(runes[j] == '*' && runes[j+1] == '/') {
				j++
			}
			if j+1 < n {
				j += 2
				for j < n && (runes[j] == ' ' || runes[j] == '\t' || runes[j] == '\n') {
					j++
				}
				if j < n && runes[j] == '}' {
					j++
				}
			} else {
				j = n
			}
			mask(i, j)
			i = j
		case ch == '/' && i+1 < n && runes[i+1] == '/' && (i == 0 || runes[i-1] != ':'):
			j := scanLineCommentEnd(runes, i)
			mask(i, j)
			i = j
		case ch == '/' && i+1 < n && runes[i+1] == '*':
			j := scanBlockCommentEnd(runes, i)
			mask(i, j)
			i = j
		default:
			i++
		}
	}
	return string(out)
}

// MatchDelimiters returns the exclusive rune end offset of the balanced (), [], or {}
// group opening at startRune, respecting strings, templates, and comments.
func MatchDelimiters(text string, startRune int) int {
	return matchDelimitersRunes([]rune(text), startRune)
}

func matchDelimitersRunes(runes []rune, start int) int {
	n := len(runes)
	if start < 0 || start >= n {
		return start
	}
	var closing rune
	switch runes[start] {
	case '(':
		closing = ')'
	case '[':
		closing = ']'
	case '{':
		closing = '}'
	default:
		return start
	}
	depth := 0
	for i := start; i < n; {
		ch := runes[i]
		switch {
		case ch == '/' && i+1 < n && runes[i+1] == '/' && (i == 0 || runes[i-1] != ':'):
			i = scanLineCommentEnd(runes, i)
		case ch == '/' && i+1 < n && runes[i+1] == '*':
			i = scanBlockCommentEnd(runes, i)
		case ch == '`':
			i = scanTemplateEnd(runes, i, false)
		case (ch == '"' || ch == '\'') && QuoteStartsString(runes, i):
			i = scanStringEnd(runes, i)
		case ch == runes[start]:
			depth++
			i++
		case ch == closing:
			depth--
			if depth == 0 {
				return i + 1
			}
			i++
		default:
			i++
		}
	}
	return n
}

// TagToken represents one JSX/HTML open or close tag token in rune coordinates.
type TagToken struct {
	Kind  string // "open" or "close"
	Tag   string
	Start int // rune offset of '<'
	End   int // exclusive rune offset after '>'
}

func isIdentStartRune(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || r == '_' || r == '$'
}

func isTagNameRune(r rune) bool {
	return isIdentStartRune(r) || (r >= '0' && r <= '9') || r == '.' || r == ':' || r == '-'
}

// OpenTagEnd returns the exclusive rune end offset of the open/close tag starting at posRune.
// Handles multiline attributes, '>' inside quotes/braces, comments, and TypeScript generic
// parameters on component tags (e.g. <RadioSelection<T> value={x}>).
func OpenTagEnd(text string, posRune int) int {
	return openTagEndRunes([]rune(text), posRune)
}

func openTagEndRunes(runes []rune, pos int) int {
	n := len(runes)
	if pos < 0 || pos >= n {
		return n
	}
	i := pos + 1
	if i < n && runes[i] == '/' {
		i++
	}
	for i < n && (runes[i] == ' ' || runes[i] == '\t' || runes[i] == '\r' || runes[i] == '\n') {
		i++
	}
	if i < n && isIdentStartRune(runes[i]) {
		i++
		for i < n && isTagNameRune(runes[i]) {
			i++
		}
	}

	// Fast path when no quotes, braces, generics, or comments appear before '>'
	gtFast := -1
	hasSentinel := false
	for k := i; k < n; k++ {
		ch := runes[k]
		if ch == '>' {
			gtFast = k
			break
		}
		if ch == '"' || ch == '\'' || ch == '`' || ch == '{' || ch == '}' || ch == '<' {
			hasSentinel = true
		}
		if ch == '/' && k+1 < n && (runes[k+1] == '/' || runes[k+1] == '*') {
			hasSentinel = true
		}
	}
	if gtFast < 0 {
		return n
	}
	if !hasSentinel {
		return gtFast + 1
	}

	// Skip TypeScript generic arguments like <Select<OptionType> ...>
	for {
		j := i
		for j < n && (runes[j] == ' ' || runes[j] == '\t' || runes[j] == '\r' || runes[j] == '\n') {
			j++
		}
		if j < n && runes[j] == '<' {
			depth, k := 0, j
			for k < n {
				if runes[k] == '<' {
					depth++
				} else if runes[k] == '>' {
					if k > 0 && runes[k-1] == '=' {
						k++
						continue
					}
					depth--
					if depth == 0 {
						k++
						break
					}
				}
				k++
			}
			i = k
			continue
		}
		break
	}

	brace := 0
	for i < n {
		ch := runes[i]
		if ch == '/' && i+1 < n && runes[i+1] == '/' && (i == 0 || runes[i-1] != ':') {
			i = scanLineCommentEnd(runes, i)
			continue
		}
		if ch == '/' && i+1 < n && runes[i+1] == '*' {
			i = scanBlockCommentEnd(runes, i)
			continue
		}
		if ch == '`' {
			i = scanTemplateEnd(runes, i, false)
			continue
		}
		if (ch == '"' || ch == '\'') && QuoteStartsString(runes, i) {
			i = scanStringEnd(runes, i)
			continue
		}
		switch ch {
		case '{':
			brace++
		case '}':
			if brace > 0 {
				brace--
			}
		case '>':
			if brace == 0 {
				return i + 1
			}
		}
		i++
	}
	return n
}

// IterTags returns all JSX/HTML open and close tags outside comments and strings,
// starting from startRune (in rune offsets).
func IterTags(text string, startRune int, lexed *Lexed) []TagToken {
	if lexed == nil {
		lexed = NewLexed(text)
	}
	return iterTagsRunes(lexed.runes, startRune, lexed)
}

func iterTagsRunes(runes []rune, start int, lexed *Lexed) []TagToken {
	n := len(runes)
	var out []TagToken
	i := start
	if i < 0 {
		i = 0
	}
	for i < n {
		// Find next '<'
		j := i
		for j < n && runes[j] != '<' {
			j++
		}
		if j >= n {
			break
		}
		// Skip if inside comment or string span
		if idx := sort.Search(len(lexed.Spans), func(k int) bool {
			return lexed.Spans[k].Start > j
		}) - 1; idx >= 0 && j >= lexed.Spans[idx].Start && j < lexed.Spans[idx].End {
			i = lexed.Spans[idx].End
			continue
		}

		isClose := j+1 < n && runes[j+1] == '/'
		nameStart := j + 1
		if isClose {
			nameStart++
		}
		if nameStart >= n || !isIdentStartRune(runes[nameStart]) {
			i = j + 1
			continue
		}
		nameEnd := nameStart + 1
		for nameEnd < n && isTagNameRune(runes[nameEnd]) {
			nameEnd++
		}
		tagName := string(runes[nameStart:nameEnd])

		// Reject TypeScript generics like Array<Foo> on open tags; closing tags </X> are never generics.
		if !isClose && j > 0 {
			prev := runes[j-1]
			if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' || prev == '$' || prev == ']' {
				i = j + 1
				continue
			}
		}

		gt := openTagEndRunes(runes, j)
		kind := "open"
		if isClose {
			kind = "close"
		}
		out = append(out, TagToken{
			Kind:  kind,
			Tag:   tagName,
			Start: j,
			End:   gt,
		})
		i = j + 1
	}
	return out
}

// IterOpenTags returns only open TagTokens from startRune onward.
func IterOpenTags(text string, startRune int, lexed *Lexed) []TagToken {
	all := IterTags(text, startRune, lexed)
	out := make([]TagToken, 0, len(all))
	for _, t := range all {
		if t.Kind == "open" {
			out = append(out, t)
		}
	}
	return out
}

// TagIndex provides O(log N) lookup of the innermost open tag covering a rune offset.
type TagIndex struct {
	Lexed *Lexed
	Tags  []TagToken
	maxGT []int
}

// NewTagIndex builds a TagIndex for text.
func NewTagIndex(text string, lexed *Lexed) *TagIndex {
	if lexed == nil {
		lexed = NewLexed(text)
	}
	tags := IterOpenTags(text, 0, lexed)
	maxGT := make([]int, len(tags))
	best := -1
	for i, t := range tags {
		if t.End > best {
			best = t.End
		}
		maxGT[i] = best
	}
	return &TagIndex{Lexed: lexed, Tags: tags, maxGT: maxGT}
}

// HostAt returns the innermost open tag whose [Start, End) contains runeOffset, or nil.
func (ti *TagIndex) HostAt(runeOffset int) *TagToken {
	if ti == nil || len(ti.Tags) == 0 {
		return nil
	}
	pos := sort.Search(len(ti.Tags), func(i int) bool {
		return ti.Tags[i].Start > runeOffset
	}) - 1
	for pos >= 0 && ti.maxGT[pos] > runeOffset {
		t := ti.Tags[pos]
		if runeOffset < t.End {
			cp := t
			return &cp
		}
		pos--
	}
	return nil
}

// ElementBounds returns (openEnd, elemEnd, selfClosing, closed) in rune offsets
// for the JSX element starting at posRune.
func ElementBounds(text string, posRune int, lexed *Lexed) (int, int, bool, bool) {
	if lexed == nil {
		lexed = NewLexed(text)
	}
	return elementBoundsRunes(lexed.runes, posRune, lexed, nil, false)
}

func elementBoundsRunes(runes []rune, posRune int, lexed *Lexed, isVoid func(string) bool, foldCase bool) (int, int, bool, bool) {
	n := len(runes)
	endOpen := openTagEndRunes(runes, posRune)
	nameStart := posRune + 1
	for nameStart < n && (runes[nameStart] == '/' || runes[nameStart] == ' ' || runes[nameStart] == '\t') {
		nameStart++
	}
	nameEnd := nameStart
	if nameEnd < n && isIdentStartRune(runes[nameEnd]) {
		nameEnd++
		for nameEnd < n && isTagNameRune(runes[nameEnd]) {
			nameEnd++
		}
	}
	root := string(runes[nameStart:nameEnd])
	selfClosing := endOpen >= 2 && endOpen <= n && runes[endOpen-2] == '/' && runes[endOpen-1] == '>'
	if selfClosing || (isVoid != nil && isVoid(root)) {
		return endOpen, endOpen, true, true
	}

	stack := []string{root}
	tagEq := func(a, b string) bool {
		return a == b || (foldCase && strings.EqualFold(a, b))
	}
	for _, tok := range iterTagsRunes(runes, endOpen, lexed) {
		if tok.Kind == "open" {
			if (tok.End >= 2 && tok.End <= n && runes[tok.End-2] == '/' && runes[tok.End-1] == '>') ||
				(isVoid != nil && isVoid(tok.Tag)) {
				continue
			}
			stack = append(stack, tok.Tag)
			continue
		}
		if len(stack) > 0 && tagEq(stack[len(stack)-1], tok.Tag) {
			stack = stack[:len(stack)-1]
		} else {
			for idx := len(stack) - 1; idx >= 0; idx-- {
				if tagEq(stack[idx], tok.Tag) {
					stack = stack[:idx]
					break
				}
			}
		}
		if len(stack) == 0 {
			return endOpen, tok.End, false, true
		}
	}
	return endOpen, n, false, false
}

// UnclosedTagIsTypeParameters reports whether an unclosed `<Ident...>` at tagStartRune
// is provably a TypeScript type-parameter list (e.g. `<T extends X>(...) =>`).
func UnclosedTagIsTypeParameters(text string, tagStartRune int) bool {
	runes := []rune(text)
	n := len(runes)
	if tagStartRune < 0 || tagStartRune >= n || runes[tagStartRune] != '<' {
		return false
	}
	i := tagStartRune + 1
	for i < n && (runes[i] == ' ' || runes[i] == '\t') {
		i++
	}
	if i >= n || !isIdentStartRune(runes[i]) {
		return false
	}
	i++
	for i < n && isTagNameRune(runes[i]) {
		i++
	}
	identEnd := i
	limit := tagStartRune + 500
	if limit > n {
		limit = n
	}
	depth := 1
	for i < limit {
		ch := runes[i]
		if ch == '<' {
			depth++
		} else if ch == '>' {
			if i > 0 && runes[i-1] == '=' {
				i++
				continue
			}
			depth--
			if depth == 0 {
				break
			}
		}
		i++
	}
	if i >= limit || depth != 0 {
		return false
	}
	interior := string(runes[identEnd:i])
	if typeParamAttrRE.MatchString(interior) || strings.Contains(interior, "/") {
		return false
	}
	tailEnd := i + 1 + 40
	if tailEnd > n {
		tailEnd = n
	}
	tail := strings.TrimLeftFunc(string(runes[i+1:tailEnd]), unicode.IsSpace)
	return strings.HasPrefix(tail, "(")
}

type parsedOpenTagAttr struct {
	name        string
	value       string
	hasValue    bool
	kind        byte
	spaceBefore bool
	tightEq     bool
	closed      bool
}

func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

// parseOpenTagAttrs scans an open tag into ordered attributes and top-level spread expressions.
func parseOpenTagAttrs(openTag string) ([]parsedOpenTagAttr, []string) {
	var attrs []parsedOpenTagAttr
	var spreads []string
	n := len(openTag)
	i := 0
	if lt := strings.IndexByte(openTag, '<'); lt >= 0 {
		i = lt + 1
		for i < n && !isSpaceByte(openTag[i]) && openTag[i] != '>' && openTag[i] != '/' {
			i++
		}
	}
	for i < n {
		spaceBefore := false
		for i < n && (isSpaceByte(openTag[i]) || openTag[i] == '/') {
			if isSpaceByte(openTag[i]) {
				spaceBefore = true
			}
			i++
		}
		if i >= n || openTag[i] == '>' {
			break
		}
		if openTag[i] == '{' {
			start, j := i, i+1
			for j < n && openTag[j] != '}' {
				j++
			}
			if j < n {
				j++
			}
			raw := openTag[start:j]
			if strings.HasPrefix(strings.TrimSpace(raw), "{...") {
				inner := strings.TrimSpace(raw[1 : len(raw)-1])
				spreads = append(spreads, strings.TrimSpace(strings.TrimPrefix(inner, "...")))
			}
			attrs = append(attrs, parsedOpenTagAttr{name: raw, spaceBefore: spaceBefore})
			i = j
			continue
		}
		nameStart := i
		for i < n && !isSpaceByte(openTag[i]) && openTag[i] != '=' && openTag[i] != '>' && openTag[i] != '/' {
			i++
		}
		name := openTag[nameStart:i]
		j := i
		for j < n && isSpaceByte(openTag[j]) {
			j++
		}
		if j >= n || openTag[j] != '=' {
			if name != "" {
				attrs = append(attrs, parsedOpenTagAttr{name: name, spaceBefore: spaceBefore})
			}
			continue
		}
		attr := parsedOpenTagAttr{name: name, hasValue: true, spaceBefore: spaceBefore, tightEq: j == i}
		j++
		for j < n && isSpaceByte(openTag[j]) {
			j++
		}
		if j < n {
			ch := openTag[j]
			attr.kind = ch
			if ch == '"' || ch == '\'' || ch == '{' {
				closing := ch
				if ch == '{' {
					closing = '}'
				}
				vStart := j + 1
				j = vStart
				for j < n && openTag[j] != closing {
					j++
				}
				attr.value = openTag[vStart:j]
				if j < n {
					attr.closed = true
					j++
				}
			} else {
				attr.kind = 'u'
				vStart := j
				for j < n && !isSpaceByte(openTag[j]) && openTag[j] != '>' {
					j++
				}
				attr.value = openTag[vStart:j]
				attr.closed = true
			}
		}
		i = j
		if name != "" {
			attrs = append(attrs, attr)
		}
	}
	return attrs, spreads
}

type markupDraftSpec struct {
	tag, kind, name, nameSource string
	start, end, openEnd         int
	hasEvent                    bool
	anchor                      string
	maxLines                    int
	displayHintOpen             string
	applyDisplayHint            bool
}

func newMarkupDraftRow(relPath string, ridx *RuneIndex, spec markupDraftSpec, condHints []ConditionHint) (DraftControl, bool) {
	startLine, startCol := ridx.LineColAtRune(spec.start)
	endLine := ridx.LineAtRune(maxInt(spec.end-1, spec.start))
	if spec.maxLines > 0 && endLine-startLine > spec.maxLines {
		return DraftControl{}, false
	}
	anchor := spec.anchor
	if anchor == "" {
		anchor = strings.TrimRight(ridx.SliceRunes(spec.start, spec.end), "\n")
	}
	row := DraftControl{
		File:         relPath,
		Line:         startLine,
		EndLine:      endLine,
		Column:       startCol,
		Tag:          spec.tag,
		Kind:         spec.kind,
		Name:         spec.name,
		NameSource:   spec.nameSource,
		Anchor:       anchor,
		HasEvent:     spec.hasEvent,
		SourceOffset: spec.start,
		SourceEnd:    spec.end,
		NodeStart:    spec.start,
		NodeEnd:      spec.end,
		NodeOpenEnd:  spec.openEnd,
	}
	if spec.applyDisplayHint {
		if hints := DisplayHint(spec.displayHintOpen, spec.tag, spec.name, anchor); len(hints) > 0 {
			row.KindNeedsReview = true
			row.DisplayHint = strings.Join(hints, ", ")
			row.NeedsAIConfirm = true
		}
	}
	if ch := filterConditionHints(condHints, relPath, startLine, endLine); len(ch) > 0 {
		row.ConditionHints = ch
	}
	return row, true
}

func isRegexSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\f' || r == '\r'
}

func runeEqualFold(a, b rune) bool {
	if a == b {
		return true
	}
	if a >= 'A' && a <= 'Z' {
		a += 'a' - 'A'
	}
	if b >= 'A' && b <= 'Z' {
		b += 'a' - 'A'
	}
	return a == b
}

func markupElementEndRunes(runes []rune, tag string, gtRune int, selfClosing bool) int {
	if selfClosing || HTMLVoidTags[strings.ToLower(tag)] {
		return gtRune + 1
	}
	low := strings.ToLower(tag)
	depth := 1
	for _, tok := range scanMarkupBoundTokens(runes) {
		if tok.start <= gtRune || tok.tag != low {
			continue
		}
		if !tok.close {
			depth++
			continue
		}
		depth--
		if depth == 0 {
			return tok.end
		}
	}
	return len(runes)
}

type markupBoundToken struct {
	close bool
	tag   string
	start int
	end   int
}

func scanMarkupBoundTokens(runes []rune) []markupBoundToken {
	n := len(runes)
	var out []markupBoundToken
	for i := 0; i < n; i++ {
		if runes[i] != '<' {
			continue
		}
		k := i + 1
		closing := k < n && runes[k] == '/'
		if closing {
			k++
		}
		for k < n && isRegexSpace(runes[k]) {
			k++
		}
		nameStart := k
		for k < n && !isRegexSpace(runes[k]) && runes[k] != '>' && (closing || runes[k] != '/') {
			k++
		}
		if nameStart == k {
			continue
		}
		name := strings.ToLower(string(runes[nameStart:k]))
		if closing {
			for k < n && isRegexSpace(runes[k]) {
				k++
			}
			if k < n && runes[k] == '>' {
				out = append(out, markupBoundToken{close: true, tag: name, start: i, end: k + 1})
			}
			continue
		}
		if k < n && (isRegexSpace(runes[k]) || runes[k] == '/' || runes[k] == '>') {
			out = append(out, markupBoundToken{tag: name, start: i, end: k + 1})
		}
	}
	return out
}

func buildMarkupElementEnds(runes []rune) map[int]int {
	stacks := make(map[string][]int)
	ends := make(map[int]int)
	for _, tok := range scanMarkupBoundTokens(runes) {
		if !tok.close {
			stacks[tok.tag] = append(stacks[tok.tag], tok.start)
			continue
		}
		st := stacks[tok.tag]
		if len(st) == 0 {
			continue
		}
		openStart := st[len(st)-1]
		stacks[tok.tag] = st[:len(st)-1]
		ends[openStart] = tok.end
	}
	return ends
}

// trimTrailingKeySegments drops trailing key segments while more than one remains.
func trimTrailingKeySegments(parts []string, isTrailing func(string) bool) []string {
	for len(parts) > 1 && isTrailing(strings.ToLower(parts[len(parts)-1])) {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func tagFallbackName(tag string) string {
	var segs []string
	for _, x := range strings.Split(tag, ".") {
		if x != "" {
			segs = append(segs, x)
		}
	}
	segs = trimTrailingKeySegments(segs, func(s string) bool {
		return StructuralWords[s] || s == "items" || s == "group" || s == "separator"
	})
	if len(segs) == 0 {
		return ""
	}
	return segs[len(segs)-1]
}

func isWordByte(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_'
}

func isAttrNameStartByte(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '_' || b == ':'
}

func isAttrNameByte(b byte) bool {
	return isAttrNameStartByte(b) || (b >= '0' && b <= '9') || b == '.' || b == '-'
}

func jsxAttrValue(tagText, name string) string {
	needle := name + "="
	for i := 1; i < len(tagText); i++ {
		if !isSpaceByte(tagText[i-1]) || !strings.HasPrefix(tagText[i:], needle) {
			continue
		}
		j := i + len(needle)
		if j >= len(tagText) {
			continue
		}
		closing := byte(0)
		switch tagText[j] {
		case '"', '\'':
			closing = tagText[j]
		case '{':
			closing = '}'
		}
		if k := strings.IndexByte(tagText[j+1:], closing); closing != 0 && k >= 0 {
			return strings.TrimSpace(tagText[j+1 : j+1+k])
		}
	}
	return ""
}

func markupAttrValue(attrText, name string) string {
	n := len(attrText)
	for i := 0; i+len(name) <= n; i++ {
		if !strings.HasPrefix(attrText[i:], name) {
			continue
		}
		if i > 0 && isWordByte(attrText[i-1]) == isWordByte(name[0]) {
			continue
		}
		if i == 0 && !isWordByte(name[0]) {
			continue
		}
		j := i + len(name)
		for j < n && isSpaceByte(attrText[j]) {
			j++
		}
		if j >= n || attrText[j] != '=' {
			continue
		}
		for j++; j < n && isSpaceByte(attrText[j]); j++ {
		}
		if j >= n {
			continue
		}
		switch attrText[j] {
		case '"', '\'':
			if k := strings.IndexByte(attrText[j+1:], attrText[j]); k >= 0 {
				return attrText[j+1 : j+1+k]
			}
		case '{':
			if k := strings.IndexByte(attrText[j+1:], '}'); k >= 0 {
				return attrText[j+1 : j+1+k]
			}
		default:
			if attrText[j] == '>' {
				continue
			}
			k := j
			for k < n && !isSpaceByte(attrText[k]) && attrText[k] != '>' {
				k++
			}
			return attrText[j:k]
		}
	}
	return ""
}

// ParseAttrs extracts named attribute values and raw spread expressions from an open tag string.
func ParseAttrs(openTag string) (map[string]string, []string) {
	values := make(map[string]string)
	n := len(openTag)
	for pos := 0; pos < n; {
		i := pos
		for i < n && !isAttrNameStartByte(openTag[i]) {
			i++
		}
		if i >= n {
			break
		}
		j := i + 1
		for j < n && isAttrNameByte(openTag[j]) {
			j++
		}
		k := j
		for k < n && isSpaceByte(openTag[k]) {
			k++
		}
		if k >= n || openTag[k] != '=' {
			pos = i + 1
			continue
		}
		for k++; k < n && isSpaceByte(openTag[k]); k++ {
		}
		if k >= n {
			break
		}
		quote := openTag[k]
		if quote == '{' {
			quote = '}'
		} else if quote != '"' && quote != '\'' {
			pos = i + 1
			continue
		}
		e := strings.IndexByte(openTag[k+1:], quote)
		if e < 0 {
			pos = i + 1
			continue
		}
		values[openTag[i:j]] = openTag[k+1 : k+1+e]
		pos = k + 1 + e + 1
	}
	var spreads []string
	for _, m := range spreadRE.FindAllStringSubmatch(openTag, -1) {
		spreads = append(spreads, strings.TrimSpace(m[1]))
	}
	return values, spreads
}

// scanBracesRunes returns the end rune of a brace block starting at start and whether it closed.
func scanBracesRunes(runes []rune, start int, handleEscapes bool) (int, bool) {
	depth := 0
	var quote rune
	n := len(runes)
	for i := start; i < n; i++ {
		ch := runes[i]
		if quote != 0 {
			if handleEscapes && ch == '\\' {
				i++
				continue
			}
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
				return i + 1, false
			}
			if depth == 0 {
				return i + 1, true
			}
		}
	}
	return n, depth == 0 && quote == 0
}

func skipBracesRunes(runes []rune, i int) int {
	end, _ := scanBracesRunes(runes, i, true)
	return end
}

func stripOuterDelims(expr string, open, close byte, check func(string) bool, repeat bool) string {
	s := strings.TrimSpace(expr)
	for len(s) > 1 && s[0] == open && s[len(s)-1] == close {
		if !check(s) {
			break
		}
		s = strings.TrimSpace(s[1 : len(s)-1])
		if !repeat {
			break
		}
	}
	return s
}

// HighSuspicionHost reports whether tag is a non-standard lowercase HTML element (e.g. div/span/li).
func HighSuspicionHost(tag string) bool {
	if tag == "" || tag != strings.ToLower(tag) {
		return false
	}
	if strings.ContainsAny(tag, "-.:") {
		return false
	}
	return !StandardControlTags[tag]
}

// DisabledInteractiveAttribute reports whether an interactive attribute at runeOffset
// is explicitly assigned false (e.g. contentEditable={false}).
func DisabledInteractiveAttribute(text string, runeOffset int, match string) bool {
	if !strings.Contains(match, "=") {
		return false
	}
	ridx := NewRuneIndex(text)
	bOff := ridx.RuneToByte(runeOffset)
	if bOff >= len(text) {
		return false
	}
	return disabledAttrRE.MatchString(text[bOff:])
}
