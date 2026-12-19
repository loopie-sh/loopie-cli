package semanticv4

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/loopie/cli/pkg/evidence"
)

// FileScanStat records the per-file accounting disposition for denominator conservation.
type FileScanStat struct {
	Path        string `json:"path"`
	Language    string `json:"language"`
	Adapter     string `json:"adapter"`     // "jsx", "vue", "svelte", "astro", "html", "other_source"
	Disposition string `json:"disposition"` // "drafted", "display_only", "other_source"
	Controls    int    `json:"controls"`
}

// ScanResult is the unified Stage 2A read-only static scan output.
type ScanResult struct {
	Inventory               *InventoryResult            `json:"inventory"`
	ASTIndex                map[string]*ASTFileIndex    `json:"ast_index,omitempty"`
	Controls                []DraftControl              `json:"controls"`
	Conservation            evidence.ConservationLedger `json:"conservation"`
	VersionLock             evidence.VersionContentLock `json:"version_lock"`
	FileStats               []FileScanStat              `json:"file_stats"`
	AdapterCounts           map[string]int              `json:"adapter_counts"`
	PureContainerMislabeled int                         `json:"pure_container_mislabeled"`
}

var draftSkipMarkers = []string{
	".test.", ".spec.", ".stories.", "__tests__", "__snapshots__", "__mocks__",
}

var passiveContainerTagSet = map[string]bool{
	"div": true, "span": true, "section": true, "article": true, "main": true,
	"header": true, "footer": true, "aside": true, "nav": true, "p": true,
	"ul": true, "ol": true, "li": true, "dl": true, "dt": true, "dd": true,
	"table": true, "thead": true, "tbody": true, "tfoot": true, "tr": true,
	"td": true, "th": true, "h1": true, "h2": true, "h3": true, "h4": true,
	"h5": true, "h6": true, "figure": true, "figcaption": true, "hr": true, "br": true,
}

func isDraftPathSkipped(rel string) bool {
	for _, marker := range draftSkipMarkers {
		if strings.Contains(rel, marker) {
			return true
		}
	}
	return false
}

// isPureContainerControl reports whether a drafted control looks like a passive layout container
// without any event, interactive role, or focusable binding (used for 0% mislabel verification).
func isPureContainerControl(c DraftControl) bool {
	lowTag := strings.ToLower(c.Tag)
	if !passiveContainerTagSet[lowTag] {
		return false
	}
	if c.HasEvent {
		return false
	}
	open := c.Anchor
	if idx := strings.IndexByte(open, '>'); idx >= 0 {
		open = open[:idx+1]
	}
	if InteractiveHintRE.MatchString(open) ||
		vueEventRE.MatchString(open) ||
		vueModelRE.MatchString(open) ||
		htmlEventRE.MatchString(open) ||
		svelteEventRE.MatchString(open) ||
		astroEventRE.MatchString(open) {
		return false
	}
	role := strings.ToLower(strings.Trim(MarkupAttrValue(open, "role"), "'\" "))
	if interactiveTriggerRoles[role] {
		return false
	}
	return true
}

func hasSPAComponentFramework(frameworks []FrameworkKind) bool {
	for _, fw := range frameworks {
		switch fw {
		case FrameworkNextAppRouter, FrameworkNextPagesRouter, FrameworkViteReact,
			FrameworkVue, FrameworkNuxt, FrameworkSvelte, FrameworkSvelteKit,
			FrameworkAstro, FrameworkAngular:
			return true
		}
	}
	return false
}

// vendor_filter -> inventory -> ast_index -> per-framework draft_* -> i18n -> conservation ledger.
// It never writes any file into projectRoot.
func ScanProject(projectRoot string, opts ScanOptions) (*ScanResult, error) {
	inv, textsByPath, rawLenByPath, err := scanInventoryWithTexts(projectRoot, opts)
	if err != nil {
		return nil, err
	}

	absRoot, err := filepath.Abs(projectRoot)
	if err != nil {
		return nil, fmt.Errorf("semanticv4: resolve root: %w", err)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return nil, fmt.Errorf("semanticv4: eval root symlinks: %w", err)
	}

	astIdx, err := scanASTTree(realRoot, DefaultMaxASTFileBytes, textsByPath, rawLenByPath)
	if err != nil {
		return nil, fmt.Errorf("semanticv4: scan ast tree: %w", err)
	}
	aliases := LoadPathAliases(realRoot)
	resolver := NewI18nResolver(realRoot)

	known := make(map[string]bool, len(inv.Files))
	for _, f := range inv.Files {
		known[f.Path] = true
	}
	judge := NewComponentJudge(realRoot, astIdx, known, aliases)

	// Index condition hints per file for O(1) lookup
	hintsByFile := make(map[string][]ConditionHint)
	for _, h := range inv.ConditionHints {
		hintsByFile[h.Path] = append(hintsByFile[h.Path], h)
	}

	// Determine whether HTML / Svelte adapters are enabled.
	// Plain HTML, hash-routed static HTML, and server-rendered template apps (no SPA component framework)
	// auto-enable the HTML adapter so ScanProject discovers interactive controls out of the box.
	includeHTML := opts.IncludeHTML || inv.Framework == FrameworkPlainHTML || !hasSPAComponentFramework(inv.Frameworks)
	includeSvelte := opts.IncludeSvelte || inv.Framework == FrameworkSvelte || inv.Framework == FrameworkSvelteKit

	var controls []DraftControl
	fileStats := make([]FileScanStat, 0, len(inv.Files))
	adapterCounts := make(map[string]int)
	addStat := func(rel, lang, adapter, disp string, n int) {
		fileStats = append(fileStats, FileScanStat{Path: rel, Language: lang, Adapter: adapter, Disposition: disp, Controls: n})
	}

	svelteDrafts := make(map[string][]DraftControl)
	var svelteOrder []string

	displayOnlyCount := 0
	processedCount := 0

	for _, f := range inv.Files {
		rel := f.Path
		lower := strings.ToLower(rel)
		ext := strings.ToLower(path.Ext(rel))

		if isDraftPathSkipped(rel) {
			addStat(rel, f.Language, "other_source", "other_source", 0)
			processedCount++
			continue
		}

		adapter := ""
		switch {
		case ext == ".tsx" || ext == ".jsx" || (ext == ".js" && !strings.HasSuffix(lower, ".config.js") && !strings.HasSuffix(lower, ".min.js")):
			adapter = "jsx"
		case ext == ".vue":
			adapter = "vue"
		case ext == ".astro":
			adapter = "astro"
		case ext == ".svelte" && includeSvelte:
			adapter = "svelte"
		case strings.HasSuffix(lower, ".component.html"):
			adapter = "html"
		case ServerTemplateExts[ext] && includeHTML:
			adapter = "html"
		default:
			adapter = "other_source"
		}

		if adapter == "other_source" {
			addStat(rel, f.Language, "other_source", "other_source", 0)
			processedCount++
			continue
		}

		text, ok := textsByPath[rel]
		if !ok {
			fullPath := filepath.Join(realRoot, filepath.FromSlash(rel))
			raw, rerr := os.ReadFile(fullPath)
			if rerr != nil {
				// File vanished or unreadable after inventory; account as other_source without silently dropping.
				addStat(rel, f.Language, adapter, "other_source", 0)
				processedCount++
				continue
			}
			text = NormalizeText(raw)
		}
		judge.SetFileText(rel, text)
		fileHints := hintsByFile[rel]

		var drafted []DraftControl
		switch adapter {
		case "jsx":
			lexed := NewLexed(text)
			drafted, _, _, _ = DraftJSXFile(rel, text, lexed, resolver, judge, fileHints)
		case "vue":
			drafted = DraftVueFile(rel, text, resolver, fileHints)
		case "astro":
			drafted = DraftAstroFile(rel, text, resolver, fileHints)
		case "html":
			drafted = DraftHTMLFile(rel, text, resolver, fileHints)
		case "svelte":
			drafted = DraftSvelteFile(rel, text, resolver, fileHints)
			svelteDrafts[rel] = drafted
			svelteOrder = append(svelteOrder, rel)
			// Defer adding svelte controls until after all files are scanned
			continue
		}

		controls = append(controls, drafted...)
		adapterCounts[adapter] += len(drafted)
		disp := "drafted"
		if len(drafted) == 0 {
			disp = "display_only"
			displayOnlyCount++
		}
		addStat(rel, f.Language, adapter, disp, len(drafted))
		processedCount++
	}

	// Finalize Svelte files
	if len(svelteOrder) > 0 {
		for _, rel := range svelteOrder {
			drafted := svelteDrafts[rel]
			controls = append(controls, drafted...)
			adapterCounts["svelte"] += len(drafted)
			disp := "drafted"
			if len(drafted) == 0 {
				disp = "display_only"
				displayOnlyCount++
			}
			addStat(rel, "svelte", "svelte", disp, len(drafted))
			processedCount++
		}
	}

	sort.Slice(fileStats, func(i, j int) bool {
		return fileStats[i].Path < fileStats[j].Path
	})

	pureContainerMislabeled := 0
	for _, c := range controls {
		if isPureContainerControl(c) {
			pureContainerMislabeled++
		}
	}

	conservation := evidence.ConservationLedger{
		Participating:    len(inv.Files),
		Expected:         len(inv.Files),
		Processed:        processedCount,
		SilentSkipped:    len(inv.Files) - processedCount,
		DisplayOnly:      displayOnlyCount,
		UnreferencedFile: 0,
		Gated:            0,
	}
	if err := conservation.Validate(); err != nil {
		return nil, fmt.Errorf("semanticv4: conservation violation: %w", err)
	}

	return &ScanResult{
		Inventory:               inv,
		ASTIndex:                astIdx,
		Controls:                controls,
		Conservation:            conservation,
		VersionLock:             inv.ToVersionContentLock(),
		FileStats:               fileStats,
		AdapterCounts:           adapterCounts,
		PureContainerMislabeled: pureContainerMislabeled,
	}, nil
}
