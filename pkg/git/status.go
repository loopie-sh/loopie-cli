package git

import (
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// StatusResult encapsulates git repository status for safety checks.
type StatusResult struct {
	IsGitRepo        bool     `json:"is_git_repo"`
	IsClean          bool     `json:"is_clean"`
	State            string   `json:"state,omitempty"`
	UncommittedFiles []string `json:"uncommitted_files,omitempty"`
	EOLOnlyPaths     []string `json:"eol_only_paths,omitempty"`
	RealChangePaths  []string `json:"real_change_paths,omitempty"`
	UntrackedPaths   []string `json:"untracked_paths,omitempty"`
}

// CheckGitClean checks if the workspace directory has any uncommitted or untracked changes
// using `git status --porcelain`. Pure CRLF/LF line-ending differences without untracked
// files or content changes are classified as clean_with_eol_normalization (K-10).
// If dir is not a git repo or git is missing, it degrades gracefully.
func CheckGitClean(dir string) (*StatusResult, error) {
	if dir == "" {
		dir = "."
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		absDir = dir
	}

	out, err := runGitCommand(absDir, "status", "--porcelain")
	if err != nil {
		// Not a git repository or git binary not available: degrade gracefully.
		return &StatusResult{
			IsGitRepo: false,
			IsClean:   true,
			State:     "not_git_repo",
		}, nil
	}

	raw := strings.TrimRight(out, "\r\n")
	if strings.TrimSpace(raw) == "" {
		return &StatusResult{
			IsGitRepo: true,
			IsClean:   true,
			State:     "clean",
		}, nil
	}

	var allEntries []string
	var untrackedPaths []string
	trackedSet := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		allEntries = append(allEntries, strings.TrimSpace(line))
		path := parsePorcelainPath(line)
		if strings.HasPrefix(line, "??") {
			untrackedPaths = append(untrackedPaths, path)
			continue
		}
		if path != "" {
			trackedSet[path] = true
		}
	}

	if len(untrackedPaths) > 0 {
		sort.Strings(untrackedPaths)
		return &StatusResult{
			IsGitRepo:        true,
			IsClean:          false,
			State:            "dirty",
			UncommittedFiles: allEntries,
			UntrackedPaths:   untrackedPaths,
		}, nil
	}

	trackedPaths := sortedMapKeys(trackedSet)

	// If HEAD does not exist yet (initial uncommitted repo), staged changes are real changes.
	if _, headErr := runGitCommand(absDir, "rev-parse", "--verify", "HEAD"); headErr != nil {
		return &StatusResult{
			IsGitRepo:        true,
			IsClean:          false,
			State:            "dirty",
			UncommittedFiles: allEntries,
			RealChangePaths:  trackedPaths,
		}, nil
	}

	diffOut, diffErr := runGitCommand(absDir, "diff", "--ignore-cr-at-eol", "--name-only", "HEAD")
	if diffErr != nil {
		return &StatusResult{
			IsGitRepo:        true,
			IsClean:          false,
			State:            "dirty",
			UncommittedFiles: allEntries,
			RealChangePaths:  trackedPaths,
		}, nil
	}

	realSet := map[string]bool{}
	for _, line := range strings.Split(strings.TrimRight(diffOut, "\r\n"), "\n") {
		p := strings.TrimSpace(line)
		if p != "" {
			realSet[filepath.ToSlash(p)] = true
		}
	}
	if len(realSet) > 0 {
		return &StatusResult{
			IsGitRepo:        true,
			IsClean:          false,
			State:            "dirty",
			UncommittedFiles: allEntries,
			RealChangePaths:  sortedMapKeys(realSet),
		}, nil
	}

	return &StatusResult{
		IsGitRepo:    true,
		IsClean:      true,
		State:        "clean_with_eol_normalization",
		EOLOnlyPaths: trackedPaths,
	}, nil
}

func runGitCommand(absDir string, args ...string) (string, error) {
	baseArgs := []string{"-C", absDir, "-c", "safe.directory=" + absDir, "-c", "core.quotePath=false"}
	cmd := exec.Command("git", append(baseArgs, args...)...)
	out, err := cmd.Output()
	return string(out), err
}

func parsePorcelainPath(line string) string {
	path := strings.TrimSpace(line)
	if len(line) > 3 {
		path = strings.TrimSpace(line[3:])
	}
	if idx := strings.LastIndex(path, " -> "); idx >= 0 {
		path = strings.TrimSpace(path[idx+4:])
	}
	return filepath.ToSlash(strings.Trim(path, `"`))
}

func sortedMapKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
