package injector

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/config"
	"github.com/loopie/cli/pkg/scanner"
)

type InstallResult struct {
	Success  bool   `json:"success"`
	Manager  string `json:"manager"`
	Method   string `json:"method"`
	ColdRepo bool   `json:"cold_repo,omitempty"`
	Warning  string `json:"warning,omitempty"`
	Message  string `json:"message,omitempty"`
	Error    string `json:"error,omitempty"`
}

type UninstallResult struct {
	Success        bool   `json:"success"`
	Manager        string `json:"manager"`
	PackageRemoved bool   `json:"package_removed"`
	Error          string `json:"error,omitempty"`
}

type InjectDetail struct {
	CreatedFiles []string `json:"created_files"`
	InjectedFile string   `json:"injected_file"`
	InjectedLine string   `json:"injected_line"`
}

type InjectOptions struct {
	Framework     string
	AppID         string
	Token         string
	CollectorHost string
	SDKScriptURL  string
	SDKScriptSRI  string
}

type ResidualCheckResult struct {
	Clean                bool     `json:"clean"`
	RemainingOccurrences []string `json:"remaining_occurrences"`
}

type EjectResult struct {
	Success         bool             `json:"success"`
	ModifiedFiles   []string         `json:"modified_files"`
	DeletedFiles    []string         `json:"deleted_files"`
	UninstallResult *UninstallResult `json:"uninstall_result"`
}

// IsProjectCold checks if project has no node_modules or pnp files
func IsProjectCold(dir string) bool {
	if dir == "" {
		dir = "."
	}
	if _, err := os.Stat(filepath.Join(dir, "node_modules")); err == nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, ".pnp.cjs")); err == nil {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, ".pnp.js")); err == nil {
		return false
	}
	return true
}

// addDependencyToManifestText inserts a dependency line directly into package.json preserving original key ordering and formatting
func addDependencyToManifestText(content, pkgName, version string) (string, bool) {
	crlf := strings.Contains(content, "\r\n")
	newline := "\n"
	if crlf {
		newline = "\r\n"
	}

	lines := strings.Split(content, newline)
	depBlockIdx := -1
	depsRe := regexp.MustCompile(`"dependencies"\s*:\s*\{`)

	for i, line := range lines {
		if depsRe.MatchString(line) {
			depBlockIdx = i
			break
		}
	}

	if depBlockIdx == -1 {
		return content, false
	}

	// Detect indentation of the dependencies line
	matches := regexp.MustCompile(`^([ \t]*)"dependencies"`).FindStringSubmatch(lines[depBlockIdx])
	baseIndent := "  "
	if len(matches) > 1 {
		baseIndent = matches[1]
	}
	itemIndent := baseIndent + "  "

	newLine := fmt.Sprintf(`%s"%s": "%s",`, itemIndent, pkgName, version)

	var newLines []string
	newLines = append(newLines, lines[:depBlockIdx+1]...)
	newLines = append(newLines, newLine)
	newLines = append(newLines, lines[depBlockIdx+1:]...)

	result := strings.Join(newLines, newline)
	if json.Valid([]byte(result)) {
		return result, true
	}
	return content, false
}

// removeDependencyFromManifestText removes a dependency line cleanly from package.json text without reordering keys or escaping characters
func removeDependencyFromManifestText(content string, pkgName string) (string, bool) {
	crlf := strings.Contains(content, "\r\n")
	newline := "\n"
	if crlf {
		newline = "\r\n"
	}

	lines := strings.Split(content, newline)
	targetIdx := -1
	pattern := fmt.Sprintf(`"%s"`, regexp.QuoteMeta(pkgName))
	pkgRe := regexp.MustCompile(pattern)

	for i, line := range lines {
		if pkgRe.MatchString(line) {
			targetIdx = i
			break
		}
	}

	if targetIdx == -1 {
		return content, false
	}

	targetLine := lines[targetIdx]
	hasTrailingComma := strings.HasSuffix(strings.TrimSpace(targetLine), ",")

	newLines := append(lines[:targetIdx:targetIdx], lines[targetIdx+1:]...)
	if !hasTrailingComma {
		// When removing the final entry, also remove the preceding trailing comma.
		for j := targetIdx - 1; j >= 0; j-- {
			trimmed := strings.TrimSpace(newLines[j])
			if trimmed != "" {
				if strings.HasSuffix(trimmed, ",") {
					lastComma := strings.LastIndex(newLines[j], ",")
					newLines[j] = newLines[j][:lastComma] + newLines[j][lastComma+1:]
				}
				break
			}
		}
	}

	result := strings.Join(newLines, newline)
	if json.Valid([]byte(result)) {
		return result, true
	}
	return content, false
}

// DefaultSDKVersionSpec is the default npm semver range written to package.json for @loopie-sh/sdk.
const DefaultSDKVersionSpec = "^2.1.0"

// WriteSDKToManifest writes @loopie-sh/sdk directly into package.json dependencies
func WriteSDKToManifest(dir string, version string) bool {
	if dir == "" {
		dir = "."
	}
	if version == "" {
		version = DefaultSDKVersionSpec
	}
	pkgPath := filepath.Join(dir, "package.json")
	data, err := os.ReadFile(pkgPath)
	if err != nil {
		return false
	}

	content := string(data)
	if strings.Contains(content, "@loopie-sh/sdk") {
		return true
	}

	// Try non-destructive text insertion first to preserve formatting and key ordering
	if updated, ok := addDependencyToManifestText(content, "@loopie-sh/sdk", version); ok {
		return os.WriteFile(pkgPath, []byte(updated), 0644) == nil
	}

	// Fallback to structural map manipulation
	var pkg map[string]interface{}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return false
	}

	deps, ok := pkg["dependencies"].(map[string]interface{})
	if !ok || deps == nil {
		deps = make(map[string]interface{})
		pkg["dependencies"] = deps
	}
	deps["@loopie-sh/sdk"] = version

	out, err := json.MarshalIndent(pkg, "", "  ")
	if err != nil {
		return false
	}
	out = append(out, '\n')
	return os.WriteFile(pkgPath, out, 0644) == nil
}

// IsSDKDependencyInstalled verifies a usable dependency, including Yarn Plug'n'Play.
func IsSDKDependencyInstalled(dir string) bool {
	for _, dependency := range []string{"@loopie-sh/sdk", "@loopie-sh/tracker"} {
		if info, err := os.Stat(filepath.Join(dir, "node_modules", dependency, "package.json")); err == nil && !info.IsDir() {
			return true
		}
	}
	for _, pnpFile := range []string{".pnp.cjs", ".pnp.js"} {
		pnpPath, err := filepath.Abs(filepath.Join(dir, pnpFile))
		if err != nil {
			continue
		}
		if info, err := os.Stat(pnpPath); err != nil || info.IsDir() {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		cmd := exec.CommandContext(ctx, "node", "--require", pnpPath, "-e",
			`for (const name of ['@loopie-sh/sdk', '@loopie-sh/tracker']) { try { require.resolve(name); process.exit(0); } catch {} } process.exit(1);`)
		cmd.Dir = dir
		err = cmd.Run()
		cancel()
		if err == nil {
			return true
		}
	}
	return false
}

// InstallSDKDependency executes package manager installation or fast fallback
func InstallSDKDependency(dir string, pkgManager string) *InstallResult {
	if dir == "" {
		dir = "."
	}
	if pkgManager == "" {
		pkgManager = "npm"
	}

	pkgPath := filepath.Join(dir, "package.json")
	if _, err := os.Stat(pkgPath); err != nil {
		return &InstallResult{Success: true, Manager: "skipped", Method: "skipped"}
	}

	// Tier 1: Cold Repository Detection
	if IsProjectCold(dir) {
		WriteSDKToManifest(dir, DefaultSDKVersionSpec)
		return &InstallResult{
			Success:  true,
			Manager:  pkgManager,
			Method:   "manifest_only",
			ColdRepo: true,
			Message:  "Cold repository detected (no node_modules). Added @loopie-sh/sdk directly to package.json without blocking install.",
		}
	}

	// Tier 2: Hot Repository - Single-process execution with fast 25s timeout
	isWindows := runtime.GOOS == "windows"
	ext := ""
	if isWindows {
		ext = ".cmd"
	}

	var cmdName string
	var cmdArgs []string

	switch pkgManager {
	case "pnpm":
		cmdName = "pnpm" + ext
		cmdArgs = []string{"add", "@loopie-sh/sdk", "--prefer-offline"}
	case "yarn":
		cmdName = "yarn" + ext
		if _, err := os.Stat(filepath.Join(dir, ".yarnrc.yml")); err == nil {
			cmdArgs = []string{"add", "@loopie-sh/sdk"}
		} else {
			cmdArgs = []string{"add", "@loopie-sh/sdk", "--non-interactive"}
		}
	case "bun":
		cmdName = "bun"
		if isWindows {
			cmdName = "bun.exe"
		}
		cmdArgs = []string{"add", "@loopie-sh/sdk"}
	case "npm":
		cmdName = "npm" + ext
		cmdArgs = []string{"install", "@loopie-sh/sdk", "--legacy-peer-deps", "--no-audit", "--no-fund"}
	default:
		cmdName = pkgManager + ext
		cmdArgs = []string{"add", "@loopie-sh/sdk"}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, cmdName, cmdArgs...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"CI=true",
		"COREPACK_ENABLE_DOWNLOAD_PROMPT=0",
		"npm_config_yes=true",
		"YARN_ENABLE_IMMUTABLE_INSTALLS=false",
	)

	err := cmd.Run()
	if err == nil {
		return &InstallResult{
			Success: true,
			Manager: pkgManager,
			Method:  "package_manager",
		}
	}

	// Tier 3: Resilient Fallback
	WriteSDKToManifest(dir, DefaultSDKVersionSpec)
	return &InstallResult{
		Success: true,
		Manager: pkgManager,
		Method:  "manifest_fallback",
		Warning: fmt.Sprintf("Package manager (%s) installation exited with error: %v. Safely added @loopie-sh/sdk to package.json manifest.", pkgManager, err),
	}
}

// UninstallSDKDependency removes @loopie-sh/sdk from manifest and node_modules
func UninstallSDKDependency(dir string, pkgManager string) *UninstallResult {
	if dir == "" {
		dir = "."
	}
	if pkgManager == "" {
		pkgManager = scanner.DetectPackageManager(dir)
	}

	isWindows := runtime.GOOS == "windows"
	ext := ""
	if isWindows {
		ext = ".cmd"
	}

	var cmdName string
	var cmdArgs []string

	switch pkgManager {
	case "pnpm":
		cmdName = "pnpm" + ext
		cmdArgs = []string{"remove", "@loopie-sh/sdk"}
	case "yarn":
		cmdName = "yarn" + ext
		cmdArgs = []string{"remove", "@loopie-sh/sdk"}
	case "bun":
		cmdName = "bun"
		if isWindows {
			cmdName = "bun.exe"
		}
		cmdArgs = []string{"remove", "@loopie-sh/sdk"}
	default:
		cmdName = "npm" + ext
		cmdArgs = []string{"uninstall", "@loopie-sh/sdk"}
	}

	hasSDKInstalled := false
	if _, err := os.Stat(filepath.Join(dir, "node_modules", "@loopie-sh", "sdk")); err == nil {
		hasSDKInstalled = true
	} else {
		for _, lockFile := range []string{"package-lock.json", "pnpm-lock.yaml", "yarn.lock", "bun.lock", "bun.lockb"} {
			if _, lErr := os.Stat(filepath.Join(dir, lockFile)); lErr == nil {
				hasSDKInstalled = true
				break
			}
		}
	}

	// 1. Hot repo with @loopie-sh/sdk installed or lockfile present: invoke package manager to update lockfiles and clean node_modules
	var pkgMgrErr error
	if hasSDKInstalled {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		cmd := exec.CommandContext(ctx, cmdName, cmdArgs...)
		cmd.Dir = dir
		pkgMgrErr = cmd.Run()
	}

	// 2. Check package.json: if @loopie-sh/sdk remains (cold repo or package manager didn't remove it),
	// perform non-destructive text line removal to keep formatting and key ordering intact.
	removedFromPkg := false
	var writeErr error
	pkgPath := filepath.Join(dir, "package.json")
	if data, err := os.ReadFile(pkgPath); err == nil {
		content := string(data)
		if strings.Contains(content, "@loopie-sh/sdk") {
			if updated, ok := removeDependencyFromManifestText(content, "@loopie-sh/sdk"); ok {
				if writeErr = os.WriteFile(pkgPath, []byte(updated), 0644); writeErr == nil {
					removedFromPkg = true
				}
			} else {
				// Fallback to structural map if text removal failed validation
				var pkg map[string]interface{}
				if json.Unmarshal(data, &pkg) == nil {
					if deps, ok := pkg["dependencies"].(map[string]interface{}); ok {
						delete(deps, "@loopie-sh/sdk")
					}
					if devDeps, ok := pkg["devDependencies"].(map[string]interface{}); ok {
						delete(devDeps, "@loopie-sh/sdk")
					}
					if out, err := json.MarshalIndent(pkg, "", "  "); err == nil {
						out = append(out, '\n')
						if writeErr = os.WriteFile(pkgPath, out, 0644); writeErr == nil {
							removedFromPkg = true
						}
					}
				}
			}
		} else {
			removedFromPkg = true
		}
	} else if os.IsNotExist(err) {
		removedFromPkg = true
	}

	success := writeErr == nil && removedFromPkg
	warning := ""
	if pkgMgrErr != nil {
		warning = fmt.Sprintf("package manager uninstall reported error: %v", pkgMgrErr)
		if !removedFromPkg {
			success = false
		}
	}
	if writeErr != nil {
		warning = fmt.Sprintf("failed updating package.json: %v", writeErr)
	}

	return &UninstallResult{
		Success:        success,
		Manager:        pkgManager,
		PackageRemoved: removedFromPkg,
		Error:          warning,
	}
}

const GitignoreBlockStart = "# >>> @loopie/ignore start >>>"
const GitignoreBlockEnd = "# <<< @loopie/ignore end <<<"

const CursorignoreBlockStart = "# >>> @loopie/cursorignore start >>>"
const CursorignoreBlockEnd = "# <<< @loopie/cursorignore end <<<"

// EnsureCursorignore adds anti-sniffing rules to .cursorignore preventing Cursor AI indexing
func EnsureCursorignore(dir string) {
	if dir == "" {
		dir = "."
	}
	ignorePath := filepath.Join(dir, ".cursorignore")
	data, err := os.ReadFile(ignorePath)
	content := ""
	if err == nil {
		content = string(data)
	}

	if strings.Contains(content, CursorignoreBlockStart) {
		return
	}

	rules := []string{
		".loopie/",
		"credentials*",
		"loopie.env*",
		"*.secret*",
		"*.key",
		"*.pem",
	}
	entry := fmt.Sprintf("\n%s\n%s\n%s\n", CursorignoreBlockStart, strings.Join(rules, "\n"), CursorignoreBlockEnd)
	if content == "" || strings.HasSuffix(content, "\n") {
		entry = fmt.Sprintf("%s\n%s\n%s\n", CursorignoreBlockStart, strings.Join(rules, "\n"), CursorignoreBlockEnd)
	}
	_ = os.WriteFile(ignorePath, []byte(content+entry), 0644)
}

// RevertCursorignore cleanly removes Loopie anti-sniffing block from .cursorignore
func RevertCursorignore(dir string) bool {
	if dir == "" {
		dir = "."
	}
	ignorePath := filepath.Join(dir, ".cursorignore")
	data, err := os.ReadFile(ignorePath)
	if err != nil {
		return false
	}
	content := string(data)
	original := content

	blockRe := regexp.MustCompile(`(?s)\r?\n?# >>> @loopie/cursorignore start >>>.*?# <<< @loopie/cursorignore end <<<\r?\n?`)
	content = blockRe.ReplaceAllString(content, "\n")

	trimmed := strings.TrimSpace(content)
	if trimmed != strings.TrimSpace(original) {
		if trimmed == "" {
			_ = os.Remove(ignorePath)
		} else {
			_ = os.WriteFile(ignorePath, []byte(trimmed+"\n"), 0644)
		}
		return true
	}
	return false
}

// EnsureGitignore adds credential/secret rules to .gitignore and automatically hardens .cursorignore for Cursor AI
func EnsureGitignore(dir string) {
	if dir == "" {
		dir = "."
	}
	// Update Cursor ignore rules.
	EnsureCursorignore(dir)

	// Update Git ignore rules.
	ignorePath := filepath.Join(dir, ".gitignore")
	data, err := os.ReadFile(ignorePath)
	content := ""
	if err == nil {
		content = string(data)
	}

	if strings.Contains(content, GitignoreBlockStart) {
		return
	}

	entry := fmt.Sprintf("\n%s\nloopie.env*\ncredentials*\n.loopie.json\n.loopie/\n%s\n", GitignoreBlockStart, GitignoreBlockEnd)
	if content == "" {
		entry = fmt.Sprintf("%s\nloopie.env*\ncredentials*\n.loopie.json\n.loopie/\n%s\n", GitignoreBlockStart, GitignoreBlockEnd)
	} else if strings.HasSuffix(content, "\n") {
		entry = fmt.Sprintf("%s\nloopie.env*\ncredentials*\n.loopie.json\n.loopie/\n%s\n", GitignoreBlockStart, GitignoreBlockEnd)
	}
	_ = os.WriteFile(ignorePath, []byte(content+entry), 0644)
}

// RevertGitignore cleanly removes Loopie ignore blocks from .gitignore and .cursorignore
func RevertGitignore(dir string) bool {
	// Restore Cursor ignore rules.
	_ = RevertCursorignore(dir)

	if dir == "" {
		dir = "."
	}
	ignorePath := filepath.Join(dir, ".gitignore")
	data, err := os.ReadFile(ignorePath)
	if err != nil {
		return false
	}
	content := string(data)
	original := content

	// 1. Remove sentinel block
	blockRe := regexp.MustCompile(`(?s)\r?\n?# >>> @loopie/ignore start >>>.*?# <<< @loopie/ignore end <<<\r?\n?`)
	content = blockRe.ReplaceAllString(content, "\n")

	// 2. Remove legacy comment block
	legacyRe := regexp.MustCompile(`(?m)^\r?\n?# Loopie credentials\r?\nloopie\.env\*\r?\n?`)
	content = legacyRe.ReplaceAllString(content, "")

	trimmed := strings.TrimSpace(content)
	if trimmed != strings.TrimSpace(original) {
		if trimmed == "" {
			_ = os.WriteFile(ignorePath, []byte(""), 0644)
		} else {
			_ = os.WriteFile(ignorePath, []byte(trimmed+"\n"), 0644)
		}
		return true
	}
	return false
}

// CleanAgentAssets cleanly removes .agents/skills/loopie and .cursor/rules/loopie.mdc, pruning empty parent dirs
func CleanAgentAssets(dir string) []string {
	if dir == "" {
		dir = "."
	}
	var cleaned []string
	skillDir := filepath.Join(dir, ".agents", "skills", "loopie")
	if _, err := os.Stat(skillDir); err == nil {
		_ = os.RemoveAll(skillDir)
		cleaned = append(cleaned, ".agents/skills/loopie")
	}

	// Prune empty parent dirs
	_ = os.Remove(filepath.Join(dir, ".agents", "skills"))
	_ = os.Remove(filepath.Join(dir, ".agents"))

	cursorRule := filepath.Join(dir, ".cursor", "rules", "loopie.mdc")
	if _, err := os.Stat(cursorRule); err == nil {
		_ = os.Remove(cursorRule)
		cleaned = append(cleaned, ".cursor/rules/loopie.mdc")
	}
	_ = os.Remove(filepath.Join(dir, ".cursor", "rules"))
	_ = os.Remove(filepath.Join(dir, ".cursor"))

	return cleaned
}

// GetGitEmail retrieves git user.email
func GetGitEmail() string {
	cmd := exec.Command("git", "config", "user.email")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// InjectSkill writes SKILL.md and cursor rules into project
func InjectSkill(dir string) string {
	if dir == "" {
		dir = "."
	}
	EnsureGitignore(dir)

	skillBytes, err := assets.SkillTemplateFS.ReadFile("skill-template/SKILL.md")
	if err != nil {
		return ""
	}

	agentSkillDir := filepath.Join(dir, ".agents", "skills", "loopie")
	if err := os.MkdirAll(agentSkillDir, 0755); err != nil {
		return ""
	}
	if err := os.WriteFile(filepath.Join(agentSkillDir, "SKILL.md"), skillBytes, 0644); err != nil {
		return ""
	}

	cursorRulesDir := filepath.Join(dir, ".cursor", "rules")
	if err := os.MkdirAll(cursorRulesDir, 0755); err != nil {
		return ""
	}
	if err := os.WriteFile(filepath.Join(cursorRulesDir, "loopie.mdc"), skillBytes, 0644); err != nil {
		return ""
	}

	return ".agents/skills/loopie/SKILL.md"
}

// InjectSDKWithOptions injects tracking code with explicit collector token, host, and optional candidate SDK script URL.
// HasInjectableEntry reports whether dir contains at least one supported frontend entrypoint for framework
// without modifying any files on disk (used for atomic preflight before cloud registration).
func HasInjectableEntry(dir, framework string) bool {
	if dir == "" {
		dir = "."
	}
	switch framework {
	case scanner.FrameworkNextApp:
		return existsAny(dir, "src/app/layout.tsx", "app/layout.tsx", "src/app/layout.js", "app/layout.js", "src/app/layout.jsx", "app/layout.jsx")
	case scanner.FrameworkNextPages:
		return existsAny(dir, "src/pages/_app.tsx", "pages/_app.tsx", "src/pages/_app.jsx", "pages/_app.jsx", "src/pages/_app.js", "pages/_app.js")
	case scanner.FrameworkCRA:
		return existsAny(dir, "src/index.tsx", "src/index.ts", "src/index.jsx", "src/index.js")
	case scanner.FrameworkVue:
		return existsAny(dir, "src/main.ts", "src/main.js", "src/App.vue")
	case scanner.FrameworkVite:
		return existsAny(dir, "src/main.tsx", "src/main.ts", "src/main.jsx", "src/main.js", "src/index.tsx", "src/index.ts", "src/index.jsx", "src/index.js")
	case scanner.FrameworkHTML:
		return existsAny(dir, "index.html", "public/index.html", "src/index.html")
	default:
		return existsAny(dir,
			"src/app/layout.tsx", "app/layout.tsx", "src/app/layout.js", "app/layout.js", "src/app/layout.jsx", "app/layout.jsx",
			"src/pages/_app.tsx", "pages/_app.tsx", "src/pages/_app.jsx", "pages/_app.jsx", "src/pages/_app.js", "pages/_app.js",
			"src/index.tsx", "src/index.ts", "src/index.jsx", "src/index.js", "src/index.cjs",
			"src/main.tsx", "src/main.ts", "src/main.jsx", "src/main.js", "src/main.cjs", "src/App.vue",
			"index.html", "public/index.html", "src/index.html",
		)
	}
}

func InjectSDKWithOptions(dir string, opts InjectOptions) *InjectDetail {
	if dir == "" {
		dir = "."
	}
	opts.AppID = strings.TrimSpace(opts.AppID)
	opts.Token = strings.TrimSpace(opts.Token)
	if opts.Token == "" {
		opts.Token = opts.AppID
	}
	if opts.AppID == "" {
		opts.AppID = opts.Token
	}
	opts.CollectorHost = strings.TrimSpace(opts.CollectorHost)
	if opts.CollectorHost == "" {
		if envHost := strings.TrimSpace(os.Getenv("LOOPIE_COLLECTOR_HOST")); envHost != "" {
			opts.CollectorHost = envHost
		} else if envHost := strings.TrimSpace(os.Getenv("LOOPIE_DATA_HOST")); envHost != "" {
			opts.CollectorHost = envHost
		}
	}
	opts.SDKScriptURL = strings.TrimSpace(opts.SDKScriptURL)
	if opts.SDKScriptURL == "" {
		opts.SDKScriptURL = strings.TrimSpace(os.Getenv("LOOPIE_SDK_SCRIPT_URL"))
	}
	opts.SDKScriptSRI = strings.TrimSpace(opts.SDKScriptSRI)
	if opts.SDKScriptSRI == "" && opts.SDKScriptURL != "" {
		opts.SDKScriptSRI = strings.TrimSpace(os.Getenv("LOOPIE_SDK_SCRIPT_SRI"))
	}

	switch opts.Framework {
	case scanner.FrameworkNextApp:
		return injectNextAppDetails(dir, opts)
	case scanner.FrameworkNextPages:
		return injectDedicatedInit(dir, opts, []string{
			"src/pages/_app.tsx", "pages/_app.tsx",
			"src/pages/_app.jsx", "pages/_app.jsx",
			"src/pages/_app.js", "pages/_app.js",
		})
	case scanner.FrameworkCRA:
		return injectDedicatedInit(dir, opts, []string{
			"src/index.tsx", "src/index.ts",
			"src/index.jsx", "src/index.js",
		})
	case scanner.FrameworkVue:
		return injectDedicatedInit(dir, opts, []string{
			"src/main.ts", "src/main.js", "src/App.vue",
		})
	case scanner.FrameworkVite:
		return injectDedicatedInit(dir, opts, []string{
			"src/main.tsx", "src/main.ts",
			"src/main.jsx", "src/main.js",
			"src/index.tsx", "src/index.ts",
			"src/index.jsx", "src/index.js",
		})
	case scanner.FrameworkHTML:
		return injectHTMLDetails(dir, opts)
	default:
		if existsAny(dir, "src/app/layout.tsx", "app/layout.tsx", "src/app/layout.js", "app/layout.js", "src/app/layout.jsx", "app/layout.jsx") {
			return injectNextAppDetails(dir, opts)
		}
		if existsAny(dir, "src/pages/_app.tsx", "pages/_app.tsx", "src/pages/_app.jsx", "pages/_app.jsx", "src/pages/_app.js", "pages/_app.js") {
			return injectDedicatedInit(dir, opts, []string{
				"src/pages/_app.tsx", "pages/_app.tsx",
				"src/pages/_app.jsx", "pages/_app.jsx",
				"src/pages/_app.js", "pages/_app.js",
			})
		}
		if existsAny(dir, "src/index.tsx", "src/index.ts", "src/index.jsx", "src/index.js", "src/index.cjs") {
			return injectDedicatedInit(dir, opts, []string{
				"src/index.tsx", "src/index.ts",
				"src/index.jsx", "src/index.js",
				"src/index.cjs",
			})
		}
		if existsAny(dir, "src/main.tsx", "src/main.ts", "src/main.jsx", "src/main.js", "src/main.cjs", "src/App.vue") {
			return injectDedicatedInit(dir, opts, []string{
				"src/main.tsx", "src/main.ts",
				"src/main.jsx", "src/main.js",
				"src/main.cjs",
				"src/App.vue",
			})
		}
		if existsAny(dir, "index.html", "public/index.html", "src/index.html") {
			return injectHTMLDetails(dir, opts)
		}
		return injectDedicatedInit(dir, opts, nil)
	}
}

func shouldInjectCustomAPIURL(apiUrl string) bool {
	trimmed := strings.TrimSpace(apiUrl)
	if trimmed == "" {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return false
	}
	allowInsecure := strings.EqualFold(strings.TrimSpace(os.Getenv("LOOPIE_ALLOW_INSECURE_COLLECTOR_HOST")), "1") ||
		strings.EqualFold(strings.TrimSpace(os.Getenv("LOOPIE_ALLOW_INSECURE_COLLECTOR_HOST")), "true")
	if !strings.EqualFold(u.Scheme, "https") {
		if !(allowInsecure && strings.EqualFold(u.Scheme, "http")) {
			return false
		}
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	if !allowInsecure && net.ParseIP(host) != nil {
		return false
	}
	normalized := strings.TrimRight(trimmed, "/")
	if normalized == "https://api.loopie.one" || normalized == "https://loopie.one" {
		return false
	}
	return true
}

func injectNextAppDetails(dir string, opts InjectOptions) *InjectDetail {
	candidates := []string{
		"src/app/layout.tsx", "app/layout.tsx",
		"src/app/layout.jsx", "app/layout.jsx",
		"src/app/layout.js", "app/layout.js",
	}

	hostOpt := ""
	if shouldInjectCustomAPIURL(opts.CollectorHost) {
		hostOpt = fmt.Sprintf(", host: '%s'", strings.TrimRight(strings.TrimSpace(opts.CollectorHost), "/"))
	}

	var targetPath, relPath string
	for _, cand := range candidates {
		p := filepath.Join(dir, cand)
		if _, err := os.Stat(p); err == nil {
			targetPath = p
			relPath = cand
			break
		}
	}

	compDir := filepath.Join(dir, "components")
	if _, err := os.Stat(filepath.Join(dir, "src")); err == nil {
		compDir = filepath.Join(dir, "src", "components")
	}
	_ = os.MkdirAll(compDir, 0755)

	ext := ".tsx"
	if targetPath != "" && (strings.HasSuffix(targetPath, ".js") || strings.HasSuffix(targetPath, ".jsx")) {
		ext = ".jsx"
	}
	compPath := filepath.Join(compDir, "LoopieTracker"+ext)
	compContent := fmt.Sprintf("'use client';\n\nimport { useEffect } from 'react';\nimport { initLoopie } from '@loopie-sh/sdk';\n\nexport function LoopieTracker() {\n  useEffect(() => {\n    initLoopie({ token: '%s'%s });\n  }, []);\n  return null;\n}\n", opts.Token, hostOpt)
	_ = os.WriteFile(compPath, []byte(compContent), 0644)
	compRel, _ := filepath.Rel(dir, compPath)

	createdFiles := []string{filepath.ToSlash(compRel)}

	if targetPath == "" {
		return &InjectDetail{
			CreatedFiles: createdFiles,
			InjectedFile: filepath.ToSlash(compRel),
		}
	}

	data, err := os.ReadFile(targetPath)
	if err != nil {
		return &InjectDetail{
			CreatedFiles: createdFiles,
			InjectedFile: relPath,
		}
	}
	content := string(data)
	if strings.Contains(content, "LoopieTracker") {
		return &InjectDetail{
			CreatedFiles: createdFiles,
			InjectedFile: relPath,
			InjectedLine: "<LoopieTracker />",
		}
	}

	importPath := "./LoopieTracker"
	if filepath.Dir(targetPath) != compDir {
		relToComp, err := filepath.Rel(filepath.Dir(targetPath), compPath)
		if err == nil {
			importPath = strings.TrimSuffix(filepath.ToSlash(relToComp), ext)
			if !strings.HasPrefix(importPath, ".") {
				importPath = "./" + importPath
			}
		}
	}

	importLine := fmt.Sprintf("import { LoopieTracker } from '%s';", importPath)
	content = insertImportAfterDirectives(content, importLine)

	bodyRe := regexp.MustCompile(`(?m)^([ \t]*)<\/body>`)
	// Match JSX {children} / {props.children} without matching function parameter destructuring ({ children })
	childrenRe := regexp.MustCompile(`(?m)^([ \t]*)(?:<[A-Za-z0-9_.]*[^>]*>\s*)?\{(?:props\.)?children\}`)

	if bodyMatches := bodyRe.FindStringSubmatchIndex(content); len(bodyMatches) >= 4 {
		// Preserves exact original indentation of </body> without mutating it
		indent := content[bodyMatches[2]:bodyMatches[3]]
		trackerLine := indent + "  <LoopieTracker />\n"
		insertPos := bodyMatches[2]
		content = content[:insertPos] + trackerLine + content[insertPos:]
	} else if childMatches := findJSXChildrenLine(content, childrenRe); len(childMatches) >= 4 {
		indent := content[childMatches[2]:childMatches[3]]
		trackerLine := "\n" + indent + "<LoopieTracker />"
		insertPos := childMatches[1]
		content = content[:insertPos] + trackerLine + content[insertPos:]
	} else if strings.Contains(content, "</body>") {
		content = strings.Replace(content, "</body>", "  <LoopieTracker />\n</body>", 1)
	} else {
		content += "\n<LoopieTracker />"
	}
	_ = os.WriteFile(targetPath, []byte(content), 0644)

	return &InjectDetail{
		CreatedFiles: createdFiles,
		InjectedFile: relPath,
		InjectedLine: "<LoopieTracker />",
	}
}

func isCommonJSEntry(targetPath, content string) bool {
	if strings.HasSuffix(targetPath, ".cjs") {
		return true
	}
	if !strings.HasSuffix(targetPath, ".js") {
		return false
	}
	hasRequire := strings.Contains(content, "require(") || strings.Contains(content, "module.exports")
	hasESM := regexp.MustCompile(`(?m)^\s*(?:import|export)\s+`).MatchString(content)
	return hasRequire && !hasESM
}

func injectDedicatedInit(dir string, opts InjectOptions, candidateEntries []string) *InjectDetail {
	var targetPath, relPath string
	for _, cand := range candidateEntries {
		p := filepath.Join(dir, cand)
		if _, err := os.Stat(p); err == nil {
			targetPath = p
			relPath = cand
			break
		}
	}

	var targetContent string
	if targetPath != "" {
		if raw, err := os.ReadFile(targetPath); err == nil {
			targetContent = string(raw)
		}
	}

	useCJS := targetPath != "" && isCommonJSEntry(targetPath, targetContent)

	isTS := false
	if !useCJS {
		if _, err := os.Stat(filepath.Join(dir, "tsconfig.json")); err == nil {
			isTS = true
		} else if targetPath != "" && (strings.HasSuffix(targetPath, ".ts") || strings.HasSuffix(targetPath, ".tsx")) {
			isTS = true
		}
	}

	ext := ".js"
	if useCJS && strings.HasSuffix(targetPath, ".cjs") {
		ext = ".cjs"
	} else if isTS {
		ext = ".ts"
	}

	hostOpt := ""
	if shouldInjectCustomAPIURL(opts.CollectorHost) {
		hostOpt = fmt.Sprintf(",\n    host: '%s'", strings.TrimRight(strings.TrimSpace(opts.CollectorHost), "/"))
	}

	initDir := dir
	initRelDir := ""
	if _, err := os.Stat(filepath.Join(dir, "src")); err == nil {
		initDir = filepath.Join(dir, "src")
		initRelDir = "src/"
	}

	initFileName := "loopie.init" + ext
	initFullPath := filepath.Join(initDir, initFileName)
	initRelPath := initRelDir + initFileName

	var initContent string
	if useCJS {
		initContent = fmt.Sprintf("// Automatically generated by Loopie CLI.\nconst { initLoopie } = require('@loopie-sh/sdk');\n\nif (typeof window !== 'undefined') {\n  initLoopie({\n    token: '%s'%s\n  });\n}\n", opts.Token, hostOpt)
	} else {
		initContent = fmt.Sprintf("// Automatically generated by Loopie CLI.\nimport { initLoopie } from '@loopie-sh/sdk';\n\nif (typeof window !== 'undefined') {\n  initLoopie({\n    token: '%s'%s\n  });\n}\n", opts.Token, hostOpt)
	}
	_ = os.WriteFile(initFullPath, []byte(initContent), 0644)

	createdFiles := []string{filepath.ToSlash(initRelPath)}

	if targetPath == "" {
		return &InjectDetail{
			CreatedFiles: createdFiles,
			InjectedFile: filepath.ToSlash(initRelPath),
		}
	}

	content := targetContent
	if strings.Contains(content, "loopie.init") || strings.Contains(content, "initLoopie") {
		existingLine := "import './loopie.init';"
		if useCJS && strings.Contains(content, "require(") {
			existingLine = "require('./loopie.init');"
		} else if !strings.Contains(content, existingLine) && strings.Contains(content, "initLoopie") {
			existingLine = "initLoopie"
		}
		return &InjectDetail{
			CreatedFiles: createdFiles,
			InjectedFile: relPath,
			InjectedLine: existingLine,
		}
	}

	relImport, err := filepath.Rel(filepath.Dir(targetPath), initFullPath)
	importPath := "./loopie.init"
	if err == nil {
		cleanRel := strings.TrimSuffix(filepath.ToSlash(relImport), ext)
		if !strings.HasPrefix(cleanRel, ".") {
			cleanRel = "./" + cleanRel
		}
		importPath = cleanRel
	}

	importLine := fmt.Sprintf("import '%s';", importPath)
	if useCJS {
		importLine = fmt.Sprintf("require('%s');", importPath)
	}

	if strings.HasSuffix(targetPath, ".vue") {
		scriptTagRe := regexp.MustCompile(`(?is)<script\b[^>]*>`)
		if loc := scriptTagRe.FindStringIndex(content); loc != nil {
			content = content[:loc[1]] + "\n" + importLine + content[loc[1]:]
		} else {
			if !strings.HasSuffix(content, "\n") {
				content += "\n"
			}
			content += "\n<script setup>\n" + importLine + "\n</script>\n"
		}
		_ = os.WriteFile(targetPath, []byte(content), 0644)
		return &InjectDetail{
			CreatedFiles: createdFiles,
			InjectedFile: relPath,
			InjectedLine: importLine,
		}
	}

	newContent := insertImportAfterDirectives(content, importLine)
	_ = os.WriteFile(targetPath, []byte(newContent), 0644)

	return &InjectDetail{
		CreatedFiles: createdFiles,
		InjectedFile: relPath,
		InjectedLine: importLine,
	}
}

var directiveLineRe = regexp.MustCompile(`(?i)^\s*['"]use (?:client|server|strict)['"];?\s*$`)

func insertImportAfterDirectives(content, importLine string) string {
	norm := strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	insertIdx := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || directiveLineRe.MatchString(line) || strings.HasPrefix(trimmed, "//") {
			if directiveLineRe.MatchString(line) {
				insertIdx = i + 1
			}
			continue
		}
		break
	}
	if insertIdx == 0 {
		return importLine + "\n" + content
	}
	out := make([]string, 0, len(lines)+1)
	out = append(out, lines[:insertIdx]...)
	out = append(out, importLine)
	out = append(out, lines[insertIdx:]...)
	return strings.Join(out, "\n")
}

func findJSXChildrenLine(content string, re *regexp.Regexp) []int {
	all := re.FindAllStringSubmatchIndex(content, -1)
	for _, m := range all {
		lineStart := m[0]
		lineEnd := m[1]
		for lineEnd < len(content) && content[lineEnd] != '\n' {
			lineEnd++
		}
		line := strings.TrimSpace(content[lineStart:lineEnd])
		if strings.Contains(line, "function ") || strings.Contains(line, "export ") || strings.Contains(line, "interface ") || strings.Contains(line, "type ") || strings.Contains(line, "=>") {
			continue
		}
		return m
	}
	return nil
}

const (
	sdkPinnedCDNURL = "https://cdn.jsdelivr.net/npm/@loopie-sh/sdk@2.1.0/dist/tracker.global.js"
	sdkPinnedSRI    = "sha384-jnGGh9DmA7mwwFpJTmqnE5xHqk8HnQpreYZwl/LvLRODx/2MOVrhagXOcA0kqKLi"
)

func injectHTMLDetails(dir string, opts InjectOptions) *InjectDetail {
	hostAttr := ""
	if shouldInjectCustomAPIURL(opts.CollectorHost) {
		hostAttr = fmt.Sprintf(` data-host="%s"`, strings.TrimRight(strings.TrimSpace(opts.CollectorHost), "/"))
	}
	candidates := []string{"index.html", "public/index.html", "src/index.html"}
	contractAttr := fmt.Sprintf(" data-event-contract-url=\"/.loopie/contexts/%s.events.json\"", opts.AppID)

	scriptURL := opts.SDKScriptURL
	integrityAttr := ""
	if scriptURL == "" {
		scriptURL = sdkPinnedCDNURL
		integrityAttr = fmt.Sprintf(` integrity="%s" crossorigin="anonymous"`, sdkPinnedSRI)
	} else if opts.SDKScriptSRI != "" {
		integrityAttr = fmt.Sprintf(` integrity="%s" crossorigin="anonymous"`, opts.SDKScriptSRI)
	}

	tagCore := fmt.Sprintf(`<script defer src="%s"%s data-token="%s"%s%s></script>`, scriptURL, integrityAttr, opts.Token, contractAttr, hostAttr)
	scriptTag := "    <!-- Loopie Analytics -->\n    " + tagCore

	existingScriptRe := regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>`)

	for _, cand := range candidates {
		p := filepath.Join(dir, cand)
		if data, err := os.ReadFile(p); err == nil {
			content := string(data)
			lowerContent := strings.ToLower(content)
			if strings.Contains(content, "tracker.global.js") || strings.Contains(content, "cdn.loopie.one/sdk.js") || (strings.Contains(lowerContent, "data-token=") && strings.Contains(lowerContent, "loopie")) {
				existingLine := tagCore
				if !strings.Contains(content, existingLine) {
					for _, m := range existingScriptRe.FindAllString(content, -1) {
						lm := strings.ToLower(m)
						if strings.Contains(m, "tracker.global.js") || strings.Contains(m, "cdn.loopie.one/sdk.js") || (strings.Contains(lm, "data-token=") && strings.Contains(lm, "loopie")) {
							existingLine = m
							break
						}
					}
				}
				return &InjectDetail{
					InjectedFile: cand,
					InjectedLine: existingLine,
				}
			}
			bodyRe := regexp.MustCompile(`(?m)^([ \t]*)<\/body>`)
			headRe := regexp.MustCompile(`(?m)^([ \t]*)<\/head>`)
			var writtenBlock string
			if headMatches := headRe.FindStringSubmatchIndex(content); len(headMatches) >= 4 {
				indent := content[headMatches[2]:headMatches[3]]
				insertPos := headMatches[2]
				writtenBlock = indent + "  <!-- Loopie Analytics -->\n" + indent + "  " + tagCore
				content = content[:insertPos] + writtenBlock + "\n" + content[insertPos:]
			} else if bodyMatches := bodyRe.FindStringSubmatchIndex(content); len(bodyMatches) >= 4 {
				indent := content[bodyMatches[2]:bodyMatches[3]]
				insertPos := bodyMatches[2]
				writtenBlock = indent + "  <!-- Loopie Analytics -->\n" + indent + "  " + tagCore
				content = content[:insertPos] + writtenBlock + "\n" + content[insertPos:]
			} else if strings.Contains(content, "</head>") {
				writtenBlock = scriptTag
				content = strings.Replace(content, "</head>", writtenBlock+"\n</head>", 1)
			} else if strings.Contains(content, "</body>") {
				writtenBlock = scriptTag
				content = strings.Replace(content, "</body>", writtenBlock+"\n</body>", 1)
			} else {
				writtenBlock = scriptTag
				content += "\n" + writtenBlock + "\n"
			}
			_ = os.WriteFile(p, []byte(content), 0644)
			return &InjectDetail{
				InjectedFile: cand,
				InjectedLine: writtenBlock,
			}
		}
	}

	return injectDedicatedInit(dir, opts, candidates)
}

// EjectSDKOnly removes SDK tracking code, dedicated init files, and @loopie-sh/sdk dependency without touching .loopie.json, .gitignore, or AI skills.
func EjectSDKOnly(dir string) *EjectResult {
	return ejectSDKWithOptions(dir, false)
}

// EjectSDK removes tracking components, cleans entry files, and uninstalls SDK
func EjectSDK(dir string) *EjectResult {
	return ejectSDKWithOptions(dir, true)
}

func isNonSDKManagedAsset(rel string) bool {
	norm := filepath.ToSlash(filepath.Clean(rel))
	if norm == ".loopie.json" || norm == "loopie.env" || norm == ".gitignore" {
		return true
	}
	if strings.HasPrefix(norm, ".agents/") || strings.HasPrefix(norm, ".cursor/") || strings.HasSuffix(norm, "SKILL.md") || strings.HasSuffix(norm, ".mdc") {
		return true
	}
	return false
}

func ejectSDKWithOptions(dir string, cleanWorkspaceAssets bool) *EjectResult {
	if dir == "" {
		dir = "."
	}

	var modifiedFiles []string
	var deletedFiles []string

	// 1. Manifest-driven removal if .loopie.json is available
	cfg, _ := config.GetLocalConfig(dir)
	if cfg != nil && cfg.Assets != nil {
		for _, rel := range cfg.Assets.CreatedFiles {
			if !cleanWorkspaceAssets && isNonSDKManagedAsset(rel) {
				continue
			}
			if norm := filepath.ToSlash(filepath.Clean(rel)); norm == ".loopie.json" {
				// .loopie.json ownership belongs to clean all, not EjectSDK
				continue
			}
			p := filepath.Join(dir, rel)
			if _, err := os.Stat(p); err == nil {
				if os.Remove(p) == nil {
					deletedFiles = append(deletedFiles, filepath.ToSlash(rel))
				}
			}
		}
		for _, inj := range cfg.Assets.EntryInjections {
			p := filepath.Join(dir, inj.File)
			if data, err := os.ReadFile(p); err == nil {
				content := string(data)
				original := content
				if inj.Line != "" {
					content = strings.Replace(content, inj.Line+"\n", "", -1)
					content = strings.Replace(content, inj.Line, "", -1)
				}
				if content != original {
					_ = os.WriteFile(p, []byte(content), 0644)
					if !ContainsString(modifiedFiles, filepath.ToSlash(inj.File)) {
						modifiedFiles = append(modifiedFiles, filepath.ToSlash(inj.File))
					}
				}
			}
		}
	}

	// 2. Standard dedicated files cleanup (prunes all created assets)
	standardFiles := []string{
		"src/loopie.init.ts", "src/loopie.init.js",
		"loopie.init.ts", "loopie.init.js",
		"src/components/LoopieTracker.tsx", "components/LoopieTracker.tsx",
		"src/components/LoopieTracker.jsx", "components/LoopieTracker.jsx",
		"src/components/LoopieTracker.js", "components/LoopieTracker.js",
		"loopie.config.ts", "loopie.config.js",
	}

	for _, rel := range standardFiles {
		fullPath := filepath.Join(dir, rel)
		if _, err := os.Stat(fullPath); err == nil {
			if os.Remove(fullPath) == nil {
				if !ContainsString(deletedFiles, filepath.ToSlash(rel)) {
					deletedFiles = append(deletedFiles, filepath.ToSlash(rel))
				}
			}
		}
	}

	// 3. Clean up entry code files
	candidates := []string{
		"src/app/layout.tsx", "app/layout.tsx",
		"src/app/layout.jsx", "app/layout.jsx",
		"src/app/layout.js", "app/layout.js",
		"src/pages/_app.tsx", "pages/_app.tsx",
		"src/pages/_app.jsx", "pages/_app.jsx",
		"src/pages/_app.js", "pages/_app.js",
		"src/main.tsx", "src/main.ts",
		"src/main.jsx", "src/main.js",
		"src/index.tsx", "src/index.ts",
		"src/index.jsx", "src/index.js",
		"src/App.vue", "src/App.tsx", "src/App.jsx",
		"index.html", "public/index.html", "src/index.html",
	}

	cleanRegexes := []*regexp.Regexp{
		regexp.MustCompile(`(?m)^[ \t]*import\s+['"][^'"]*loopie\.init['"];?[ \t]*\r?\n?`),
		regexp.MustCompile(`(?m)^[ \t]*import\s+\{\s*LoopieTracker\s*\}\s+from\s+['"][^'"]*LoopieTracker['"];?[ \t]*\r?\n?`),
		regexp.MustCompile(`(?m)^[ \t]*<LoopieTracker\s*\/>[ \t]*\r?\n?`),
		regexp.MustCompile(`(?m)^[ \t]*<!--\s*Loopie\s+Analytics\s*-->[ \t]*\r?\n?`),
		regexp.MustCompile(`(?m)^[ \t]*<script\s+[^>]*tracker\.global\.js[^>]*><\/script>[ \t]*\r?\n?`),
		regexp.MustCompile(`(?m)^[ \t]*<script\s+[^>]*cdn\.loopie\.dev\/sdk\.js[^>]*><\/script>[ \t]*\r?\n?`),
		// Backward compatibility for legacy inlined injections:
		regexp.MustCompile(`(?m)^[ \t]*import\s+\{\s*initLoopie\s*\}\s+from\s+['"]@loopie-sh\/sdk['"];?[ \t]*\r?\n?`),
		regexp.MustCompile(`(?m)^[ \t]*const\s+\{\s*initLoopie\s*\}\s*=\s*require\(\s*['"]@loopie-sh\/sdk['"]\s*\);?[ \t]*\r?\n?`),
		regexp.MustCompile(`(?m)^[ \t]*\/\/\s*Loopie SDK\s*-\s*User Analytics[ \t]*\r?\n?`),
		regexp.MustCompile(`(?s)\s*if\s*\(\s*typeof\s+window\s*!==\s*['"]undefined['"]\s*\)\s*\{\s*initLoopie\(\{.*?\n\s*\}\);?\s*\}`),
		regexp.MustCompile(`(?s)\s*onMounted\(\s*\(\s*\)\s*=>\s*\{\s*initLoopie\(\{.*?\n\s*\}\);?\s*\}\s*\);?`),
		regexp.MustCompile(`(?s)\s*initLoopie\(\s*\{.*?\n\s*\}\s*\);?`),
	}

	for _, rel := range candidates {
		fullPath := filepath.Join(dir, rel)
		if data, err := os.ReadFile(fullPath); err == nil {
			content := string(data)
			original := content
			for _, re := range cleanRegexes {
				content = re.ReplaceAllString(content, "")
			}
			if content != original {
				_ = os.WriteFile(fullPath, []byte(content), 0644)
				if !ContainsString(modifiedFiles, filepath.ToSlash(rel)) {
					modifiedFiles = append(modifiedFiles, filepath.ToSlash(rel))
				}
			}
		}
	}

	if cleanWorkspaceAssets {
		// 4. Revert Gitignore sentinel block
		RevertGitignore(dir)

		// 5. Clean AI Agent skill files and IDE rules
		CleanAgentAssets(dir)
	}

	// 6. Uninstall @loopie-sh/sdk dependency from package manager
	uninstallResult := UninstallSDKDependency(dir, "")

	success := uninstallResult == nil || uninstallResult.Success
	return &EjectResult{
		Success:         success,
		ModifiedFiles:   modifiedFiles,
		DeletedFiles:    deletedFiles,
		UninstallResult: uninstallResult,
	}
}

// ResidualCheck performs in-memory diagnosis after clean to verify complete removal
func ResidualCheck(dir string) *ResidualCheckResult {
	if dir == "" {
		dir = "."
	}
	var occurrences []string

	// 1. Check package.json
	pkgPath := filepath.Join(dir, "package.json")
	if data, err := os.ReadFile(pkgPath); err == nil {
		var pkg map[string]interface{}
		if json.Unmarshal(data, &pkg) == nil {
			deps, _ := pkg["dependencies"].(map[string]interface{})
			devDeps, _ := pkg["devDependencies"].(map[string]interface{})
			if (deps != nil && deps["@loopie-sh/sdk"] != nil) || (devDeps != nil && devDeps["@loopie-sh/sdk"] != nil) {
				occurrences = append(occurrences, "package.json: @loopie-sh/sdk dependency remains")
			}
		}
	}

	// 2. Check tracking files
	checkFiles := []string{
		"src/loopie.init.ts", "src/loopie.init.js",
		"loopie.init.ts", "loopie.init.js",
		"src/components/LoopieTracker.tsx", "components/LoopieTracker.tsx",
		"src/components/LoopieTracker.jsx", "components/LoopieTracker.jsx",
		".agents/skills/loopie/SKILL.md",
		".cursor/rules/loopie.mdc",
		".loopie.json",
		"loopie.env",
	}
	for _, cf := range checkFiles {
		if _, err := os.Stat(filepath.Join(dir, cf)); err == nil {
			occurrences = append(occurrences, cf+" still exists")
		}
	}

	// 3. Check tracking directories
	if _, err := os.Stat(filepath.Join(dir, ".loopie")); err == nil {
		occurrences = append(occurrences, ".loopie directory still exists")
	}

	// 4. Check entry files
	candidateFiles := []string{
		"src/app/layout.tsx", "app/layout.tsx",
		"src/app/layout.jsx", "app/layout.jsx",
		"src/app/layout.js", "app/layout.js",
		"src/pages/_app.tsx", "pages/_app.tsx",
		"src/pages/_app.jsx", "pages/_app.jsx",
		"src/pages/_app.js", "pages/_app.js",
		"src/main.tsx", "src/main.ts",
		"src/main.jsx", "src/main.js",
		"src/index.tsx", "src/index.ts",
		"src/index.jsx", "src/index.js",
		"src/App.vue", "src/App.tsx", "src/App.jsx",
		"index.html", "public/index.html", "src/index.html",
	}
	for _, cf := range candidateFiles {
		p := filepath.Join(dir, cf)
		if data, err := os.ReadFile(p); err == nil {
			content := string(data)
			if strings.Contains(content, "loopie.init") || strings.Contains(content, "LoopieTracker") || strings.Contains(content, "@loopie-sh/sdk") || strings.Contains(content, "tracker.global.js") {
				occurrences = append(occurrences, cf+": tracking reference remains")
			}
		}
	}

	return &ResidualCheckResult{
		Clean:                len(occurrences) == 0,
		RemainingOccurrences: occurrences,
	}
}

// ContainsString reports whether the slice contains the value.
func ContainsString(slice []string, val string) bool {
	for _, item := range slice {
		if item == val {
			return true
		}
	}
	return false
}

func existsAny(dir string, relativePaths ...string) bool {
	for _, rp := range relativePaths {
		if _, err := os.Stat(filepath.Join(dir, rp)); err == nil {
			return true
		}
	}
	return false
}
