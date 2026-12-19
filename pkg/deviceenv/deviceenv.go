package deviceenv

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/loopie/cli/pkg/injector"
)

const DEVICE_ENV_FILE = "loopie.env"

func EnsureGitIgnore(dir string) {
	injector.EnsureGitignore(dir)
}

func SaveDeviceEnv(content string, dirs ...string) string {
	if content == "" {
		return ""
	}
	dir := "."
	if len(dirs) > 0 && dirs[0] != "" {
		dir = dirs[0]
	}
	filePath := filepath.Join(dir, DEVICE_ENV_FILE)
	_ = os.WriteFile(filePath, []byte(content), 0600)
	EnsureGitIgnore(dir)
	return filePath
}

func GetDeviceEnv(dirs ...string) map[string]string {
	dir := "."
	if len(dirs) > 0 && dirs[0] != "" {
		dir = dirs[0]
	}
	filePath := filepath.Join(dir, DEVICE_ENV_FILE)
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil
	}
	res := make(map[string]string)
	lines := strings.Split(string(data), "\n")
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) == 2 {
			res[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
		}
	}
	if len(res) > 0 {
		return res
	}
	return nil
}
