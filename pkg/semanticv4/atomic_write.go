package semanticv4

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/loopie/cli/pkg/evidence"
)

// AtomicWriteBytes writes data to path via a same-directory temporary file and atomic rename.
// If guard is non-nil, CheckWrite is enforced before any filesystem mutation occurs.
func AtomicWriteBytes(guard *PathGuard, path string, data []byte, note string) error {
	if guard != nil {
		if err := guard.CheckWrite(path, note); err != nil {
			return err
		}
	}
	return evidence.AtomicWriteFile(path, data, ".loopie-tmp-*")
}

// AtomicWriteJSON encodes v as UTF-8 JSON without HTML escaping and writes it atomically.
// If guard is non-nil, CheckWrite is enforced before any filesystem mutation occurs.
func AtomicWriteJSON(guard *PathGuard, path string, v any, note string) error {
	if guard != nil {
		if err := guard.CheckWrite(path, note); err != nil {
			return err
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("atomic write encode json for %q: %w", path, err)
	}
	return AtomicWriteBytes(guard, path, buf.Bytes(), note)
}
