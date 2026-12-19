package contextgen

import (
	"fmt"
	"os"
	"path/filepath"
)

func InjectContextMeta(appId string, resp map[string]interface{}, baseDirs ...string) map[string]interface{} {
	if resp == nil {
		return resp
	}
	baseDir := "."
	if len(baseDirs) > 0 && baseDirs[0] != "" {
		baseDir = baseDirs[0]
	}

	jsonPath := filepath.Join(baseDir, ".loopie", "contexts", fmt.Sprintf("%s.json", appId))
	mdPath := filepath.Join(baseDir, ".loopie", "contexts", fmt.Sprintf("%s.md", appId))
	eventsPath := filepath.Join(baseDir, ".loopie", "contexts", fmt.Sprintf("%s.events.json", appId))
	semanticPath := filepath.Join(baseDir, ".loopie", "contexts", fmt.Sprintf("%s.semantic.json", appId))

	hasJson := false
	hasMd := false
	hasEvents := false
	hasSemantic := false
	if _, err := os.Stat(jsonPath); err == nil {
		hasJson = true
	}
	if _, err := os.Stat(mdPath); err == nil {
		hasMd = true
	}
	if _, err := os.Stat(eventsPath); err == nil {
		hasEvents = true
	}
	if _, err := os.Stat(semanticPath); err == nil {
		hasSemantic = true
	}

	if hasJson || hasMd || hasEvents || hasSemantic {
		meta := map[string]interface{}{
			"context_available": true,
			"context_json":      fmt.Sprintf(".loopie/contexts/%s.json", appId),
			"context_md":        fmt.Sprintf(".loopie/contexts/%s.md", appId),
			"events_json":       fmt.Sprintf(".loopie/contexts/%s.events.json", appId),
			"alignment_guide":   "Prefer .loopie/contexts/<app_id>.semantic.json (V3 SSOT) when present, use .md for business JTBD and OEC funnel diagnosis, .events.json for SDK event binding, and .json for deterministic control ID mapping; put legacy event_id -> current event_id aliases in .loopie/event-aliases.json.",
			"edit_guide":        fmt.Sprintf("After updating semantics, run 'loopie context apply --file ...' (or edit .loopie/contexts/%s.md directly) and run 'loopie context push' to sync. Run 'loopie files --json' to inspect all managed files.", appId),
			"files_command":     "loopie files --json",
		}
		if hasSemantic {
			meta["semantic_json"] = fmt.Sprintf(".loopie/contexts/%s.semantic.json", appId)
			meta["authoritative_source"] = "semantic_v3"
		} else if hasMd {
			meta["authoritative_source"] = "context_markdown"
		}
		resp["context_meta"] = meta
	}
	return resp
}

func GetContextMeta(appId string, baseDirs ...string) map[string]interface{} {
	baseDir := "."
	if len(baseDirs) > 0 && baseDirs[0] != "" {
		baseDir = baseDirs[0]
	}

	jsonPath := filepath.Join(baseDir, ".loopie", "contexts", fmt.Sprintf("%s.json", appId))
	mdPath := filepath.Join(baseDir, ".loopie", "contexts", fmt.Sprintf("%s.md", appId))
	eventsPath := filepath.Join(baseDir, ".loopie", "contexts", fmt.Sprintf("%s.events.json", appId))
	semanticPath := filepath.Join(baseDir, ".loopie", "contexts", fmt.Sprintf("%s.semantic.json", appId))

	hasJson := false
	hasMd := false
	hasEvents := false
	hasSemantic := false
	if _, err := os.Stat(jsonPath); err == nil {
		hasJson = true
	}
	if _, err := os.Stat(mdPath); err == nil {
		hasMd = true
	}
	if _, err := os.Stat(eventsPath); err == nil {
		hasEvents = true
	}
	if _, err := os.Stat(semanticPath); err == nil {
		hasSemantic = true
	}

	res := map[string]interface{}{
		"context_available": hasJson || hasMd || hasEvents || hasSemantic,
		"alignment_guide":   fmt.Sprintf("Prefer .loopie/contexts/%s.semantic.json (V3 SSOT) when present, use .md for business JTBD and OEC funnel diagnosis, .events.json for SDK event binding, and .json for deterministic control ID mapping; put legacy event_id -> current event_id aliases in .loopie/event-aliases.json.", appId),
		"edit_guide":        fmt.Sprintf("After updating semantics, run 'loopie context apply --file ...' (or edit .loopie/contexts/%s.md directly) and run 'loopie context push' to sync. Run 'loopie files --json' to inspect all managed files.", appId),
		"files_command":     "loopie files --json",
	}
	if hasSemantic {
		res["semantic_json"] = fmt.Sprintf(".loopie/contexts/%s.semantic.json", appId)
		res["authoritative_source"] = "semantic_v3"
	} else if hasMd {
		res["authoritative_source"] = "context_markdown"
	}
	if hasJson {
		res["context_json"] = fmt.Sprintf(".loopie/contexts/%s.json", appId)
	}
	if hasMd {
		res["context_md"] = fmt.Sprintf(".loopie/contexts/%s.md", appId)
	}
	if hasEvents {
		res["events_json"] = fmt.Sprintf(".loopie/contexts/%s.events.json", appId)
	}
	return res
}
