package semanticv4

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// ExitCodeWriteGate is the CLI exit code for write-gate / path-sandbox violations.
const ExitCodeWriteGate = 13

// PathGuardEnvKey is the environment variable name used to pass PathGuard roots to child processes.
const PathGuardEnvKey = "SEMANTIC_PATH_GUARD"

// PathSandboxError is returned when a write target violates the configured PathGuard sandbox.
// Callers should map this error to ExitCodeWriteGate (13) and fail closed.
type PathSandboxError struct {
	Path     string
	Note     string
	Reason   string
	ExitCode int
}

func (e *PathSandboxError) Error() string {
	if e == nil {
		return ""
	}
	if e.Note != "" {
		return fmt.Sprintf("path sandbox violation [%s] (%s): %s", e.Note, e.Path, e.Reason)
	}
	return fmt.Sprintf("path sandbox violation (%s): %s", e.Path, e.Reason)
}

// PathGuard enforces a process-level write sandbox with readonly-first precedence
// and explicit writable/temp allowlists.
type PathGuard struct {
	Readonly []string `json:"readonly"`
	Writable []string `json:"writable"`
	Temp     []string `json:"temp"`
	Label    string   `json:"label,omitempty"`

	cacheMu sync.RWMutex
	cache   map[string]cachedGuardPath
}

type cachedGuardPath struct {
	norm string
	err  error
}

// NewPathGuard constructs a PathGuard with cleaned root lists.
func NewPathGuard(readonly, writable, temp []string, label string) *PathGuard {
	return &PathGuard{
		Readonly: append([]string(nil), readonly...),
		Writable: append([]string(nil), writable...),
		Temp:     append([]string(nil), temp...),
		Label:    label,
	}
}

// normalizeCached resolves p through the per-guard concurrency-safe cache so repeated
// checks on the same target/root avoid duplicate Lstat and EvalSymlinks work.
func (g *PathGuard) normalizeCached(p string) (string, error) {
	if g == nil {
		return normalizeGuardPath(p)
	}
	g.cacheMu.RLock()
	if g.cache != nil {
		if ent, ok := g.cache[p]; ok {
			g.cacheMu.RUnlock()
			return ent.norm, ent.err
		}
	}
	g.cacheMu.RUnlock()

	norm, err := normalizeGuardPath(p)

	g.cacheMu.Lock()
	if g.cache == nil {
		g.cache = make(map[string]cachedGuardPath)
	}
	if ent, ok := g.cache[p]; ok {
		g.cacheMu.Unlock()
		return ent.norm, ent.err
	}
	g.cache[p] = cachedGuardPath{norm: norm, err: err}
	g.cacheMu.Unlock()
	return norm, err
}

// normalizeGuardPath resolves p to an absolute, symlink-resolved, slash-unified path.
// For paths whose leaf (or several trailing segments) does not exist yet, it resolves
// symlinks on the deepest existing ancestor and re-attaches the remaining segments.
func normalizeGuardPath(p string) (string, error) {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return "", fmt.Errorf("empty path")
	}
	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("resolve abs path %q: %w", p, err)
	}
	resolved, err := evalSymlinksWithMissingTail(absPath)
	if err != nil {
		return "", fmt.Errorf("resolve symlinks for %q: %w", p, err)
	}
	slash := filepath.ToSlash(filepath.Clean(resolved))
	if runtime.GOOS == "windows" {
		slash = strings.ToLower(slash)
	}
	slash = trimTrailingSlashKeepRoot(slash)
	return slash, nil
}

// maxSymlinkEvalDepth caps recursive dangling symlink resolution to prevent stack overflow on cyclic links.
const maxSymlinkEvalDepth = 40

// evalSymlinksWithMissingTail resolves symlinks on the deepest existing ancestor of absPath,
// then joins any non-existent trailing path segments cleanly.
func evalSymlinksWithMissingTail(absPath string) (string, error) {
	return evalSymlinksWithMissingTailDepth(absPath, 0)
}

func evalSymlinksWithMissingTailDepth(absPath string, depth int) (string, error) {
	if depth > maxSymlinkEvalDepth {
		return "", fmt.Errorf("too many levels of symbolic links (exceeded %d) resolving %q", maxSymlinkEvalDepth, absPath)
	}
	cur := filepath.Clean(absPath)
	var tail []string
	for {
		if _, err := os.Lstat(cur); err == nil {
			realBase, err := filepath.EvalSymlinks(cur)
			if err != nil {
				// If EvalSymlinks fails on an existing symlink whose target does not exist
				// (dangling symlink), read the link target and resolve it so readonly targets
				// cannot be smuggled via dangling symlinks.
				if target, lerr := os.Readlink(cur); lerr == nil {
					if !filepath.IsAbs(target) {
						target = filepath.Join(filepath.Dir(cur), target)
					}
					for i := len(tail) - 1; i >= 0; i-- {
						target = filepath.Join(target, tail[i])
					}
					return evalSymlinksWithMissingTailDepth(filepath.Clean(target), depth+1)
				}
				return "", err
			}
			for i := len(tail) - 1; i >= 0; i-- {
				realBase = filepath.Join(realBase, tail[i])
			}
			return filepath.Clean(realBase), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			// Reached filesystem root without finding existing directory.
			for i := len(tail) - 1; i >= 0; i-- {
				cur = filepath.Join(cur, tail[i])
			}
			return filepath.Clean(cur), nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func trimTrailingSlashKeepRoot(p string) string {
	if p == "/" {
		return "/"
	}
	// Preserve Windows drive root like "c:/"
	if len(p) == 3 && p[1] == ':' && p[2] == '/' {
		return p
	}
	for len(p) > 1 && strings.HasSuffix(p, "/") {
		if len(p) == 3 && p[1] == ':' && p[2] == '/' {
			break
		}
		p = strings.TrimSuffix(p, "/")
	}
	return p
}

// isUnder reports whether child equals parent or is strictly inside parent.
// Both child and parent must be normalized via normalizeGuardPath.
// Never uses bare strings.HasPrefix so "c:/temp/ab" cannot match "c:/temp/a".
func isUnder(child, parent string) bool {
	if child == parent {
		return true
	}
	if strings.HasSuffix(parent, "/") {
		return strings.HasPrefix(child, parent)
	}
	return strings.HasPrefix(child, parent+"/")
}

// ResolveUnderRoot resolves target relative to root, cleans traversal segments,
// resolves symlinks on existing path components, and performs a case-normalized
// containment check. It returns the normalized resolved path and true only when
// target is contained inside root.
func ResolveUnderRoot(root, target string) (string, bool) {
	root = strings.TrimSpace(root)
	target = strings.TrimSpace(target)
	if root == "" || target == "" {
		return "", false
	}
	normRoot, err := normalizeGuardPath(root)
	if err != nil {
		return "", false
	}
	normalizedTarget := strings.ReplaceAll(target, `\`, "/")
	var candidate string
	if isAbsPathLike(normalizedTarget) {
		candidate = filepath.FromSlash(normalizedTarget)
	} else {
		candidate = filepath.Join(filepath.FromSlash(normRoot), filepath.FromSlash(normalizedTarget))
	}
	normTarget, err := normalizeGuardPath(candidate)
	if err != nil {
		return "", false
	}
	if !isUnder(normTarget, normRoot) {
		return "", false
	}
	return normTarget, true
}

func isAbsPathLike(p string) bool {
	if filepath.IsAbs(p) {
		return true
	}
	if len(p) >= 2 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' {
		return true
	}
	return strings.HasPrefix(p, "//")
}

// ReadonlyHit checks if p falls inside any configured readonly root.
func (g *PathGuard) ReadonlyHit(p string) (string, bool, error) {
	if g == nil {
		return "", false, nil
	}
	normTarget, err := g.normalizeCached(p)
	if err != nil {
		return "", false, err
	}
	for _, root := range g.Readonly {
		if strings.TrimSpace(root) == "" {
			continue
		}
		normRoot, err := g.normalizeCached(root)
		if err != nil {
			return "", false, err
		}
		if isUnder(normTarget, normRoot) {
			return normRoot, true, nil
		}
	}
	return "", false, nil
}

// AssertNotReadonly ensures p does not fall under any readonly root.
// When g is nil, this is a no-op.
func (g *PathGuard) AssertNotReadonly(p string, note string) error {
	if g == nil {
		return nil
	}
	hit, found, err := g.ReadonlyHit(p)
	if err != nil {
		return &PathSandboxError{
			Path:     p,
			Note:     note,
			Reason:   err.Error(),
			ExitCode: ExitCodeWriteGate,
		}
	}
	if found {
		return &PathSandboxError{
			Path:     p,
			Note:     note,
			Reason:   fmt.Sprintf("target resolves under readonly root %q", hit),
			ExitCode: ExitCodeWriteGate,
		}
	}
	return nil
}

// CheckWrite enforces readonly-first precedence, then verifies that p falls under
// at least one configured writable or temp root. When g is nil, this is a no-op.
func (g *PathGuard) CheckWrite(p string, note string) error {
	if g == nil {
		return nil
	}
	if err := g.AssertNotReadonly(p, note); err != nil {
		return err
	}
	normTarget, err := g.normalizeCached(p)
	if err != nil {
		return &PathSandboxError{
			Path:     p,
			Note:     note,
			Reason:   err.Error(),
			ExitCode: ExitCodeWriteGate,
		}
	}

	allowed := make([]string, 0, len(g.Writable)+len(g.Temp))
	for _, root := range append(append([]string(nil), g.Writable...), g.Temp...) {
		if strings.TrimSpace(root) == "" {
			continue
		}
		normRoot, err := g.normalizeCached(root)
		if err != nil {
			return &PathSandboxError{
				Path:     p,
				Note:     note,
				Reason:   fmt.Sprintf("invalid allowed root %q: %v", root, err),
				ExitCode: ExitCodeWriteGate,
			}
		}
		allowed = append(allowed, normRoot)
		if isUnder(normTarget, normRoot) {
			return nil
		}
	}

	return &PathSandboxError{
		Path:     p,
		Note:     note,
		Reason:   fmt.Sprintf("target %q is outside allowed writable/temp roots %v", normTarget, allowed),
		ExitCode: ExitCodeWriteGate,
	}
}

// CheckIsolatedRoot verifies that an isolated copy root is writable (when guard is configured)
// and physically disjoint from the source root (neither inside the other).
func (g *PathGuard) CheckIsolatedRoot(isolated, source string) error {
	if g != nil {
		if err := g.CheckWrite(isolated, "isolated_root"); err != nil {
			return err
		}
	}
	normIso, err := g.normalizeCached(isolated)
	if err != nil {
		return &PathSandboxError{
			Path:     isolated,
			Note:     "isolated_root",
			Reason:   err.Error(),
			ExitCode: ExitCodeWriteGate,
		}
	}
	normSrc, err := g.normalizeCached(source)
	if err != nil {
		return &PathSandboxError{
			Path:     source,
			Note:     "isolated_root",
			Reason:   err.Error(),
			ExitCode: ExitCodeWriteGate,
		}
	}
	if isUnder(normIso, normSrc) || isUnder(normSrc, normIso) {
		return &PathSandboxError{
			Path:     isolated,
			Note:     "isolated_root",
			Reason:   fmt.Sprintf("isolated root %q overlaps with source root %q", normIso, normSrc),
			ExitCode: ExitCodeWriteGate,
		}
	}
	return nil
}

// ExportEnv serializes the PathGuard into JSON suitable for SEMANTIC_PATH_GUARD.
func (g *PathGuard) ExportEnv() (string, error) {
	if g == nil {
		return "", nil
	}
	data, err := json.Marshal(g)
	if err != nil {
		return "", fmt.Errorf("marshal path guard: %w", err)
	}
	return string(data), nil
}

// ParsePathGuardEnv parses a JSON string produced by ExportEnv.
// Returns nil if raw is empty or cannot be parsed.
func ParsePathGuardEnv(raw string) *PathGuard {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var g PathGuard
	if err := json.Unmarshal([]byte(trimmed), &g); err != nil {
		return nil
	}
	return &g
}

// FromEnv reads and parses SEMANTIC_PATH_GUARD from the current process environment.
// Returns nil if unset or malformed.
func PathGuardFromEnv() *PathGuard {
	return ParsePathGuardEnv(os.Getenv(PathGuardEnvKey))
}
