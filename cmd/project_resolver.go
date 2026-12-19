package cmd

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/loopie/cli/pkg/config"
)

// resolveProjectDirectory resolves the most relevant Loopie project directory.
// It handles:
// 1. Current directory contains .loopie.json -> return startDir
// 2. Child discovery: Workspace root contains subproject(s) with .loopie.json -> return the active subproject
// 3. Parent traversal: Inside a subfolder (e.g. src/components) -> traverse up to find .loopie.json
// 4. Pre-init discovery: If no .loopie.json exists anywhere, discover candidate frontend directory (package.json / index.html)
func resolveProjectDirectory(startDir string) string {
	if startDir == "" {
		startDir = "."
	}
	absStart, err := filepath.Abs(startDir)
	if err == nil {
		startDir = absStart
	}

	// 1. If startDir already contains .loopie.json, it is directly the project root
	if _, err := os.Stat(filepath.Join(startDir, config.LOCAL_CONFIG_FILE)); err == nil {
		return startDir
	}

	// 2. Traverse upwards up to 5 levels to see if we are inside a subfolder of an existing Loopie project
	curr := startDir
	for i := 0; i < 5; i++ {
		parent := filepath.Dir(curr)
		if parent == curr || parent == "" {
			break
		}
		if _, err := os.Stat(filepath.Join(parent, config.LOCAL_CONFIG_FILE)); err == nil {
			return parent
		}
		curr = parent
	}

	// 3. Downward discovery: check immediate subdirectories and common monorepo grouping folders
	ignoredDirs := map[string]bool{
		"node_modules": true, "dist": true, "build": true, "vendor": true,
		".git": true, ".svn": true, ".hg": true, ".loopie": true,
		".next": true, ".nuxt": true, ".output": true, "target": true,
		"coverage": true, ".cache": true,
	}

	var loopieDirs []string
	var candidateDirs []string

	scanDir := func(d string) {
		entries, err := os.ReadDir(d)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || ignoredDirs[name] {
				continue
			}
			subPath := filepath.Join(d, name)
			if _, err := os.Stat(filepath.Join(subPath, config.LOCAL_CONFIG_FILE)); err == nil {
				loopieDirs = append(loopieDirs, subPath)
			} else if _, err := os.Stat(filepath.Join(subPath, "package.json")); err == nil {
				candidateDirs = append(candidateDirs, subPath)
			} else if _, err := os.Stat(filepath.Join(subPath, "index.html")); err == nil {
				candidateDirs = append(candidateDirs, subPath)
			}
		}
	}

	// 3.1 Scan immediate subdirectories
	scanDir(startDir)

	// 3.2 If no .loopie.json found in immediate subdirectories, check common monorepo grouping folders
	if len(loopieDirs) == 0 {
		groupDirs := []string{"apps", "packages", "projects", "services", "frontend", "clients"}
		for _, gd := range groupDirs {
			gPath := filepath.Join(startDir, gd)
			if fi, err := os.Stat(gPath); err == nil && fi.IsDir() {
				scanDir(gPath)
			}
		}
	}

	// 3.3 Prioritize subdirectories that already have .loopie.json
	if len(loopieDirs) > 0 {
		if len(loopieDirs) == 1 {
			return loopieDirs[0]
		}
		// Multiple initialized subprojects: pick the one with the most recent .loopie.json ModTime
		bestDir := loopieDirs[0]
		var bestModTime time.Time
		for _, d := range loopieDirs {
			if fi, err := os.Stat(filepath.Join(d, config.LOCAL_CONFIG_FILE)); err == nil {
				if fi.ModTime().After(bestModTime) {
					bestModTime = fi.ModTime()
					bestDir = d
				}
			}
		}
		return bestDir
	}

	// 3.4 If startDir itself doesn't have package.json or index.html, check candidate frontend subdirectories
	startHasPkg := false
	if _, err := os.Stat(filepath.Join(startDir, "package.json")); err == nil {
		startHasPkg = true
	}
	if !startHasPkg && len(candidateDirs) > 0 {
		preferredNames := []string{"frontend", "web", "client", "app", "ui", "pages", "website"}
		for _, pref := range preferredNames {
			for _, cand := range candidateDirs {
				if strings.EqualFold(filepath.Base(cand), pref) {
					return cand
				}
			}
		}
		return candidateDirs[0]
	}

	return startDir
}

// resolveActiveManualPort returns the running manual server's port from manual.state.json if available, otherwise 14188.
func resolveActiveManualPort() int {
	port := manualPort
	if port <= 0 {
		port = 14188
	}
	if port == 14188 {
		if st, err := readManualState(); err == nil && st.Port > 0 {
			port = st.Port
		}
	}
	return port
}

func localManualBaseURL() string {
	return fmt.Sprintf("http://127.0.0.1:%d", resolveActiveManualPort())
}

// notifyManualServer synchronously notifies the running manual server (if listening) of active directory changes.
func notifyManualServer(dir string) {
	if dir == "" {
		return
	}
	port := resolveActiveManualPort()
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 80*time.Millisecond)
	if err != nil {
		return
	}
	_ = conn.Close()
	resolved := resolveProjectDirectory(dir)
	postActiveProjectDir(port, resolved)
}
