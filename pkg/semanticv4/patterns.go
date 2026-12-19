package semanticv4

import "regexp"

// eventNameAlternation is the shared event-name core used by framework event regexes.
// Each framework appends its own extra names while keeping its exact syntax prefix.
const eventNameAlternation = `click|change|input|submit|keydown|keyup|mousedown|mouseup`

var (
	// Shared markup block and text-cleaning patterns.
	markupScriptRE    = regexp.MustCompile(`(?is)<script\b[^>]*>([\s\S]*?)</script\s*>`)
	markupStyleRE     = regexp.MustCompile(`(?is)<style\b[^>]*>[\s\S]*?</style\s*>`)
	markupCommentRE   = regexp.MustCompile(`(?s)<!--[\s\S]*?-->`)
	markupBlockMaskRE = regexp.MustCompile(`(?is)<script\b[^>]*>[\s\S]*?</script\s*>|<style\b[^>]*>[\s\S]*?</style\s*>|<!--[\s\S]*?-->`)
	astroFenceRE      = regexp.MustCompile(`^[ \t]*---[ \t]*(?:\n|$)`)
	selfClosingEndRE  = regexp.MustCompile(`/\s*>$`)
	tagStripRE        = regexp.MustCompile(`<[^>]*>`)
	braceStripRE      = regexp.MustCompile(`\{[^{}]*\}`)
	braceExprRE       = regexp.MustCompile(`\{([^{}]*)\}`)
	focusableRE       = regexp.MustCompile(`(?i)\btabindex=|\baria-label=|\bdata-testid=`)
	jsxFocusableRE    = regexp.MustCompile(`\btabIndex=|\baria-label=|\bdata-testid=`)
)

var (
	// lowTagInteractiveRoles is the shared low-tag interactive role set (without link).
	lowTagInteractiveRoles = map[string]bool{
		"button": true, "dialog": true, "menu": true, "listbox": true, "switch": true,
		"tab": true, "checkbox": true, "radio": true, "menuitem": true, "option": true,
		"combobox": true, "toolbar": true,
	}
	// interactiveTriggerRoles includes link, slider, and spinbutton for explicit trigger checks.
	interactiveTriggerRoles = map[string]bool{
		"button": true, "link": true, "menuitem": true, "option": true, "checkbox": true,
		"radio": true, "tab": true, "switch": true, "combobox": true, "listbox": true,
		"dialog": true, "menu": true, "toolbar": true, "slider": true, "spinbutton": true,
	}
)

func isInteractiveRole(role string, includeLink bool) bool {
	return lowTagInteractiveRoles[role] || (includeLink && role == "link")
}

func roleKind(role string, menuitemButton bool) string {
	switch role {
	case "switch", "checkbox", "radio":
		return "switch"
	case "link":
		return "link"
	case "button":
		return "button"
	case "menuitem":
		if menuitemButton {
			return "button"
		}
		return "interaction"
	default:
		return "interaction"
	}
}

func vueRoleKind(role string) string {
	switch role {
	case "switch", "checkbox", "radio":
		return "switch"
	default:
		return "interaction"
	}
}

func mergeSkipDirs(base map[string]bool, extra map[string]bool) map[string]bool {
	out := make(map[string]bool, len(base)+len(extra))
	for k := range base {
		out[k] = true
	}
	for k := range extra {
		out[k] = true
	}
	return out
}

var (
	baseSkipDirs = map[string]bool{
		".git": true, "node_modules": true, "dist": true, "build": true,
		"coverage": true, ".next": true, ".nuxt": true, "vendor": true,
		"__pycache__": true,
	}
	// SkipDirs matches source_inventory.py SKIP.
	SkipDirs = mergeSkipDirs(baseSkipDirs, map[string]bool{
		".venv": true, "tests": true, "__tests__": true,
	})
	astSkipDirs = mergeSkipDirs(baseSkipDirs, map[string]bool{
		"out": true, ".turbo": true, ".vite": true, ".pnpm-store": true,
		".playwright-browsers": true,
	})
	i18nSkipDirs = mergeSkipDirs(baseSkipDirs, map[string]bool{
		".svelte-kit": true, ".output": true, "out": true, ".vercel": true,
		".turbo": true, ".cache": true, ".gitlab": true,
		"test": true, "tests": true, "__tests__": true,
	})
)
