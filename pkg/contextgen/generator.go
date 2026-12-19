package contextgen

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/extractor"
	"github.com/loopie/cli/pkg/scanner"
	"github.com/loopie/cli/pkg/taxonomy"
)

// LegacyHint records historical heuristic rule inference with explicit provenance fingerprint.
// It is explicitly marked as a preliminary hint (legacy_hint) that requires external Agent or human verification.
type LegacyHint struct {
	Role        string  `json:"role,omitempty"`
	Provenance  string  `json:"provenance"`
	Confidence  float64 `json:"confidence"`
	Description string  `json:"description,omitempty"`
}

type ControlItem struct {
	ID             string      `json:"id"`
	EventID        string      `json:"event_id,omitempty"`
	Tag            string      `json:"tag"`
	Text           string      `json:"text"`
	Label          string      `json:"label,omitempty"`
	Role           string      `json:"role"`
	ConversionRole string      `json:"conversion_role,omitempty"` // legacy compatibility
	LegacyHint     *LegacyHint `json:"legacy_hint,omitempty"`     // Explicitly marks heuristic source fingerprint (heuristic_v1_legacy)
	Description    string      `json:"description"`
	ActionHint     string      `json:"action_hint,omitempty"`
	Handler        string      `json:"handler,omitempty"`
	Region         string      `json:"region,omitempty"`
	SourceLoc      string      `json:"source_loc,omitempty"`
}

type RouteDict struct {
	RoutePath      string                 `json:"route_path"`
	Name           string                 `json:"name"`
	ViewType       string                 `json:"view_type,omitempty"`
	TotalControls  int                    `json:"total_controls"`
	OecActions     []string               `json:"oec_actions"`
	ControlsByID   map[string]ControlItem `json:"controls_by_id"`
	ControlsByText map[string]string      `json:"controls_by_text"`
}

type UIDictionary struct {
	Schema           string                    `json:"$schema"`
	CLIVersion       string                    `json:"cli_version"`
	AppID            string                    `json:"app_id"`
	AppName          string                    `json:"app_name"`
	Framework        string                    `json:"framework"`
	TotalPages       int                       `json:"total_pages"`
	TotalControls    int                       `json:"total_controls"`
	TotalOEC         int                       `json:"total_oec"`
	DeclaredFeatures []scanner.DeclaredFeature `json:"declared_features,omitempty"`
	Routes           map[string]RouteDict      `json:"routes"`
}

type ProjectContextResult struct {
	TotalPages      int    `json:"totalPages"`
	TotalButtons    int    `json:"totalButtons"`
	TotalOEC        int    `json:"totalOEC"`
	FilePath        string `json:"filePath"`
	JsonPath        string `json:"jsonPath"`
	EventPath       string `json:"eventPath"`
	EvidencePath    string `json:"evidencePath,omitempty"`
	RelPath         string `json:"relPath"`
	RelJsonPath     string `json:"relJsonPath"`
	RelEventPath    string `json:"relEventPath"`
	RelEvidencePath string `json:"relEvidencePath,omitempty"`
}

func GenerateRoutePrefix(routePath string) string {
	if routePath == "" || routePath == "/" || routePath == "/index" || routePath == "/home" {
		return "home"
	}
	if strings.Contains(routePath, "404") {
		return "p404"
	}
	if strings.Contains(routePath, "about") {
		return "about"
	}

	clean := regexp.MustCompile(`^/(?:tools|modules|pages|views)/`).ReplaceAllString(routePath, "")
	clean = strings.Trim(clean, "/")
	if strings.HasPrefix(clean, "@") && !strings.Contains(clean[1:], "/") {
		return strings.TrimPrefix(clean, "@")
	}
	// Remove framework-only dynamic route syntax before deriving a durable ID.
	clean = regexp.MustCompile(`\[[^\]]+\]`).ReplaceAllString(clean, "")
	clean = regexp.MustCompile(`(^|/)[@][^/]+`).ReplaceAllString(clean, "$1")
	clean = regexp.MustCompile(`(^|/)\([^/]+\)`).ReplaceAllString(clean, "$1")
	clean = regexp.MustCompile(`:[^/]+`).ReplaceAllString(clean, "")
	clean = strings.Trim(clean, "/")

	abbrMap := map[string]string{
		"base64-file-converter":      "b64file",
		"base64-string-converter":    "b64str",
		"base64-converter":           "b64conv",
		"basic-auth-generator":       "basic_auth",
		"ascii-text-drawer":          "ascii_text",
		"password-strength-analyser": "pwd_strength",
		"token-generator":            "token_gen",
		"jwt-parser":                 "jwt_parser",
		"json-formatter":             "json_fmt",
		"json-to-yaml":               "json_yaml",
		"yaml-to-json":               "yaml_json",
		"html-entities":              "html_ent",
		"url-encoder":                "url_enc",
		"color-converter":            "color_conv",
		"regex-tester":               "regex_test",
		"uuid-generator":             "uuid_gen",
		"hash-generator":             "hash_gen",
		"qr-code-generator":          "qrcode_gen",
		"markdown-previewer":         "md_preview",
		"svg-optimizer":              "svg_opt",
		"sql-formatter":              "sql_fmt",
		"diff-viewer":                "diff_view",
	}

	if val, ok := abbrMap[strings.ToLower(clean)]; ok {
		return val
	}

	parts := regexp.MustCompile(`[-_/]+`).Split(clean, -1)
	var filtered []string
	for _, p := range parts {
		if p != "" {
			filtered = append(filtered, p)
		}
	}
	if len(filtered) == 1 {
		seg := strings.ToLower(filtered[0])
		if isPureASCII(seg) {
			res := regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(seg, "")
			return truncateRunes(res, 10)
		}
		return normalizeNonASCIIRouteSegment(seg, 10)
	}

	var compacted []string
	for _, p := range filtered {
		low := strings.ToLower(p)
		switch low {
		case "converter":
			compacted = append(compacted, "conv")
		case "generator":
			compacted = append(compacted, "gen")
		case "formatter":
			compacted = append(compacted, "fmt")
		case "analyzer", "analyser":
			compacted = append(compacted, "eval")
		case "encoder":
			compacted = append(compacted, "enc")
		case "decoder":
			compacted = append(compacted, "dec")
		case "calculator":
			compacted = append(compacted, "calc")
		case "validator":
			compacted = append(compacted, "val")
		case "base64":
			compacted = append(compacted, "b64")
		case "string":
			compacted = append(compacted, "str")
		case "number":
			compacted = append(compacted, "num")
		default:
			if isPureASCII(low) {
				compacted = append(compacted, truncateRunes(low, 4))
			} else {
				compacted = append(compacted, normalizeNonASCIIRouteSegment(low, 4))
			}
		}
	}

	res := strings.Join(compacted, "_")
	return truncateRunes(res, 14)
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

func isPureASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func normalizeNonASCIIRouteSegment(seg string, maxLen int) string {
	sum := sha256.Sum256([]byte(seg))
	hashHex := hex.EncodeToString(sum[:])
	asciiPart := regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(seg), "")
	if asciiPart != "" {
		prefix := truncateRunes(asciiPart, 4)
		return truncateRunes(prefix+"_"+hashHex[:4], maxLen)
	}
	return truncateRunes("r"+hashHex[:6], maxLen)
}

func NormalizeControlId(btn extractor.InteractiveElement, routePrefix string, seenIds map[string]bool) string {
	actionSlug := ""
	label := strings.TrimSpace(btn.Label)
	rawId := strings.TrimSpace(btn.ID)
	clickHandler := strings.TrimSpace(btn.ClickHandler)
	vModel := strings.TrimSpace(btn.VModel)
	rawText := strings.TrimSpace(btn.Text)
	placeholder := strings.TrimSpace(btn.Placeholder)

	if rawId != "" && !regexp.MustCompile(`^(btn[_-]?\d+|button[_-]?\d+|btn_[0-9a-f]{6,})$`).MatchString(rawId) {
		actionSlug = strings.TrimPrefix(rawId, "btn_")
		actionSlug = strings.TrimPrefix(actionSlug, "btn-")
		actionSlug = camelToSnake(actionSlug)
	} else if label != "" {
		actionSlug = camelToSnake(label)
	} else if clickHandler != "" {
		h := regexp.MustCompile(`\(.*?\)`).ReplaceAllString(clickHandler, "")
		h = regexp.MustCompile(`^(?:on|handle)`).ReplaceAllString(h, "")
		h = regexp.MustCompile(`(?i)FileBase64$`).ReplaceAllString(h, "_b64")
		h = regexp.MustCompile(`(?i)Base64$`).ReplaceAllString(h, "_b64")
		actionSlug = camelToSnake(h)
	} else if vModel != "" {
		actionSlug = camelToSnake(vModel)
	} else if rawText != "" {
		hasHan := regexp.MustCompile(`\p{Han}`).MatchString(rawText)
		if hasHan {
			actionSlug = "action"
		} else {
			slug := strings.ToLower(rawText)
			slug = regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(slug, "_")
			slug = strings.Trim(slug, "_")
			if len(slug) > 24 {
				slug = slug[:24]
			}
			actionSlug = slug
		}
	} else if placeholder != "" {
		slug := strings.ToLower(placeholder)
		slug = regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(slug, "_")
		slug = strings.Trim(slug, "_")
		if len(slug) > 16 {
			slug = slug[:16]
		}
		actionSlug = slug
	}

	if actionSlug == "" {
		actionSlug = "action"
	}

	candidate := fmt.Sprintf("btn_%s_%s", routePrefix, actionSlug)
	candidate = regexp.MustCompile(`btn_btn_`).ReplaceAllString(candidate, "btn_")
	finalId := candidate
	counter := 2

	for seenIds[finalId] {
		finalId = fmt.Sprintf("%s_%d", candidate, counter)
		counter++
	}

	seenIds[finalId] = true
	return finalId
}

func camelToSnake(s string) string {
	s = regexp.MustCompile(`([A-Z])`).ReplaceAllString(s, "_$1")
	s = strings.ToLower(s)
	s = regexp.MustCompile(`[-_]+`).ReplaceAllString(s, "_")
	return strings.Trim(s, "_")
}

// InferLegacyHint wraps historical heuristic rule inference with explicit provenance fingerprint.
// It is explicitly classified as a legacy preliminary hint (heuristic_v1_legacy).
func InferLegacyHint(btn extractor.InteractiveElement, desc string) *LegacyHint {
	role := InferConversionRole(btn)
	return &LegacyHint{
		Role:        role,
		Provenance:  "heuristic_v1_legacy",
		Confidence:  0.50,
		Description: desc,
	}
}

func InferConversionRole(btn extractor.InteractiveElement) string {
	t := extractor.ActionText(btn.Text)
	tag := strings.ToLower(btn.Tag)
	handler := strings.ToLower(btn.ClickHandler)
	vModel := strings.ToLower(btn.VModel)
	roleType := strings.ToLower(btn.RoleType)

	// 1. OEC Core conversions (Priority over generic links/buttons)
	// 1.1 E-commerce: Add to cart / bag (strict priority OEC)
	if regexp.MustCompile(`(?i)\b(add to (cart|bag)|add to basket)\b`).MatchString(t) ||
		(tag != "a" && roleType != "link" && regexp.MustCompile(`(?i)\b(cart|shopping cart)\b`).MatchString(t)) ||
		regexp.MustCompile(`(?i)(add_?to_?cart|add_?to_?bag|addtocart|addtobag|\bcart\b)`).MatchString(handler) {
		return "Core Conversion"
	}

	// 1.2 General OEC conversions with strict token boundaries (\b)
	// Explicitly exclude retry / try again so error-recovery actions are never misclassified as OEC.
	isRetryAction := regexp.MustCompile(`(?i)(\btry\s+again\b|\bretry\b)`).MatchString(t) ||
		regexp.MustCompile(`(?i)\bretry\b`).MatchString(handler)
	if !isRetryAction && (regexp.MustCompile(`(?i)(\b(download|export|copy|generate|convert|run|execute|format|buy|checkout|upgrade|pro|pricing|start|trial|free|sign up|signup|login|register|submit|save|send|calc|restart|new game|play)\b|\btry\s+(free|now|it\s+free|pro|demo)\b)`).MatchString(t) ||
		regexp.MustCompile(`(?i)\b(download|export|copy|checkout|upgrade|buy|start|trial|signup|register|login|generate|calc|run|submit|save|restart)\b`).MatchString(handler)) {
		// Guard: exclude navigation or config items that happen to contain tokens
		if !strings.Contains(t, "country") && !strings.Contains(t, "province") && !strings.Contains(t, "profile") && !strings.Contains(t, "progress") && !strings.Contains(t, "product") {
			return "Core Conversion"
		}
	}

	// 2. Navigation
	if roleType == "link" || tag == "a" || strings.Contains(tag, "link") || strings.Contains(t, "github") || strings.Contains(t, "about") || strings.Contains(t, "profile") || strings.Contains(t, "products") || strings.Contains(t, "overview") {
		return "Navigation"
	}

	// 3. Upload / Input
	if roleType == "upload" || strings.Contains(tag, "upload") || strings.Contains(t, "upload") {
		return "Core Input"
	}
	if roleType == "input" || roleType == "textarea" || strings.Contains(tag, "input") || strings.Contains(tag, "textarea") {
		if regexp.MustCompile(`input|source|content|data|text|code|body|query|sql|json|yaml|base64`).MatchString(vModel) || regexp.MustCompile(`input|string to|base64 string|put your`).MatchString(t) {
			return "Core Input"
		}
		return "Auxiliary Config"
	}

	// 4. Switch / Select / Config
	if roleType == "select" || roleType == "switch" || strings.Contains(tag, "select") || strings.Contains(tag, "switch") || strings.Contains(t, "country") || strings.Contains(t, "province") {
		return "Auxiliary Config"
	}
	if regexp.MustCompile(`filename|extension|fileext|salt|width|height|font|mode|type|format`).MatchString(vModel) || regexp.MustCompile(`extension|file name|font|width|salt`).MatchString(t) {
		return "Auxiliary Config"
	}

	// 5. Preview / Progress
	if strings.Contains(t, "preview") || strings.Contains(handler, "preview") || strings.Contains(t, "progress") {
		return "Auxiliary Experience"
	}

	// 6. Reset
	if strings.Contains(t, "clear") || strings.Contains(t, "reset") {
		return "Reset"
	}

	return "Auxiliary Config"
}

func generateControlDescriptionWithCatalog(btn extractor.InteractiveElement, page scanner.PageDefinition, role string, catalog *extractor.I18nCatalog) string {
	t := strings.TrimSpace(btn.Text)
	if t == "" {
		return ""
	}
	handler := strings.ToLower(btn.ClickHandler)
	vModel := strings.ToLower(btn.VModel)
	lowerText := extractor.ActionText(t)

	toolTitle := ""
	if toolMeta, ok := catalog.GetToolMeta(page.Path); ok {
		toolTitle = toolMeta.Name
	}
	if toolTitle == "" {
		toolTitle = page.Name
	}
	ctxPrefix := ""
	if toolTitle != "" {
		ctxPrefix = fmt.Sprintf("On the %q page, ", toolTitle)
	}

	if role == "Core Conversion" {
		// 1. Copy actions
		if strings.Contains(lowerText, "copy") || strings.Contains(handler, "copy") {
			return fmt.Sprintf("**Core Conversion Button**: %scopies the processed result to the system clipboard (%s).", ctxPrefix, t)
		}

		// 2. Download / Export actions
		if strings.Contains(lowerText, "download") || strings.Contains(handler, "download") || strings.Contains(lowerText, "export") || strings.Contains(handler, "export") {
			return fmt.Sprintf("**Core Conversion Button**: %striggers result export or local file download (%s).", ctxPrefix, t)
		}

		// 3. Start / Run / Play actions
		if regexp.MustCompile(`\b(start|run|play|begin|restart)\b`).MatchString(lowerText) || regexp.MustCompile(`\b(start|run|restart)\b`).MatchString(handler) {
			return fmt.Sprintf("**Core Conversion Button**: %sstarts or runs the core interactive workflow (%s).", ctxPrefix, t)
		}

		// 4. E-commerce: Add to cart / bag
		if regexp.MustCompile(`(?i)\b(add to (cart|bag)|add to basket|cart|shopping cart)\b`).MatchString(lowerText) || regexp.MustCompile(`(?i)(add_?to_?cart|add_?to_?bag|addtocart|addtobag|\bcart\b)`).MatchString(handler) {
			return fmt.Sprintf("**Core Conversion Button**: %sadds the item to the shopping cart (%s).", ctxPrefix, t)
		}

		// 5. Commercial / subscription
		if regexp.MustCompile(`(?i)\b(upgrade|pro|pricing|checkout|buy)\b`).MatchString(lowerText) || regexp.MustCompile(`(?i)\b(checkout|upgrade|buy)\b`).MatchString(handler) {
			return fmt.Sprintf("**Core Conversion Button**: %sinitiates a paid plan subscription or checkout flow (%s).", ctxPrefix, t)
		}

		// 6. Generate / Convert / Calculate actions
		if regexp.MustCompile(`generate|calc|compute|convert|format|minify|prettify`).MatchString(lowerText) || regexp.MustCompile(`generate|calc|convert`).MatchString(handler) {
			return fmt.Sprintf("**Core Conversion Button**: %striggers data transformation or generation (%s).", ctxPrefix, t)
		}

		return fmt.Sprintf("**Core Conversion Button**: %striggers the primary business action (%s).", ctxPrefix, t)
	}

	if role == "Core Input" {
		if btn.RoleType == "upload" || strings.Contains(strings.ToLower(btn.Tag), "upload") {
			return "Allows the user to drag or select a local file for client-side processing."
		}
		if btn.Placeholder != "" {
			return fmt.Sprintf("Data input field (placeholder: %s).", btn.Placeholder)
		}
		if vModel != "" {
			return fmt.Sprintf("Accepts user input parameters or source data (%s).", vModel)
		}
		return fmt.Sprintf("Accepts user input data for processing (%s).", t)
	}

	if role == "Auxiliary Config" {
		if strings.Contains(vModel, "filename") || strings.Contains(lowerText, "file name") {
			return "Optional target filename used when saving or downloading."
		}
		if strings.Contains(vModel, "extension") || strings.Contains(lowerText, "extension") {
			return "Specifies the target file extension or output format."
		}
		if lowerText == "" {
			return ""
		}
		return fmt.Sprintf("Configures the %s parameter to customize output formatting.", t)
	}

	if role == "Auxiliary Experience" {
		if strings.Contains(lowerText, "preview") {
			return "Previews the generated or converted output in real time."
		}
		return fmt.Sprintf("Auxiliary interactive control: %s.", t)
	}

	if role == "Reset" {
		return fmt.Sprintf("Clears form data or restores default settings (%s).", t)
	}

	if role == "Navigation" {
		return fmt.Sprintf("Navigates to another page or external link (%s).", t)
	}

	return fmt.Sprintf("Interactive element: %s", t)
}

func GeneratePageSummary(page scanner.PageDefinition, skeleton extractor.PageSkeleton, options map[string]interface{}, _ bool) string {
	var sb strings.Builder
	title := skeleton.ToolMeta["title"]
	if title == "" {
		title = page.Name
	}
	desc := skeleton.ToolMeta["description"]
	category := skeleton.ToolMeta["category"]

	appName := ""
	readmeDesc := ""
	inferredGenre := ""
	if options != nil {
		if v, ok := options["appName"].(string); ok {
			appName = v
		} else if v, ok := options["projectName"].(string); ok {
			appName = v
		}
		if v, ok := options["readmeDesc"].(string); ok {
			readmeDesc = v
		}
		if v, ok := options["inferredGenre"].(string); ok {
			inferredGenre = v
		}
	}
	if appName == "" {
		appName = title
	}

	sb.WriteString(fmt.Sprintf("### %s - Page Functional Overview\n\n", title))

	// Section 1 - Positioning: determine page tier from route path, ViewType, and project profile
	sb.WriteString("**1. Page Positioning & Hierarchy**:\n")
	pLower := strings.ToLower(page.Path)
	if page.Path == "/" || page.Path == "/home" || page.Path == "/index" || page.Path == "" {
		if strings.HasPrefix(inferredGenre, "game_") {
			sb.WriteString("Primary game interaction stage and viewport providing core gameplay, controls, and real-time state feedback.\n\n")
		} else if page.ViewType == "canvas_workspace" {
			sb.WriteString("Primary canvas workspace interface providing immersive drawing, node collaboration, and canvas manipulation.\n\n")
		} else if strings.Contains(inferredGenre, "utilities") && len(skeleton.CardTitles) > 5 {
			sb.WriteString("Global navigation and tool catalog index page providing searchable feature cards, category browsing, and quick launch entry points.\n\n")
		} else {
			sb.WriteString(fmt.Sprintf("Primary entry point and landing portal hosting the core capabilities and main workflow navigation of %s.\n\n", appName))
		}
	} else if strings.Contains(pLower, "about") {
		sb.WriteString(fmt.Sprintf("About and documentation page presenting product background, license details, credits, and dependencies for %s.\n\n", appName))
	} else if strings.Contains(pLower, "setting") || strings.Contains(pLower, "config") {
		sb.WriteString("Settings and configuration page managing global preferences and runtime options.\n\n")
	} else {
		catDesc := ""
		if category != "" {
			catDesc = fmt.Sprintf(" (category: %s)", category)
		}
		sb.WriteString(fmt.Sprintf("Core feature page%s providing dedicated functionality for a specific user workflow.\n\n", catDesc))
	}

	// Section 2 - Functionality: synthesize feature description and I/O control flow
	sb.WriteString("**2. Core Functionality & Data Flow**:\n")
	if desc == "" {
		if page.Path == "/" || page.Path == "/home" || page.Path == "/index" || page.Path == "" {
			if readmeDesc != "" {
				desc = readmeDesc
			} else if strings.HasPrefix(inferredGenre, "game_") {
				desc = fmt.Sprintf("Core gameplay loop of %s with keyboard, mouse, or UI control handling and live state updates.", appName)
			} else {
				desc = fmt.Sprintf("Core business workflow presentation and interactive handling for %s.", appName)
			}
		} else if strings.Contains(pLower, "about") {
			desc = fmt.Sprintf("Project overview, tech stack summary, and background information for %s.", appName)
		} else {
			desc = fmt.Sprintf("Hosts dedicated interactive workflows and operations for %s.", title)
		}
	}
	if desc != "" {
		sb.WriteString(fmt.Sprintf("- Feature Summary: %s\n", desc))
	}

	var inputRoles []string
	var outputRoles []string
	for _, btn := range skeleton.RawButtons {
		lowerT := strings.ToLower(btn.Text)
		if btn.RoleType == "input" || btn.RoleType == "upload" {
			label := btn.Text
			if label == "" {
				label = btn.Placeholder
			}
			if label != "" && len(inputRoles) < 4 {
				inputRoles = append(inputRoles, label)
			}
		} else if strings.Contains(lowerT, "download") || strings.Contains(lowerT, "copy") || strings.Contains(lowerT, "export") {
			if len(outputRoles) < 4 {
				outputRoles = append(outputRoles, btn.Text)
			}
		}
	}

	if len(inputRoles) > 0 || len(outputRoles) > 0 {
		ioDesc := "- Input & Output Flow:"
		if len(inputRoles) > 0 {
			ioDesc += fmt.Sprintf(" Users provide data or upload files via (%s);", strings.Join(inputRoles, ", "))
		}
		if len(outputRoles) > 0 {
			ioDesc += fmt.Sprintf(" after processing, results are exported or applied via (%s).", strings.Join(outputRoles, ", "))
		} else {
			ioDesc += " the frontend computes, parses, or formats the result immediately."
		}
		sb.WriteString(ioDesc + "\n\n")
	} else {
		sb.WriteString("- Interaction Flow: The frontend captures user actions and updates interface state dynamically.\n\n")
	}

	// Section 3 - Layout: output CardTitles, FormLabels, or Headings in source order
	sb.WriteString("**3. Page Layout & Sections**:\n")
	if len(skeleton.CardTitles) > 0 {
		sb.WriteString(fmt.Sprintf("Modular card-based layout containing %d interactive cards in source order:\n", len(skeleton.CardTitles)))
		for idx, card := range skeleton.CardTitles {
			sb.WriteString(fmt.Sprintf("- Card %d: %q\n", idx+1, card))
		}
		sb.WriteString("\n")
	} else if len(skeleton.FormLabels) >= 2 {
		limit := len(skeleton.FormLabels)
		if limit > 8 {
			limit = 8
		}
		sb.WriteString(fmt.Sprintf("Compact form and control-panel layout covering key configuration fields: %s.\n\n", strings.Join(skeleton.FormLabels[:limit], ", ")))
	} else if len(skeleton.Headings) > 0 {
		sb.WriteString(fmt.Sprintf("Single-column flow layout structured around headings: %q.\n\n", strings.Join(skeleton.Headings, " -> ")))
	} else if page.ViewType == "canvas_workspace" || strings.HasPrefix(inferredGenre, "game_") {
		sb.WriteString("Full-viewport canvas and control dashboard layout with a central interactive stage and tool panels.\n\n")
	} else {
		sb.WriteString("Single-viewport lightweight workspace layout providing focused interactive controls.\n\n")
	}

	// Section 4 - Runtime characteristics
	sb.WriteString("**4. Runtime Characteristics**:\n")
	if skeleton.ToolMeta["network"] == "offline_only" {
		sb.WriteString("Runs purely client-side offline in the browser without backend API dependencies.\n")
	} else if skeleton.ToolMeta["network"] == "network_required" {
		sb.WriteString("Uses asynchronous network requests to fetch remote resources or submit data.\n")
	} else {
		sb.WriteString("Supports immediate client-side computation and dynamic view updates.\n")
	}

	return sb.String()
}

func routeModuleSegments(routePath string) []string {
	seen := make(map[string]bool)
	segments := []string{}
	for _, raw := range strings.Split(strings.Trim(routePath, "/"), "/") {
		if (strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]")) ||
			(strings.HasPrefix(raw, "(") && strings.HasSuffix(raw, ")")) {
			continue
		}
		segment := strings.Trim(raw, "[]()")
		if segment == "" || strings.HasPrefix(segment, "@") {
			continue
		}
		segment = strings.TrimSpace(segment)
		if segment == "" || seen[segment] {
			continue
		}
		seen[segment] = true
		segments = append(segments, segment)
	}
	return segments
}

func isNonRenderableInteractiveSource(filePath string) bool {
	normalized := strings.ToLower(filepath.ToSlash(filePath))
	for _, marker := range []string{
		"/i18n/", "/locales/", "/translations/", "/docs/assets/",
		"/node_modules/", "/vendor/", "/dist/", "/.next/", "/build/", "/out/",
		"/backend/", "/prisma/", "/controllers/", "/repository/", "/server/",
	} {
		if strings.Contains(normalized, marker) || strings.HasPrefix(normalized, strings.TrimPrefix(marker, "/")) {
			return true
		}
	}
	return false
}

// GenerateProjectContextChecked is the error-reporting variant used by CLI
// commands so an invalid alias manifest cannot be reported as a successful
// context generation. It defaults to writing inside dir/.loopie/contexts.
func GenerateProjectContextChecked(dir, appId, appName, framework string, langs ...string) (ProjectContextResult, error) {
	return GenerateProjectContextWithOutputDir(dir, filepath.Join(dir, ".loopie", "contexts"), appId, appName, framework, langs...)
}

// GenerateProjectContextWithOutputDir extracts project context from sourceDir and writes
// the markdown, JSON, and event contract artifacts into outContextsDir.
// When outContextsDir is separate from sourceDir, sourceDir remains completely untouched.
func GenerateProjectContextWithOutputDir(sourceDir, outContextsDir, appId, appName, framework string, langs ...string) (ProjectContextResult, error) {
	if sourceDir == "" {
		sourceDir = "."
	}
	if outContextsDir == "" {
		outContextsDir = filepath.Join(sourceDir, ".loopie", "contexts")
	}

	detected := scanner.DetectProject(sourceDir)
	catalog := extractor.NewI18nCatalog()
	catalog.LoadI18n(sourceDir, langs...)
	catalog.LoadToolDefinitions(sourceDir)

	industryKeywords := map[string]bool{
		"saas": true, "ecommerce": true, "shopping": true, "shopping_ecommerce": true,
		"utilities": true, "productivity": true, "business": true, "communication": true,
		"social_media": true, "photo_video": true, "finance": true, "entertainment": true,
		"health_fitness": true, "food_drink": true, "travel_local": true, "navigation_transit": true,
		"education_reference": true, "news_magazines": true, "lifestyle": true, "medical": true,
		"kids_family": true, "sports": true, "game_action": true, "game_rpg": true,
		"game_strategy": true, "game_casual": true, "game_simulation": true,
		"game_sports_racing": true, "game_casino": true,
	}
	fwNorm := strings.ToLower(strings.ReplaceAll(framework, "-", "_"))
	if framework == "" || industryKeywords[strings.ToLower(framework)] || industryKeywords[fwNorm] {
		if detected.Framework != "" {
			framework = detected.Framework
		}
	}

	readmeTitle, readmeDesc := scanner.ExtractReadmeSummary(sourceDir)
	htmlTitle, _ := scanner.ExtractHtmlHeadSummary(sourceDir)
	inferredGenre := ""
	if detected.Taxonomy != nil && detected.Taxonomy.Genre != nil {
		inferredGenre = detected.Taxonomy.Genre.ID
	}
	pageSummaryOptions := map[string]interface{}{
		"appName":       appName,
		"framework":     framework,
		"inferredGenre": inferredGenre,
		"readmeTitle":   readmeTitle,
		"readmeDesc":    readmeDesc,
		"htmlTitle":     htmlTitle,
	}

	pages := scanner.DetectProjectPages(sourceDir)
	// Sort pages deterministically by Path
	sort.Slice(pages, func(i, j int) bool {
		return pages[i].Path < pages[j].Path
	})

	seenIds := make(map[string]bool)
	routeDicts := make(map[string]RouteDict)
	var mdSections []string

	totalButtons := 0
	totalOEC := 0

	for _, page := range pages {
		routePrefix := GenerateRoutePrefix(page.Path)
		var elements []extractor.InteractiveElement
		var skeleton extractor.PageSkeleton

		if page.FilePath != "" && page.FilePath != sourceDir {
			if content, err := os.ReadFile(page.FilePath); err == nil {
				elements = extractor.ExtractInteractiveElementsWithCatalog(string(content), page.FilePath, catalog)
				skeleton = extractor.ExtractPageSkeletonWithCatalog(string(content), page.FilePath, catalog)
			}
		}

		if toolMeta, ok := catalog.GetToolMeta(page.Path); ok {
			skeleton.ToolMeta = extractor.MergeToolMeta(skeleton.ToolMeta, toolMeta)
		} else if toolMeta, ok := catalog.GetToolMeta(page.FilePath); ok {
			skeleton.ToolMeta = extractor.MergeToolMeta(skeleton.ToolMeta, toolMeta)
		}
		if skeleton.ToolMeta == nil {
			skeleton.ToolMeta = make(map[string]string)
		}
		if skeleton.ToolMeta["title"] == "" {
			skeleton.ToolMeta["title"] = page.Name
		}

		// Check related components or template views strictly inside project dir
		scanDirs := []string{}
		if page.FilePath != "" && page.FilePath != sourceDir {
			fi, err := os.Stat(page.FilePath)
			if err == nil && fi.IsDir() {
				scanDirs = append(scanDirs, page.FilePath)
			} else {
				scanDirs = append(scanDirs, filepath.Dir(page.FilePath))
			}
		}

		// If Next.js app route (e.g. /cart, /products), check corresponding modules dir.
		// Skip dynamic and route-group segments such as [countryCode] and (main).
		routeSub := strings.Trim(page.Path, "/")
		if routeSub != "" {
			for _, segment := range routeModuleSegments(routeSub) {
				for _, candMod := range []string{
					filepath.Join(sourceDir, "src", "modules", segment),
					filepath.Join(sourceDir, "modules", segment),
					filepath.Join(sourceDir, "src", "components", segment),
					filepath.Join(sourceDir, "components", segment),
				} {
					if fi, err := os.Stat(candMod); err == nil && fi.IsDir() {
						scanDirs = append(scanDirs, candMod)
					}
				}
			}
		}

		if len(pages) <= 1 {
			if fi, err := os.Stat(filepath.Join(sourceDir, "src")); err == nil && fi.IsDir() {
				scanDirs = append(scanDirs, filepath.Join(sourceDir, "src"))
			}
		}

		if len(scanDirs) == 0 {
			scanDirs = append(scanDirs, sourceDir)
		}

		ignoreDirs := []string{"node_modules", ".git", "dist", "build", ".next", ".cache", ".loopie", "out", "vendor", "backend", "prisma", "controllers", "repository", "server"}
		exts := []string{".vue", ".tsx", ".jsx", ".ts", ".js", ".html", ".blade.php", ".twig", ".php"}

		for _, sDir := range scanDirs {
			cleanScan := filepath.Clean(sDir)
			cleanDir := filepath.Clean(sourceDir)
			if !strings.HasPrefix(cleanScan, cleanDir) {
				continue
			}
			files := scanner.ScanFiles(sDir, exts, ignoreDirs, 5, 0)
			for _, f := range files {
				if f == page.FilePath || isNonRenderableInteractiveSource(f) {
					continue
				}
				if content, err := os.ReadFile(f); err == nil {
					elements = append(elements, extractor.ExtractInteractiveElementsWithCatalog(string(content), f, catalog)...)
					subSkel := extractor.ExtractPageSkeletonWithCatalog(string(content), f, catalog)
					if skeleton.ToolMeta["network"] != "network_required" && subSkel.ToolMeta["network"] == "network_required" {
						skeleton.ToolMeta["network"] = "network_required"
					}
					for _, ct := range subSkel.CardTitles {
						found := false
						for _, exist := range skeleton.CardTitles {
							if exist == ct {
								found = true
								break
							}
						}
						if !found {
							skeleton.CardTitles = append(skeleton.CardTitles, ct)
						}
					}
					for _, h := range subSkel.Headings {
						found := false
						for _, exist := range skeleton.Headings {
							if exist == h {
								found = true
								break
							}
						}
						if !found {
							skeleton.Headings = append(skeleton.Headings, h)
						}
					}
					for _, fl := range subSkel.FormLabels {
						found := false
						for _, exist := range skeleton.FormLabels {
							if exist == fl {
								found = true
								break
							}
						}
						if !found {
							skeleton.FormLabels = append(skeleton.FormLabels, fl)
						}
					}
					for _, p := range subSkel.Placeholders {
						found := false
						for _, exist := range skeleton.Placeholders {
							if exist == p {
								found = true
								break
							}
						}
						if !found {
							skeleton.Placeholders = append(skeleton.Placeholders, p)
						}
					}
				}
			}
		}

		// Sort elements deterministically
		sort.Slice(elements, func(i, j int) bool {
			if elements[i].Text != elements[j].Text {
				return elements[i].Text < elements[j].Text
			}
			return elements[i].Tag < elements[j].Tag
		})

		controlsById := make(map[string]ControlItem)
		controlsByText := make(map[string]string)
		var oecActions []string

		for _, el := range elements {
			ctrlId := NormalizeControlId(el, routePrefix, seenIds)
			role := InferConversionRole(el)
			desc := generateControlDescriptionWithCatalog(el, page, role, catalog)
			legacyHint := InferLegacyHint(el, desc)

			ctrl := ControlItem{
				ID:             ctrlId,
				EventID:        ctrlId,
				Tag:            el.Tag,
				Text:           el.Text,
				Label:          el.Label,
				Role:           el.RoleType,
				ConversionRole: role,
				LegacyHint:     legacyHint,
				Description:    desc,
				ActionHint:     el.ActionHint,
				Handler:        el.ClickHandler,
				Region:         el.Section,
				SourceLoc:      normalizeSourceLoc(el.SourceLoc, sourceDir),
			}

			controlsById[ctrlId] = ctrl
			if el.Text != "" {
				controlsByText[el.Text] = ctrlId
			}
			if role == "Core Conversion" {
				oecActions = append(oecActions, ctrlId)
				totalOEC++
			}
			totalButtons++
		}

		sort.Strings(oecActions)

		rDict := RouteDict{
			RoutePath:      page.Path,
			Name:           page.Name,
			ViewType:       page.ViewType,
			TotalControls:  len(controlsById),
			OecActions:     oecActions,
			ControlsByID:   controlsById,
			ControlsByText: controlsByText,
		}
		routeDicts[page.Path] = rDict

		// Markdown section
		var pageMd strings.Builder
		pageMd.WriteString(fmt.Sprintf("## Page: %s (`%s`)\n\n", page.Name, page.Path))
		skeleton.RawButtons = elements
		pageMd.WriteString(GeneratePageSummary(page, skeleton, pageSummaryOptions, false))
		pageMd.WriteString("\n#### Interactive Controls:\n\n")
		pageMd.WriteString("> **Heuristic Hint Notice (legacy_hint)**: Conversion roles and preliminary descriptions in this table are generated by local regex rules (source fingerprint: `heuristic_v1_legacy`). Treat them as initial hints requiring external agent or human confirmation, not final business judgments.\n\n")
		pageMd.WriteString("| event_id (Control ID) | Tag | Text | Conversion Role (legacy_hint) | Description |\n")
		pageMd.WriteString("|---|---|---|---|---|\n")

		// Sort control IDs deterministically
		var cIds []string
		for cid := range controlsById {
			cIds = append(cIds, cid)
		}
		sort.Strings(cIds)

		for _, cid := range cIds {
			c := controlsById[cid]
			eventID := c.EventID
			if eventID == "" {
				eventID = c.ID
			}
			roleDisplay := c.ConversionRole
			if roleDisplay != "" {
				roleDisplay = fmt.Sprintf("%s (legacy_hint)", roleDisplay)
			}
			pageMd.WriteString(fmt.Sprintf("| `%s` | %s | %s | %s | %s |\n", eventID, c.Tag, c.Text, roleDisplay, c.Description))
		}
		mdSections = append(mdSections, pageMd.String())
	}

	// Prepare directories
	contextsDir := outContextsDir
	if err := os.MkdirAll(contextsDir, 0755); err != nil {
		return ProjectContextResult{}, err
	}

	mdPath := filepath.Join(contextsDir, fmt.Sprintf("%s.md", appId))
	jsonPath := filepath.Join(contextsDir, fmt.Sprintf("%s.json", appId))
	eventPath := filepath.Join(contextsDir, fmt.Sprintf("%s.events.json", appId))

	genreID := ""
	genreName := ""
	subgenreID := ""

	if detected.Taxonomy != nil && detected.Taxonomy.Genre != nil {
		genreID = detected.Taxonomy.Genre.ID
		genreName = detected.Taxonomy.Genre.Name
		if detected.Taxonomy.Subgenre != nil {
			subgenreID = detected.Taxonomy.Subgenre.ID
		}
	}

	if genreID == "" {
		if cfg, err := config.GetLocalConfig(sourceDir); err == nil && cfg.GenreID != "" {
			res := taxonomy.ResolveTaxonomyFromIDs(cfg.GenreID, cfg.SubgenreID, cfg.FeatureTags)
			if res.Genre != nil {
				genreID = res.Genre.ID
				genreName = res.Genre.Name
				if res.Subgenre != nil {
					subgenreID = res.Subgenre.ID
				}
			} else {
				genreID = cfg.GenreID
				subgenreID = cfg.SubgenreID
			}
		}
	}

	var categoryStr string
	if genreID != "" {
		if genreName != "" && subgenreID != "" {
			categoryStr = fmt.Sprintf("%s — %s (%s)", genreID, genreName, subgenreID)
		} else if genreName != "" {
			categoryStr = fmt.Sprintf("%s — %s", genreID, genreName)
		} else if subgenreID != "" {
			categoryStr = fmt.Sprintf("%s (%s)", genreID, subgenreID)
		} else {
			categoryStr = genreID
		}
	}

	// Write Markdown
	var fullMd strings.Builder
	fullMd.WriteString(fmt.Sprintf("# App Business Context & UI Dictionary: %s\n\n", appName))
	fullMd.WriteString(fmt.Sprintf("- **app_id**: `%s`\n", appId))
	fullMd.WriteString(fmt.Sprintf("- **App Name**: %s\n", appName))
	fullMd.WriteString(fmt.Sprintf("- **Framework**: %s\n", framework))
	if categoryStr != "" {
		fullMd.WriteString(fmt.Sprintf("- **Product Category**: %s\n", categoryStr))
	}
	fullMd.WriteString(fmt.Sprintf("- **Total Pages**: %d\n", len(pages)))
	fullMd.WriteString(fmt.Sprintf("- **Total Interactive Controls**: %d\n", totalButtons))
	fullMd.WriteString(fmt.Sprintf("- **Core Conversion Actions (OEC)**: %d\n\n", totalOEC))

	fullMd.WriteString("> **Editable Context Document**\n")
	fullMd.WriteString("> This file is the primary source of truth for AI understanding of your product. Edit it directly if any description (page purpose, button meaning, control semantics, product positioning) does not match reality.\n")
	fullMd.WriteString("> After editing, run `loopie context push` to sync to the cloud.\n")
	fullMd.WriteString("> Running `loopie context generate` re-scans code and overwrites this file. Push first to preserve manual edits.\n\n")
	fullMd.WriteString("> **Heuristic Hint Notice (legacy_hint)**:\n")
	fullMd.WriteString("> Control conversion roles and inferred descriptions in this report are produced by local static regex heuristics (source fingerprint: `heuristic_v1_legacy`). They are preliminary hints requiring external agent analysis or human confirmation.\n\n")

	// Declared Features Section (Double-track Ground Truth alignment)
	if len(detected.DeclaredFeatures) > 0 {
		fullMd.WriteString("## Declared Features & Capabilities\n\n")
		fullMd.WriteString("> Extracted from author-declared capabilities in README / package.json to complement statically extracted interactive controls.\n\n")
		fullMd.WriteString("| Feature / API | Category | Source | Details & Keywords |\n")
		fullMd.WriteString("|---|---|---|---|\n")
		for _, feat := range detected.DeclaredFeatures {
			kwStr := strings.Join(feat.Keywords, ", ")
			desc := feat.Description
			if desc == "" {
				desc = feat.Name
			}
			fullMd.WriteString(fmt.Sprintf("| **%s** | `%s` | `%s` | %s (keywords: %s) |\n", feat.Name, feat.Category, feat.Source, desc, kwStr))
		}
		fullMd.WriteString("\n---\n\n")
	}

	fullMd.WriteString("## Page Functional Summary\n\n")
	fullMd.WriteString(strings.Join(mdSections, "\n---\n\n"))

	mdBytes := []byte(fullMd.String())
	mdBaselinePath := filepath.Join(outContextsDir, fmt.Sprintf(".%s.md.sha256", appId))
	semanticJsonPath := filepath.Join(outContextsDir, fmt.Sprintf("%s.semantic.json", appId))
	var mdProtectedConflict *AssetConflict
	if reason := shouldPreserveExistingMarkdown(mdPath, mdBaselinePath, semanticJsonPath); reason != "" {
		candidateMdPath := filepath.Join(outContextsDir, fmt.Sprintf("%s.generated.md", appId))
		if err := os.WriteFile(candidateMdPath, mdBytes, 0644); err != nil {
			return ProjectContextResult{}, err
		}
		mdProtectedConflict = &AssetConflict{
			AssetID:           fmt.Sprintf("%s.md", appId),
			AssetType:         "markdown",
			CurrentConfirmed:  mdPath,
			ProposedCandidate: candidateMdPath,
			ConflictReason:    reason,
			Status:            "pending_confirmation",
			DetectedAt:        time.Now().UTC().Format(time.RFC3339),
		}
	} else if err := WriteContextMarkdownWithBaseline(mdPath, mdBaselinePath, mdBytes); err != nil {
		return ProjectContextResult{}, err
	}

	// Write JSON deterministically
	uiDict := UIDictionary{
		Schema:           "https://loopie.one/schema/ui-dictionary-v1.json",
		CLIVersion:       "2.0.0",
		AppID:            appId,
		AppName:          appName,
		Framework:        framework,
		TotalPages:       len(pages),
		TotalControls:    totalButtons,
		TotalOEC:         totalOEC,
		DeclaredFeatures: detected.DeclaredFeatures,
		Routes:           routeDicts,
	}

	jsonData, _ := json.MarshalIndent(uiDict, "", "  ")
	if err := os.WriteFile(jsonPath, jsonData, 0644); err != nil {
		return ProjectContextResult{}, err
	}
	evidencePath := filepath.Join(outContextsDir, fmt.Sprintf("%s.evidence.json", appId))
	if _, _, evErr := evidence.BuildAndSaveEvidenceIndexFromScan(sourceDir, outContextsDir, appId, appName, framework, detected, pages, catalog); evErr != nil {
		return ProjectContextResult{}, evErr
	}

	if _, err := WriteEventContractTo(outContextsDir, sourceDir, appId, routeDicts); err != nil {
		if mdProtectedConflict != nil && sourceDir != "" {
			_ = AppendAssetConflicts(sourceDir, appId, []AssetConflict{*mdProtectedConflict})
		}
		return ProjectContextResult{
			TotalPages:      len(pages),
			TotalButtons:    totalButtons,
			TotalOEC:        totalOEC,
			FilePath:        mdPath,
			JsonPath:        jsonPath,
			EventPath:       eventPath,
			EvidencePath:    evidencePath,
			RelPath:         safeRelPath(sourceDir, mdPath),
			RelJsonPath:     safeRelPath(sourceDir, jsonPath),
			RelEventPath:    safeRelPath(sourceDir, eventPath),
			RelEvidencePath: safeRelPath(sourceDir, evidencePath),
		}, err
	}
	if mdProtectedConflict != nil && sourceDir != "" {
		_ = AppendAssetConflicts(sourceDir, appId, []AssetConflict{*mdProtectedConflict})
	}

	return ProjectContextResult{
		TotalPages:      len(pages),
		TotalButtons:    totalButtons,
		TotalOEC:        totalOEC,
		FilePath:        mdPath,
		JsonPath:        jsonPath,
		EventPath:       eventPath,
		EvidencePath:    evidencePath,
		RelPath:         safeRelPath(sourceDir, mdPath),
		RelJsonPath:     safeRelPath(sourceDir, jsonPath),
		RelEventPath:    safeRelPath(sourceDir, eventPath),
		RelEvidencePath: safeRelPath(sourceDir, evidencePath),
	}, nil
}

func safeRelPath(base, target string) string {
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "" {
		return filepath.ToSlash(target)
	}
	return filepath.ToSlash(rel)
}

func normalizeSourceLoc(sourceLoc, projectDir string) string {
	value := strings.TrimSpace(sourceLoc)
	if value == "" || projectDir == "" {
		return value
	}
	normalized := filepath.ToSlash(value)
	root := filepath.ToSlash(filepath.Clean(projectDir))
	root = strings.TrimSuffix(root, "/")
	if strings.HasPrefix(strings.ToLower(normalized), strings.ToLower(root)+"/") {
		return normalized[len(root)+1:]
	}
	return normalized
}

func GetContextFilePath(appId, customFile string, dirs ...string) string {
	if customFile != "" {
		return customFile
	}
	dir := "."
	if len(dirs) > 0 && dirs[0] != "" {
		dir = dirs[0]
	}
	return filepath.Join(dir, ".loopie", "contexts", fmt.Sprintf("%s.md", appId))
}

func HashFileSHA256(filePath string) string {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// WriteContextMarkdownWithBaseline writes markdown and records its SHA-256 baseline so user edits are protected on subsequent rescans.
func WriteContextMarkdownWithBaseline(mdPath, baselinePath string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(mdPath), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(mdPath, content, 0644); err != nil {
		return err
	}
	if baselinePath != "" {
		h := sha256.Sum256(content)
		if err := os.WriteFile(baselinePath, []byte(hex.EncodeToString(h[:])+"\n"), 0644); err != nil {
			return err
		}
	}
	return nil
}

func shouldPreserveExistingMarkdown(mdPath, baselinePath, semanticJsonPath string) string {
	existing, err := os.ReadFile(mdPath)
	if err != nil {
		return ""
	}
	if semanticJsonPath != "" {
		if _, err := os.Stat(semanticJsonPath); err == nil {
			return "authoritative V3 semantic context exists; preserved V3-rendered markdown instead of downgrading to heuristic scan"
		}
	}
	currentHash := HashFileSHA256(mdPath)
	if baselinePath != "" {
		if recorded, err := os.ReadFile(baselinePath); err == nil {
			expected := strings.TrimSpace(string(recorded))
			if expected != "" && currentHash != "" && expected != currentHash {
				return "user-edited context markdown differs from previous generated baseline; preserved manual edits"
			}
			return ""
		}
	}
	text := string(existing)
	if strings.TrimSpace(text) != "" && !strings.Contains(text, "heuristic_v1_legacy") {
		return "existing context markdown appears manually authored or externally applied; preserved existing markdown"
	}
	return ""
}
