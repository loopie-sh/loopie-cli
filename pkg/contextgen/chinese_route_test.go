package contextgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestUnicodeDirectoryRouteProducesValidUTF8Artifacts(t *testing.T) {
	srcDir := t.TempDir()
	outDir := filepath.Join(srcDir, ".loopie", "contexts")

	pageDir := filepath.Join(srcDir, "src", "app", "données", "aperçu")
	if err := os.MkdirAll(pageDir, 0755); err != nil {
		t.Fatal(err)
	}
	pageJSX := `import React from 'react';
export default function OrderDetailPage() {
  return (
    <main>
      <h1>Détail des données</h1>
      <button onClick={() => console.log('buy')}>Buy now</button>
      <button onClick={() => console.log('retry')}>Try Again</button>
    </main>
  );
}
`
	if err := os.WriteFile(filepath.Join(pageDir, "page.jsx"), []byte(pageJSX), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "package.json"), []byte(`{"name":"fr-route-app","dependencies":{"next":"14.0.0","react":"18.0.0"}}`), 0644); err != nil {
		t.Fatal(err)
	}

	prefix := GenerateRoutePrefix("/données/aperçu")
	if !utf8.ValidString(prefix) || strings.ContainsRune(prefix, utf8.RuneError) || prefix == "" {
		t.Fatalf("GenerateRoutePrefix returned invalid prefix %q", prefix)
	}

	res, err := GenerateProjectContextWithOutputDir(srcDir, outDir, "app_fr_route", "FRRouteApp", "Next.js", "fr-FR")
	if err != nil {
		t.Fatalf("GenerateProjectContextWithOutputDir failed: %v", err)
	}

	paths := []string{res.FilePath, res.JsonPath, res.EventPath, res.EvidencePath}
	for _, p := range paths {
		if p == "" {
			t.Fatalf("expected non-empty artifact path in %+v", res)
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("failed to read artifact %s: %v", p, err)
		}
		if !utf8.Valid(raw) {
			t.Fatalf("artifact %s contains invalid UTF-8 bytes", p)
		}
		if strings.ContainsRune(string(raw), utf8.RuneError) {
			t.Fatalf("artifact %s contains Unicode replacement character U+FFFD", p)
		}
	}
}
