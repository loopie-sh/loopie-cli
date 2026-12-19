package evidence

import (
	"fmt"
	"os"
	"path/filepath"
)

// AtomicWriteFile writes data to path via a same-directory temporary file, fsync, and atomic rename.
func AtomicWriteFile(path string, data []byte, tempPattern string) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("atomic write abs path %q: %w", path, err)
	}
	dir := filepath.Dir(absPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("atomic write mkdir %q: %w", dir, err)
	}
	if tempPattern == "" {
		tempPattern = ".loopie-tmp-*"
	}
	tmpFile, err := os.CreateTemp(dir, tempPattern)
	if err != nil {
		return fmt.Errorf("atomic write create temp in %q: %w", dir, err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("atomic write temp %q: %w", tmpPath, err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("atomic write sync %q: %w", tmpPath, err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("atomic write close %q: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, absPath); err != nil {
		return fmt.Errorf("atomic write rename %q -> %q: %w", tmpPath, absPath, err)
	}
	cleanup = false
	return nil
}
