package scanner

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/loopie/cli/pkg/extractor"
	"github.com/loopie/cli/pkg/taxonomy"
)

const (
	FrameworkNextApp   = "nextjs-app"
	FrameworkNextPages = "nextjs-pages"
	FrameworkCRA       = "cra"
	FrameworkVite      = "vite"
	FrameworkVue       = "vue"
	FrameworkHTML      = "html"
	FrameworkUnknown   = "unknown"
)

type HostEnvironment struct {
	HasNode        bool   `json:"has_node"`
	NodeVersion    string `json:"node_version,omitempty"`
	PackageManager string `json:"package_manager"` // "bun", "pnpm", "yarn", "npm", "none"
}

type DeclaredFeature struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Category    string   `json:"category,omitempty"`
	Source      string   `json:"source"` // "readme_features", "readme_api", "package_keywords"
	Keywords    []string `json:"keywords,omitempty"`
}

type DetectedProject struct {
	Framework        string                   `json:"framework"`
	PackageManager   string                   `json:"package_manager"`
	AppName          string                   `json:"app_name"`
	Industry         string                   `json:"industry"`
	Description      string                   `json:"description"`
	Keywords         []string                 `json:"keywords"`
	Dependencies     map[string]interface{}   `json:"dependencies"`
	DevDependencies  map[string]interface{}   `json:"devDependencies"`
	Taxonomy         *taxonomy.TaxonomyResult `json:"taxonomy"`
	DeclaredFeatures []DeclaredFeature        `json:"declared_features,omitempty"`
	EntryFile        string                   `json:"entry_file,omitempty"`
}

func DetectHostEnvironment() HostEnvironment {
	env := HostEnvironment{
		HasNode:        false,
		PackageManager: "none",
	}

	nodeCmd := "node"
	if runtime.GOOS == "windows" {
		nodeCmd = "node.exe"
	}
	if p, err := exec.LookPath(nodeCmd); err == nil && p != "" {
		env.HasNode = true
		cmd := exec.Command(nodeCmd, "-v")
		if out, err := cmd.Output(); err == nil {
			env.NodeVersion = strings.TrimSpace(string(out))
		}
	}

	// Priority: bun -> pnpm -> yarn -> npm
	for _, pm := range []string{"bun", "pnpm", "yarn", "npm"} {
		cmdName := pm
		if runtime.GOOS == "windows" {
			cmdName = pm + ".cmd"
		}
		if p, err := exec.LookPath(cmdName); err == nil && p != "" {
			env.PackageManager = pm
			break
		}
		if p, err := exec.LookPath(pm); err == nil && p != "" {
			env.PackageManager = pm
			break
		}
	}

	return env
}

func DetectPackageManager(dirs ...string) string {
	dir := "."
	if len(dirs) > 0 && dirs[0] != "" {
		dir = dirs[0]
	}

	// If no package.json exists in directory, this is a non-Node or static HTML project
	if _, err := os.Stat(filepath.Join(dir, "package.json")); err != nil {
		return ""
	}

	if _, err := os.Stat(filepath.Join(dir, "pnpm-lock.yaml")); err == nil {
		return "pnpm"
	}
	if _, err := os.Stat(filepath.Join(dir, "yarn.lock")); err == nil {
		return "yarn"
	}
	if _, err := os.Stat(filepath.Join(dir, "bun.lockb")); err == nil {
		return "bun"
	}
	if _, err := os.Stat(filepath.Join(dir, "bun.lock")); err == nil {
		return "bun"
	}
	if _, err := os.Stat(filepath.Join(dir, "package-lock.json")); err == nil {
		return "npm"
	}

	host := DetectHostEnvironment()
	if host.PackageManager != "none" {
		return host.PackageManager
	}
	return "npm"
}

func ExtractReadmeSummary(dirs ...string) (string, string) {
	dir := "."
	if len(dirs) > 0 && dirs[0] != "" {
		dir = dirs[0]
	}
	candidates := []string{"README.md", "readme.md", "README.MD", "README.cn.md"}
	for _, cand := range candidates {
		p := filepath.Join(dir, cand)
		file, err := os.Open(p)
		if err != nil {
			continue
		}
		defer file.Close()

		scanner := bufio.NewScanner(file)
		title := ""
		var bodyLines []string
		inCode := false

		htmlTagRe := regexp.MustCompile(`<[^>]*>`)
		mdLinkRe := regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
		h1Re := regexp.MustCompile(`(?i)<h[12][^>]*>(.*?)</h[12]>`)

		for scanner.Scan() {
			rawLine := scanner.Text()
			trimmed := strings.TrimSpace(rawLine)
			if strings.HasPrefix(trimmed, "```") {
				inCode = !inCode
				continue
			}
			if inCode {
				continue
			}
			if title == "" {
				if strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "## ") {
					cleanedTitle := strings.TrimLeft(trimmed, "# ")
					cleanedTitle = mdLinkRe.ReplaceAllString(cleanedTitle, "$1")
					cleanedTitle = htmlTagRe.ReplaceAllString(cleanedTitle, "")
					title = strings.TrimSpace(cleanedTitle)
					continue
				} else if m := h1Re.FindStringSubmatch(trimmed); len(m) > 1 {
					title = strings.TrimSpace(htmlTagRe.ReplaceAllString(m[1], ""))
					continue
				}
			}
			if trimmed != "" && !strings.HasPrefix(trimmed, "#") && !strings.HasPrefix(trimmed, "!") && !strings.HasPrefix(trimmed, "[!") &&
				!strings.HasPrefix(trimmed, "npm ") && !strings.HasPrefix(trimmed, "git ") && !strings.HasPrefix(trimmed, "docker ") &&
				!strings.HasPrefix(trimmed, "yarn ") && !strings.HasPrefix(trimmed, "pnpm ") && !strings.HasPrefix(trimmed, "pip ") &&
				!strings.HasPrefix(trimmed, "cargo ") {
				clean := mdLinkRe.ReplaceAllString(trimmed, "$1")
				clean = htmlTagRe.ReplaceAllString(clean, "")
				clean = strings.TrimSpace(clean)
				if clean != "" && len(clean) > 3 {
					bodyLines = append(bodyLines, clean)
				}
			}
		}
		desc := strings.Join(bodyLines, " ")
		return title, desc
	}
	return "", ""
}

var stopWords = map[string]bool{
	"with": true, "from": true, "this": true, "that": true, "your": true,
	"have": true, "more": true, "when": true, "will": true, "some": true,
	"also": true, "only": true, "used": true, "using": true, "then": true,
	"about": true, "into": true, "over": true, "such": true, "than": true,
	"each": true, "other": true, "which": true, "their": true, "there": true,
	"these": true, "those": true, "where": true,
}

func extractKeywordsFromText(text string) []string {
	re := regexp.MustCompile(`[a-zA-Z0-9]{3,}`)
	matches := re.FindAllString(text, -1)
	seen := make(map[string]bool)
	var res []string
	for _, m := range matches {
		low := strings.ToLower(m)
		if !stopWords[low] && !seen[low] {
			seen[low] = true
			res = append(res, low)
		}
	}
	return res
}

func ExtractReadmeFeatures(dirs ...string) []DeclaredFeature {
	dir := "."
	if len(dirs) > 0 && dirs[0] != "" {
		dir = dirs[0]
	}
	var features []DeclaredFeature
	candidates := []string{"README.md", "readme.md", "README.MD", "README.cn.md"}

	htmlTagRe := regexp.MustCompile(`<[^>]*>`)
	mdLinkRe := regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	listRe := regexp.MustCompile(`^(?:[-*+]|\d+\.)\s+(?:\[[ xX]\]\s+)?(.*)$`)
	headerRe := regexp.MustCompile(`^#+\s+(.*)$`)

	for _, cand := range candidates {
		p := filepath.Join(dir, cand)
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		lines := strings.Split(string(data), "\n")
		inCode := false
		inFeatureSection := false
		inApiSection := false

		for _, rawLine := range lines {
			trimmed := strings.TrimSpace(rawLine)
			if strings.HasPrefix(trimmed, "```") {
				inCode = !inCode
				continue
			}
			if inCode || trimmed == "" {
				continue
			}

			if m := headerRe.FindStringSubmatch(trimmed); len(m) > 1 {
				headerText := strings.TrimSpace(m[1])
				headerText = mdLinkRe.ReplaceAllString(headerText, "$1")
				headerText = htmlTagRe.ReplaceAllString(headerText, "")

				if regexp.MustCompile(`(?i)(feature|function|capability|tools|module|usage|what is|highlights)`).MatchString(headerText) {
					inFeatureSection = true
					inApiSection = false
				} else if regexp.MustCompile(`(?i)(api|method|sdk|interface)`).MatchString(headerText) {
					inApiSection = true
					inFeatureSection = false
				} else if regexp.MustCompile(`(?i)(install|installation|license|contributing|sponsor|acknowledgement|donate|setup|build|contribute|ide setup|vscode|extensions|development|editor|prerequisites|requirements|getting started|deployment|how to|quick start|quickstart|troubleshooting|docker)`).MatchString(headerText) {
					inFeatureSection = false
					inApiSection = false
				}
				continue
			}

			// Parse list item
			if inFeatureSection || inApiSection {
				if lm := listRe.FindStringSubmatch(trimmed); len(lm) > 1 {
					featRaw := strings.TrimSpace(lm[1])
					featClean := mdLinkRe.ReplaceAllString(featRaw, "$1")
					featClean = htmlTagRe.ReplaceAllString(featClean, "")
					featClean = strings.ReplaceAll(featClean, "**", "")
					featClean = strings.ReplaceAll(featClean, "`", "")
					featClean = strings.TrimSpace(featClean)

					if len(featClean) >= 3 {
						// Filter environment, deployment, installation commands and dev guides
						if regexp.MustCompile(`(?i)(^\s*(?:npm|npx|yarn|pnpm|bun|docker|docker-compose|git|pip|brew|cargo|go|make|curl|wget)\b|requirements\.txt|prerequisites|environment variables|\.env|node\.js|python\s+\d|install|deployment|deploying|getting started|docker run)`).MatchString(featClean) {
							continue
						}
						name := featClean
						desc := ""
						if idx := strings.Index(featClean, ":"); idx > 0 {
							name = strings.TrimSpace(featClean[:idx])
							desc = strings.TrimSpace(featClean[idx+1:])
						} else if idx := strings.Index(featClean, " - "); idx > 0 {
							name = strings.TrimSpace(featClean[:idx])
							desc = strings.TrimSpace(featClean[idx+3:])
						}

						cat := "core_feature"
						src := "readme_features"
						if inApiSection {
							cat = "api_method"
							src = "readme_api"
						}

						kws := extractKeywordsFromText(featClean)
						features = append(features, DeclaredFeature{
							Name:        name,
							Description: desc,
							Category:    cat,
							Source:      src,
							Keywords:    kws,
						})
					}
				}
			}
		}

		if len(features) > 0 {
			return features
		}
	}

	return features
}

func ExtractHtmlHeadSummary(dirs ...string) (string, string) {
	dir := "."
	if len(dirs) > 0 && dirs[0] != "" {
		dir = dirs[0]
	}
	candidates := []string{"index.html", filepath.Join("public", "index.html")}
	for _, cand := range candidates {
		data, err := os.ReadFile(filepath.Join(dir, cand))
		if err != nil {
			continue
		}
		content := string(data)
		title := ""
		desc := ""

		titleRe := regexp.MustCompile(`(?i)<title[^>]*>(.*?)</title>`)
		if m := titleRe.FindStringSubmatch(content); len(m) > 1 {
			title = strings.TrimSpace(m[1])
		}

		descRe := regexp.MustCompile(`(?i)<meta\s+[^>]*name=["']description["'][^>]*content=["']([^"']*)["']`)
		if m := descRe.FindStringSubmatch(content); len(m) > 1 {
			desc = strings.TrimSpace(m[1])
		}

		return title, desc
	}
	return "", ""
}

func DetectProject(dirs ...string) DetectedProject {
	dir := "."
	if len(dirs) > 0 && dirs[0] != "" {
		dir = dirs[0]
	}

	absDir, _ := filepath.Abs(dir)
	appName := filepath.Base(absDir)
	description := ""
	keywords := []string{}
	deps := make(map[string]interface{})
	devDeps := make(map[string]interface{})
	framework := FrameworkUnknown

	readmeTitle, readmeDesc := ExtractReadmeSummary(dir)
	htmlTitle, htmlDesc := ExtractHtmlHeadSummary(dir)

	pkgPath := filepath.Join(dir, "package.json")
	if pkgData, err := os.ReadFile(pkgPath); err == nil {
		var pkgMap map[string]interface{}
		if err := json.Unmarshal(pkgData, &pkgMap); err == nil {
			if n, ok := pkgMap["name"].(string); ok && n != "" {
				appName = n
			}
			if d, ok := pkgMap["description"].(string); ok && d != "" {
				description = d
			}
			if kw, ok := pkgMap["keywords"].([]interface{}); ok {
				for _, k := range kw {
					if s, ok := k.(string); ok {
						keywords = append(keywords, s)
					}
				}
			}
			if dp, ok := pkgMap["dependencies"].(map[string]interface{}); ok {
				deps = dp
			}
			if ddp, ok := pkgMap["devDependencies"].(map[string]interface{}); ok {
				devDeps = ddp
			}

			allDeps := make(map[string]interface{})
			for k, v := range deps {
				allDeps[k] = v
			}
			for k, v := range devDeps {
				allDeps[k] = v
			}

			if _, hasNext := allDeps["next"]; hasNext {
				if existsAny(dir, "src/app/layout.tsx", "app/layout.tsx", "src/app/layout.js", "app/layout.js", "src/app/layout.jsx", "app/layout.jsx") {
					framework = FrameworkNextApp
				} else {
					framework = FrameworkNextPages
				}
			} else if hasAnyKey(allDeps, "react-scripts", "react-app-rewired", "craco", "@craco/craco") {
				framework = FrameworkCRA
			} else if hasAnyKey(allDeps, "vue", "nuxt") {
				framework = FrameworkVue
			} else if hasAnyKey(allDeps, "vite", "react", "svelte") {
				framework = FrameworkVite
			}
		}
	}

	if framework == FrameworkUnknown {
		if existsAny(dir, "src/app/layout.tsx", "app/layout.tsx", "src/app/layout.js", "app/layout.js") {
			framework = FrameworkNextApp
		} else if existsAny(dir, "src/pages/_app.tsx", "pages/_app.tsx", "src/pages/_app.js", "pages/_app.js") {
			framework = FrameworkNextPages
		} else if existsAny(dir, "vite.config.ts", "vite.config.js", "src/main.tsx", "src/main.ts") {
			framework = FrameworkVite
		} else if existsAny(dir, "index.html", "public/index.html") {
			framework = FrameworkHTML
		}
	}

	if description == "" {
		if readmeDesc != "" {
			description = readmeDesc
		} else {
			description = htmlDesc
		}
	}

	facts := taxonomy.ProjectFacts{
		Name:            appName,
		Description:     description,
		Keywords:        keywords,
		Dependencies:    deps,
		DevDependencies: devDeps,
		Framework:       framework,
		Readme: map[string]string{
			"title":       readmeTitle,
			"description": readmeDesc,
		},
		HtmlHead: map[string]string{
			"title":       htmlTitle,
			"description": htmlDesc,
		},
	}

	tax := taxonomy.InferTaxonomy(facts)

	declaredFeatures := ExtractReadmeFeatures(dir)

	// Scan defineTool configurations from src/tools/*/index.ts using per-scan catalog
	catalog := extractor.NewI18nCatalog()
	catalog.LoadI18n(dir)
	toolDefs := catalog.LoadToolDefinitions(dir)
	if len(toolDefs) > 0 {
		seenTool := make(map[string]bool)
		for _, tDef := range toolDefs {
			if tDef.Name == "" || seenTool[tDef.Name] {
				continue
			}
			seenTool[tDef.Name] = true
			declaredFeatures = append(declaredFeatures, DeclaredFeature{
				Name:        tDef.Name,
				Description: tDef.Description,
				Category:    tDef.Category,
				Source:      "tool_definition",
				Keywords:    tDef.Keywords,
			})
		}
	}
	// If package keywords exist, append as DeclaredFeature
	if len(keywords) > 0 {
		var kwClean []string
		for _, kw := range keywords {
			if len(kw) >= 3 && !stopWords[strings.ToLower(kw)] {
				kwClean = append(kwClean, strings.ToLower(kw))
			}
		}
		if len(kwClean) > 0 {
			declaredFeatures = append(declaredFeatures, DeclaredFeature{
				Name:        "Package Keywords",
				Description: strings.Join(kwClean, ", "),
				Category:    "taxonomy",
				Source:      "package_keywords",
				Keywords:    kwClean,
			})
		}
	}

	return DetectedProject{
		Framework:        framework,
		PackageManager:   DetectPackageManager(dir),
		AppName:          appName,
		Industry:         "saas",
		Description:      description,
		Keywords:         keywords,
		Dependencies:     deps,
		DevDependencies:  devDeps,
		Taxonomy:         &tax,
		DeclaredFeatures: declaredFeatures,
	}
}

func existsAny(dir string, relativePaths ...string) bool {
	for _, rp := range relativePaths {
		if _, err := os.Stat(filepath.Join(dir, rp)); err == nil {
			return true
		}
	}
	return false
}

func hasAnyKey(m map[string]interface{}, keys ...string) bool {
	for _, k := range keys {
		if _, exists := m[k]; exists {
			return true
		}
	}
	return false
}
