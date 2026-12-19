package scanner

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type PageDefinition struct {
	Path     string `json:"path"`
	FilePath string `json:"file_path"`
	Name     string `json:"name"`
	ViewType string `json:"view_type"`
}

var (
	viewNameSplitRe    = regexp.MustCompile(`[/_\\-]+`)
	nextAppPageRe      = regexp.MustCompile(`^page\.(tsx|jsx|js|ts)$`)
	nextRouteGroupRe   = regexp.MustCompile(`\(.*?\)/?`)
	toolExplicitPathRe = regexp.MustCompile(`path\s*:\s*['"]([^'"]+)['"]`)
	reactRouterTagRe   = regexp.MustCompile(`<Route\b[^>]*\bpath\s*=\s*["']([^"']+)["'][^>]*>`)
	routerObjectPathRe = regexp.MustCompile(`(?m)\bpath\s*:\s*['"](/[^'"]*)['"]`)
)

func FormatViewName(rawName string) string {
	if rawName == "" || rawName == "/" || rawName == "index" || rawName == "home" {
		return "Home"
	}
	clean := strings.Trim(rawName, "/-_\\")
	parts := viewNameSplitRe.Split(clean, -1)
	var capitalized []string
	for _, p := range parts {
		if p != "" {
			runes := []rune(p)
			capitalized = append(capitalized, strings.ToUpper(string(runes[:1]))+string(runes[1:]))
		}
	}
	return strings.Join(capitalized, " ")
}

func ScanFiles(dir string, extensions []string, ignoreDirs []string, maxDepth, currentDepth int) []string {
	var results []string
	if currentDepth > maxDepth {
		return results
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return results
	}

	ignoreMap := make(map[string]bool)
	for _, ign := range ignoreDirs {
		ignoreMap[ign] = true
	}
	extMap := make(map[string]bool)
	for _, ext := range extensions {
		extMap[strings.ToLower(ext)] = true
	}

	for _, entry := range entries {
		name := entry.Name()
		if ignoreMap[name] {
			continue
		}
		fullPath := filepath.Join(dir, name)
		if entry.IsDir() {
			results = append(results, ScanFiles(fullPath, extensions, ignoreDirs, maxDepth, currentDepth+1)...)
		} else {
			ext := strings.ToLower(filepath.Ext(name))
			if extMap[ext] {
				results = append(results, fullPath)
			}
		}
	}
	return results
}

// shouldIgnoreRouteFile excludes tests, API endpoints, layout/loading wrappers, shared components, partials, minified bundles, and type definitions.
func shouldIgnoreRouteFile(filePath, routerRoot string) bool {
	lowerBase := strings.ToLower(filepath.Base(filePath))
	lowerSlash := strings.ToLower(filepath.ToSlash(filePath))

	if strings.HasPrefix(lowerBase, "_") || strings.HasPrefix(lowerBase, ".") {
		return true
	}
	if strings.HasSuffix(lowerBase, ".min.js") || strings.HasSuffix(lowerBase, ".d.ts") {
		return true
	}
	for _, marker := range []string{".test.", ".spec.", ".stories."} {
		if strings.Contains(lowerBase, marker) {
			return true
		}
	}

	ext := strings.ToLower(filepath.Ext(lowerBase))
	stem := strings.TrimSuffix(lowerBase, ext)
	switch stem {
	case "layout", "loading", "error", "not-found", "template", "global-error", "default", "route", "_app", "_document", "_error":
		return true
	}

	for _, dirMarker := range []string{"/layouts/", "/components/", "/partials/", "/__tests__/", "/__mocks__/", "/api/"} {
		if strings.Contains(lowerSlash, dirMarker) {
			return true
		}
	}

	if routerRoot != "" {
		if rel, err := filepath.Rel(routerRoot, filePath); err == nil {
			relSlash := strings.ToLower(filepath.ToSlash(rel))
			if strings.HasPrefix(relSlash, "api/") || relSlash == "api" {
				return true
			}
		}
	}
	return false
}

func detectSPARoutes(rootDir string, ignoreDirs []string) []PageDefinition {
	srcDir := filepath.Join(rootDir, "src")
	scanRoot := rootDir
	if fi, err := os.Stat(srcDir); err == nil && fi.IsDir() {
		scanRoot = srcDir
	}
	files := ScanFiles(scanRoot, []string{".tsx", ".jsx", ".ts", ".js"}, ignoreDirs, 4, 0)

	seenPaths := make(map[string]bool)
	var spaPages []PageDefinition
	for _, f := range files {
		lower := strings.ToLower(filepath.ToSlash(f))
		base := strings.ToLower(filepath.Base(f))
		if strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.") || strings.HasSuffix(base, ".d.ts") || strings.HasSuffix(base, ".min.js") {
			continue
		}
		// Prefer likely router files or app entrypoints
		isRouterCandidate := strings.Contains(base, "router") || strings.Contains(base, "routes") ||
			strings.HasPrefix(base, "app.") || strings.HasPrefix(base, "main.") || strings.HasPrefix(base, "index.") ||
			strings.Contains(lower, "/router/")
		if !isRouterCandidate {
			continue
		}
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		content := string(data)
		hasRouterImport := strings.Contains(content, "react-router") || strings.Contains(content, "vue-router") ||
			strings.Contains(content, "createBrowserRouter") || strings.Contains(content, "createRouter") ||
			strings.Contains(content, "<Routes") || strings.Contains(content, "<Route")
		if !hasRouterImport {
			continue
		}

		for _, m := range reactRouterTagRe.FindAllStringSubmatch(content, -1) {
			p := strings.TrimSpace(m[1])
			if p == "" || p == "*" || !strings.HasPrefix(p, "/") || seenPaths[p] {
				continue
			}
			seenPaths[p] = true
			spaPages = append(spaPages, PageDefinition{
				Path:     p,
				FilePath: f,
				Name:     FormatViewName(p),
				ViewType: "spa_route",
			})
		}

		for _, m := range routerObjectPathRe.FindAllStringSubmatch(content, -1) {
			p := strings.TrimSpace(m[1])
			if p == "" || p == "*" || strings.HasPrefix(p, "/api/") || seenPaths[p] {
				continue
			}
			seenPaths[p] = true
			spaPages = append(spaPages, PageDefinition{
				Path:     p,
				FilePath: f,
				Name:     FormatViewName(p),
				ViewType: "spa_route",
			})
		}
	}

	sort.Slice(spaPages, func(i, j int) bool {
		return spaPages[i].Path < spaPages[j].Path
	})
	return spaPages
}

func DetectProjectPages(rootDir string) []PageDefinition {
	var pages []PageDefinition
	ignoreDirs := []string{"node_modules", ".git", ".next", "dist", "build", "out", ".agents", ".cache", "vendor", "backend", "prisma", "controllers", "repository", "server", "__tests__", "__mocks__"}

	// 1. Next.js App Router (app/ or src/app/)
	appRouterDir := ""
	if _, err := os.Stat(filepath.Join(rootDir, "src", "app")); err == nil {
		appRouterDir = filepath.Join(rootDir, "src", "app")
	} else if _, err := os.Stat(filepath.Join(rootDir, "app")); err == nil {
		appRouterDir = filepath.Join(rootDir, "app")
	}

	if appRouterDir != "" {
		allFiles := ScanFiles(appRouterDir, []string{".tsx", ".jsx", ".js", ".ts"}, ignoreDirs, 10, 0)
		for _, file := range allFiles {
			if shouldIgnoreRouteFile(file, appRouterDir) {
				continue
			}
			base := filepath.Base(file)
			if nextAppPageRe.MatchString(base) {
				relDir, _ := filepath.Rel(appRouterDir, filepath.Dir(file))
				routePath := "/"
				if relDir != "." && relDir != "" {
					cleanRel := strings.ReplaceAll(relDir, "\\", "/")
					cleanRel = nextRouteGroupRe.ReplaceAllString(cleanRel, "")
					cleanRel = strings.Trim(cleanRel, "/")
					if cleanRel != "" {
						routePath = "/" + cleanRel
					}
				}
				pages = append(pages, PageDefinition{
					Path:     routePath,
					FilePath: file,
					Name:     FormatViewName(routePath),
					ViewType: "route_page",
				})
			}
		}
	}

	// 2. Next.js / Nuxt Pages Router (pages/ or src/pages/)
	pagesRouterDir := ""
	if _, err := os.Stat(filepath.Join(rootDir, "src", "pages")); err == nil {
		pagesRouterDir = filepath.Join(rootDir, "src", "pages")
	} else if _, err := os.Stat(filepath.Join(rootDir, "pages")); err == nil {
		pagesRouterDir = filepath.Join(rootDir, "pages")
	}

	if pagesRouterDir != "" {
		allFiles := ScanFiles(pagesRouterDir, []string{".tsx", ".jsx", ".vue", ".js", ".ts"}, ignoreDirs, 10, 0)
		for _, file := range allFiles {
			if shouldIgnoreRouteFile(file, pagesRouterDir) {
				continue
			}
			base := filepath.Base(file)
			ext := filepath.Ext(base)
			noExt := strings.TrimSuffix(base, ext)
			relDir, _ := filepath.Rel(pagesRouterDir, filepath.Dir(file))
			cleanNoExt := strings.TrimSuffix(strings.ToLower(noExt), ".page")
			routePath := "/"
			if relDir != "." && relDir != "" {
				cleanRel := strings.ToLower(strings.ReplaceAll(relDir, "\\", "/"))
				cleanRel = strings.Trim(cleanRel, "/")
				if cleanNoExt == "index" || cleanNoExt == "home" {
					if cleanRel != "" {
						routePath = "/" + cleanRel
					}
				} else {
					if cleanRel != "" {
						routePath = "/" + cleanRel + "/" + cleanNoExt
					} else {
						routePath = "/" + cleanNoExt
					}
				}
			} else {
				if cleanNoExt != "index" && cleanNoExt != "home" {
					routePath = "/" + cleanNoExt
				}
			}
			pages = append(pages, PageDefinition{
				Path:     routePath,
				FilePath: file,
				Name:     FormatViewName(routePath),
				ViewType: "route_page",
			})
		}
	}

	// 3. Tool / plugin module directories (e.g. src/tools/*/)
	toolsDir := filepath.Join(rootDir, "src", "tools")
	if _, err := os.Stat(toolsDir); err == nil {
		entries, _ := os.ReadDir(toolsDir)
		for _, e := range entries {
			if e.IsDir() {
				toolName := e.Name()
				toolPath := filepath.Join(toolsDir, toolName)
				routePath := "/" + toolName

				indexPath := filepath.Join(toolPath, "index.ts")
				if data, err := os.ReadFile(indexPath); err == nil {
					if pm := toolExplicitPathRe.FindStringSubmatch(string(data)); len(pm) > 1 {
						routePath = pm[1]
					}
				}

				files := ScanFiles(toolPath, []string{".vue", ".tsx", ".jsx", ".ts", ".js"}, ignoreDirs, 2, 0)
				mainFile := toolPath
				if len(files) > 0 {
					mainFile = files[0]
					found := false
					for _, f := range files {
						if shouldIgnoreRouteFile(f, toolPath) {
							continue
						}
						base := filepath.Base(f)
						if strings.EqualFold(base, toolName+".vue") {
							mainFile = f
							found = true
							break
						}
					}
					if !found {
						for _, f := range files {
							if !shouldIgnoreRouteFile(f, toolPath) && strings.HasSuffix(f, ".vue") {
								mainFile = f
								found = true
								break
							}
						}
					}
					if !found {
						for _, f := range files {
							if shouldIgnoreRouteFile(f, toolPath) {
								continue
							}
							base := filepath.Base(f)
							if strings.EqualFold(base, toolName+".tsx") || strings.EqualFold(base, toolName+".jsx") {
								mainFile = f
								found = true
								break
							}
						}
					}
				}
				pages = append(pages, PageDefinition{
					Path:     routePath,
					FilePath: mainFile,
					Name:     FormatViewName(toolName),
					ViewType: "tool_view",
				})
			}
		}
	}

	// 4. Monorepo packages router (packages/*/src/pages, packages/*/pages, apps/*/src/pages)
	for _, monoParent := range []string{"packages", "apps"} {
		parentDir := filepath.Join(rootDir, monoParent)
		if fi, err := os.Stat(parentDir); err == nil && fi.IsDir() {
			entries, _ := os.ReadDir(parentDir)
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				subPkgDir := filepath.Join(parentDir, e.Name())
				for _, candSub := range []string{filepath.Join("src", "pages"), "pages", filepath.Join("src", "app"), "app"} {
					targetDir := filepath.Join(subPkgDir, candSub)
					if _, err := os.Stat(targetDir); err == nil {
						files := ScanFiles(targetDir, []string{".vue", ".tsx", ".jsx", ".js", ".ts"}, ignoreDirs, 3, 0)
						for _, file := range files {
							if shouldIgnoreRouteFile(file, targetDir) {
								continue
							}
							base := filepath.Base(file)
							ext := filepath.Ext(base)
							noExt := strings.TrimSuffix(base, ext)
							relDir, _ := filepath.Rel(targetDir, filepath.Dir(file))
							routePath := "/" + e.Name()
							if relDir != "." && relDir != "" {
								cleanRel := strings.ReplaceAll(relDir, "\\", "/")
								cleanRel = strings.Trim(cleanRel, "/")
								if noExt == "index" || noExt == "page" {
									routePath += "/" + cleanRel
								} else {
									routePath += "/" + cleanRel + "/" + noExt
								}
							} else {
								if noExt != "index" && noExt != "page" {
									routePath += "/" + noExt
								}
							}
							pages = append(pages, PageDefinition{
								Path:     routePath,
								FilePath: file,
								Name:     FormatViewName(routePath),
								ViewType: "monorepo_page",
							})
						}
					}
				}
			}
		}
	}

	// 5. MVC / Fullstack views (e.g. resources/views for Laravel/PHP/Twig/Blade)
	resourcesViewsDir := filepath.Join(rootDir, "resources", "views")
	if _, err := os.Stat(resourcesViewsDir); err == nil {
		entries, _ := os.ReadDir(resourcesViewsDir)
		for _, e := range entries {
			subPath := filepath.Join(resourcesViewsDir, e.Name())
			if e.IsDir() {
				lowerDir := strings.ToLower(e.Name())
				if lowerDir == "layouts" || lowerDir == "components" || lowerDir == "partials" {
					continue
				}
				files := ScanFiles(subPath, []string{".blade.php", ".twig", ".html", ".php"}, ignoreDirs, 2, 0)
				mainFile := subPath
				if len(files) > 0 {
					mainFile = files[0]
				}
				pages = append(pages, PageDefinition{
					Path:     "/" + e.Name(),
					FilePath: mainFile,
					Name:     FormatViewName(e.Name()),
					ViewType: "mvc_view",
				})
			} else {
				ext := filepath.Ext(e.Name())
				noExt := strings.TrimSuffix(e.Name(), ext)
				if strings.Contains(noExt, ".blade") {
					noExt = strings.TrimSuffix(noExt, ".blade")
				}
				if noExt != "index" && !strings.HasPrefix(noExt, "_") && !shouldIgnoreRouteFile(subPath, resourcesViewsDir) {
					pages = append(pages, PageDefinition{
						Path:     "/" + noExt,
						FilePath: subPath,
						Name:     FormatViewName(noExt),
						ViewType: "mvc_view",
					})
				}
			}
		}
	}

	// 6. SPA router declarations (React Router / Vue Router) when file-based routing didn't populate routes
	if len(pages) == 0 {
		pages = append(pages, detectSPARoutes(rootDir, ignoreDirs)...)
	}

	// Fallback if no pages found
	if len(pages) == 0 {
		viewType := "default"
		viewName := "Home"

		pkgPath := filepath.Join(rootDir, "package.json")
		readmePath := filepath.Join(rootDir, "README.md")
		if _, err := os.Stat(readmePath); err != nil {
			readmePath = filepath.Join(rootDir, "readme.md")
		}

		detectText := strings.ToLower(rootDir)
		if data, err := os.ReadFile(pkgPath); err == nil {
			detectText += " " + strings.ToLower(string(data))
		}
		if data, err := os.ReadFile(readmePath); err == nil {
			detectText += " " + strings.ToLower(string(data))
		}

		if strings.Contains(detectText, "whiteboard") || strings.Contains(detectText, "flowchart") || strings.Contains(detectText, "diagram") {
			viewType = "canvas_workspace"
			viewName = "Whiteboard Canvas Workspace"
		} else if strings.Contains(detectText, "dicom") || strings.Contains(detectText, "medical image") {
			viewType = "viewer_workspace"
			viewName = "Medical Viewer Workspace"
		}

		entryFile := rootDir
		candidates := []string{
			filepath.Join(rootDir, "website", "client", "src", "app.vue"),
			filepath.Join(rootDir, "website", "client", "index.html"),
			filepath.Join(rootDir, "client", "src", "App.vue"),
			filepath.Join(rootDir, "client", "src", "App.tsx"),
			filepath.Join(rootDir, "client", "src", "App.jsx"),
			filepath.Join(rootDir, "client", "index.html"),
			filepath.Join(rootDir, "src", "App.vue"),
			filepath.Join(rootDir, "src", "App.tsx"),
			filepath.Join(rootDir, "src", "App.jsx"),
			filepath.Join(rootDir, "src", "index.tsx"),
			filepath.Join(rootDir, "src", "index.jsx"),
			filepath.Join(rootDir, "src", "index.html"),
			filepath.Join(rootDir, "src", "containers", "App.jsx"),
			filepath.Join(rootDir, "public", "index.html"),
			filepath.Join(rootDir, "index.html"),
		}
		for _, cand := range candidates {
			if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
				entryFile = cand
				break
			}
		}

		pages = append(pages, PageDefinition{
			Path:     "/",
			FilePath: entryFile,
			Name:     viewName,
			ViewType: viewType,
		})
	}

	return pages
}
