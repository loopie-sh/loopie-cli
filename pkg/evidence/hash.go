package evidence

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	nonAlphanumericRe = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)
)

// Slugify converts an arbitrary string into a safe, normalized identifier slug
func Slugify(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "\\", "_")
	s = nonAlphanumericRe.ReplaceAllString(s, "_")
	s = strings.Trim(s, "_")
	if s == "" {
		return "root"
	}
	return s
}

// ComputeEvidenceID generates an idempotent, globally stable Evidence ID
// Format: evi:<type>:<route_slug>:<rel_file>:<line_start>:<name_slug>
func ComputeEvidenceID(eviType, routePath, relFile string, lineStart int, nameSlug string) string {
	cleanType := strings.ToLower(strings.TrimSpace(eviType))
	if cleanType == "" {
		cleanType = "item"
	}

	cleanRoute := Slugify(routePath)
	if cleanRoute == "" {
		cleanRoute = "root"
	}

	cleanFile := strings.ToLower(filepath.ToSlash(filepath.Clean(relFile)))
	cleanFile = strings.TrimPrefix(cleanFile, "./")
	cleanFile = strings.TrimPrefix(cleanFile, "/")
	if cleanFile == "" || cleanFile == "." {
		cleanFile = "unknown"
	}

	if lineStart < 1 {
		lineStart = 1
	}

	cleanSlug := Slugify(nameSlug)
	if cleanSlug == "" {
		cleanSlug = "elem"
	}

	return fmt.Sprintf("evi:%s:%s:%s:%d:%s", cleanType, cleanRoute, cleanFile, lineStart, cleanSlug)
}

// ComputeContentHash computes SHA-256 hex digest for given content segments
func ComputeContentHash(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0}) // NULL byte delimiter to prevent collision
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ComputeFingerprint computes a 16-character hexadecimal fingerprint for source location and tag
func ComputeFingerprint(sourceLoc, enclosingTag string) string {
	fullHash := ComputeContentHash(sourceLoc, enclosingTag)
	if len(fullHash) >= 16 {
		return fullHash[:16]
	}
	return fullHash
}
