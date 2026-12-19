package extractor

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

type ToolMetaInfo struct {
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	Description string   `json:"description"`
	Category    string   `json:"category"`
	Keywords    []string `json:"keywords"`
}

type I18nCatalog struct {
	mu       sync.RWMutex
	Dict     map[string]string
	ToolDefs map[string]ToolMetaInfo // keyed by route path, dir name, and slug
}

var (
	toolNameRe          = regexp.MustCompile(`name\s*:\s*(?:translate\s*\(\s*['"]([^'"]+)['"]\s*\)|['"]([^'"]+)['"])`)
	toolPathRe          = regexp.MustCompile(`path\s*:\s*['"]([^'"]+)['"]`)
	toolDescRe          = regexp.MustCompile(`description\s*:\s*(?:translate\s*\(\s*['"]([^'"]+)['"]\s*\)|['"]([^'"]+)['"])`)
	toolKwRe            = regexp.MustCompile(`keywords\s*:\s*\[([^\]]*)\]`)
	toolSingleKwRe      = regexp.MustCompile(`['"]([^'"]+)['"]`)
	toolImportRe        = regexp.MustCompile(`import\s+\{\s*tool\s+as\s+([A-Za-z0-9_]+)\s*\}\s+from\s+['"]\.\/([^'"]+)['"]`)
	toolCategoryBlockRe = regexp.MustCompile(`\{\s*name\s*:\s*['"]([^'"]+)['"]\s*,\s*components\s*:\s*\[([^\]]*)\]`)
	toolIdentRe         = regexp.MustCompile(`[A-Za-z0-9_]+`)
)

// NewI18nCatalog creates an isolated per-scan i18n and tool-definition catalog.
func NewI18nCatalog() *I18nCatalog {
	return &I18nCatalog{
		Dict:     make(map[string]string),
		ToolDefs: make(map[string]ToolMetaInfo),
	}
}

// LoadI18n loads translation files from the project directory into this catalog.
func (c *I18nCatalog) LoadI18n(rootDir string, langs ...string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()

	localesDirs := []string{
		filepath.Join(rootDir, "locales"),
		filepath.Join(rootDir, "src", "locales"),
		filepath.Join(rootDir, "src", "modules", "i18n"),
		filepath.Join(rootDir, "public", "locales"),
		filepath.Join(rootDir, "i18n"),
	}

	prefFiles := []string{
		"en.yml", "en.yaml", "en.json", "en-US.json", "en-US.yml",
	}

	// Later entries override fallback translations. Accept locale names only.
	if len(langs) > 0 && regexp.MustCompile("^[a-zA-Z]{2,3}([-_][a-zA-Z0-9]{2,8})*$").MatchString(langs[0]) {
		for _, ext := range []string{".yaml", ".yml", ".json"} {
			prefFiles = append(prefFiles, langs[0]+ext)
		}
	}
	loaded := false
	for _, lDir := range localesDirs {
		fi, err := os.Stat(lDir)
		if err != nil || !fi.IsDir() {
			continue
		}

		for _, pf := range prefFiles {
			target := filepath.Join(lDir, pf)
			if _, err := os.Stat(target); err == nil {
				loadFileIntoDict(target, c.Dict)
				loaded = true
			}
		}

		if !loaded {
			entries, err := os.ReadDir(lDir)
			if err == nil {
				for _, e := range entries {
					if e.IsDir() {
						continue
					}
					ext := strings.ToLower(filepath.Ext(e.Name()))
					if ext == ".yml" || ext == ".yaml" || ext == ".json" {
						loadFileIntoDict(filepath.Join(lDir, e.Name()), c.Dict)
						loaded = true
						break
					}
				}
			}
		}

		if loaded {
			break
		}
	}
}

func loadFileIntoDict(filePath string, dict map[string]string) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return
	}

	ext := strings.ToLower(filepath.Ext(filePath))
	var raw interface{}

	if ext == ".json" {
		if err := json.Unmarshal(data, &raw); err != nil {
			return
		}
	} else {
		if err := yaml.Unmarshal(data, &raw); err != nil {
			return
		}
	}

	flattenI18n("", raw, dict)
}

func flattenI18n(prefix string, val interface{}, dict map[string]string) {
	switch v := val.(type) {
	case string:
		if prefix != "" {
			dict[prefix] = strings.TrimSpace(v)
		}
	case map[string]interface{}:
		for k, child := range v {
			childKey := k
			if prefix != "" {
				childKey = prefix + "." + k
			}
			flattenI18n(childKey, child, dict)
		}
	case map[interface{}]interface{}:
		for k, child := range v {
			kStr := fmt.Sprintf("%v", k)
			childKey := kStr
			if prefix != "" {
				childKey = prefix + "." + kStr
			}
			flattenI18n(childKey, child, dict)
		}
	}
}

// ResolveI18nKey resolves a localization key to its translated text, falling back to formatted key suffix.
func (c *I18nCatalog) ResolveI18nKey(key string) string {
	cleanKey := strings.TrimSpace(key)
	cleanKey = strings.Trim(cleanKey, `"'`)

	if c != nil {
		c.mu.RLock()
		if val, ok := c.Dict[cleanKey]; ok && val != "" {
			c.mu.RUnlock()
			return val
		}
		lowerKey := strings.ToLower(cleanKey)
		for k, v := range c.Dict {
			if strings.ToLower(k) == lowerKey && v != "" {
				c.mu.RUnlock()
				return v
			}
		}
		c.mu.RUnlock()
	}

	parts := strings.Split(cleanKey, ".")
	last := parts[len(parts)-1]
	return formatSlugToText(last)
}

// LoadToolDefinitions scans `src/tools/` or `tools/` for defineTool configs and categories.
func (c *I18nCatalog) LoadToolDefinitions(rootDir string) map[string]ToolMetaInfo {
	if c == nil {
		return nil
	}
	toolsDirCandidates := []string{
		filepath.Join(rootDir, "src", "tools"),
		filepath.Join(rootDir, "tools"),
	}

	var toolsDir string
	for _, cand := range toolsDirCandidates {
		if fi, err := os.Stat(cand); err == nil && fi.IsDir() {
			toolsDir = cand
			break
		}
	}

	if toolsDir == "" {
		return nil
	}

	toolCategories := parseToolCategories(filepath.Join(toolsDir, "index.ts"))
	entries, err := os.ReadDir(toolsDir)
	if err != nil {
		return nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dirName := entry.Name()
		indexPath := filepath.Join(toolsDir, dirName, "index.ts")
		content, err := os.ReadFile(indexPath)
		if err != nil {
			continue
		}
		strContent := string(content)

		var meta ToolMetaInfo
		meta.Category = toolCategories[dirName]

		if pm := toolPathRe.FindStringSubmatch(strContent); len(pm) > 1 {
			meta.Path = pm[1]
		} else {
			meta.Path = "/" + dirName
		}

		if nm := toolNameRe.FindStringSubmatch(strContent); len(nm) > 2 {
			if nm[1] != "" {
				meta.Name = c.resolveDictKeyLocked(nm[1])
			} else if nm[2] != "" {
				meta.Name = nm[2]
			}
		}
		if meta.Name == "" {
			i18nKey := fmt.Sprintf("tools.%s.title", dirName)
			if val, ok := c.Dict[i18nKey]; ok {
				meta.Name = val
			} else {
				meta.Name = formatSlugToText(dirName)
			}
		}

		if dm := toolDescRe.FindStringSubmatch(strContent); len(dm) > 2 {
			if dm[1] != "" {
				meta.Description = c.resolveDictKeyLocked(dm[1])
			} else if dm[2] != "" {
				meta.Description = dm[2]
			}
		}
		if meta.Description == "" {
			i18nKey := fmt.Sprintf("tools.%s.description", dirName)
			if val, ok := c.Dict[i18nKey]; ok {
				meta.Description = val
			}
		}

		if km := toolKwRe.FindStringSubmatch(strContent); len(km) > 1 {
			rawKws := km[1]
			for _, kwMatch := range toolSingleKwRe.FindAllStringSubmatch(rawKws, -1) {
				if len(kwMatch) > 1 {
					meta.Keywords = append(meta.Keywords, strings.TrimSpace(kwMatch[1]))
				}
			}
		}

		c.ToolDefs[meta.Path] = meta
		c.ToolDefs[dirName] = meta
		c.ToolDefs[strings.TrimPrefix(meta.Path, "/")] = meta
		c.ToolDefs["/tools/"+dirName] = meta
		c.ToolDefs["tools/"+dirName] = meta
		c.ToolDefs["/tools"+meta.Path] = meta
	}

	return c.ToolDefs
}

func (c *I18nCatalog) resolveDictKeyLocked(key string) string {
	cleanKey := strings.TrimSpace(key)
	cleanKey = strings.Trim(cleanKey, `"'`)
	if val, ok := c.Dict[cleanKey]; ok && val != "" {
		return val
	}
	parts := strings.Split(cleanKey, ".")
	last := parts[len(parts)-1]
	return formatSlugToText(last)
}

func parseToolCategories(toolsIndexPath string) map[string]string {
	res := make(map[string]string)
	data, err := os.ReadFile(toolsIndexPath)
	if err != nil {
		return res
	}
	content := string(data)

	varToDir := make(map[string]string)
	for _, m := range toolImportRe.FindAllStringSubmatch(content, -1) {
		if len(m) > 2 {
			varToDir[m[1]] = m[2]
		}
	}

	for _, blockMatch := range toolCategoryBlockRe.FindAllStringSubmatch(content, -1) {
		if len(blockMatch) > 2 {
			catName := blockMatch[1]
			compStr := blockMatch[2]
			for _, idm := range toolIdentRe.FindAllString(compStr, -1) {
				if dir, ok := varToDir[idm]; ok {
					res[dir] = catName
				} else {
					res[idm] = catName
				}
			}
		}
	}

	return res
}

// GetToolMeta looks up ToolMetaInfo by route path, directory name, or file path.
func (c *I18nCatalog) GetToolMeta(routeOrDir string) (ToolMetaInfo, bool) {
	if c == nil {
		return ToolMetaInfo{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()

	clean := strings.TrimSpace(routeOrDir)
	clean = strings.ReplaceAll(clean, "\\", "/")

	candidates := []string{
		clean,
		"/" + strings.TrimPrefix(clean, "/"),
		strings.TrimPrefix(clean, "/"),
	}

	withoutTools := clean
	if strings.HasPrefix(withoutTools, "/tools/") {
		withoutTools = strings.TrimPrefix(withoutTools, "/tools/")
	} else if strings.HasPrefix(withoutTools, "tools/") {
		withoutTools = strings.TrimPrefix(withoutTools, "tools/")
	}
	if withoutTools != clean {
		candidates = append(candidates, withoutTools, "/"+withoutTools)
	}

	parts := strings.Split(clean, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		p := parts[i]
		if p == "" || strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".js") {
			continue
		}
		if ext := filepath.Ext(p); ext != "" {
			p = strings.TrimSuffix(p, ext)
		}
		candidates = append(candidates, p, "/"+p)
	}

	for _, cand := range candidates {
		if meta, ok := c.ToolDefs[cand]; ok {
			return meta, true
		}
	}
	return ToolMetaInfo{}, false
}

// MergeToolMeta merges ToolMetaInfo into a base map.
func MergeToolMeta(base map[string]string, tool ToolMetaInfo) map[string]string {
	if base == nil {
		base = make(map[string]string)
	}
	if tool.Name != "" {
		base["title"] = tool.Name
		base["name"] = tool.Name
	}
	if tool.Description != "" {
		base["description"] = tool.Description
	}
	if tool.Category != "" {
		base["category"] = tool.Category
	}
	if len(tool.Keywords) > 0 {
		base["keywords"] = strings.Join(tool.Keywords, ", ")
	}
	return base
}
