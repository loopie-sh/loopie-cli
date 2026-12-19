package scanner

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDetectProjectPagesMonorepoNo50PageLimit(t *testing.T) {
	// E3 verification: Monorepo scanning must not be capped at 50 pages.
	tmpDir := t.TempDir()
	pkgDir := filepath.Join(tmpDir, "packages", "app", "src", "pages")
	if err := os.MkdirAll(pkgDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Create 60 distinct page files
	totalCreated := 60
	for i := 1; i <= totalCreated; i++ {
		fileName := fmt.Sprintf("page_%02d.tsx", i)
		filePath := filepath.Join(pkgDir, fileName)
		content := fmt.Sprintf("export default function Page%02d() { return <div>Page %02d</div> }", i, i)
		if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	pages := DetectProjectPages(tmpDir)
	if len(pages) < totalCreated {
		t.Fatalf("expected at least %d pages (no 50-page hard limit), got %d", totalCreated, len(pages))
	}
}

func TestDetectProjectPagesNextAppRouter(t *testing.T) {
	tmpDir := t.TempDir()
	appDir := filepath.Join(tmpDir, "src", "app")
	_ = os.MkdirAll(filepath.Join(appDir, "cart"), 0755)
	_ = os.MkdirAll(filepath.Join(appDir, "products", "[id]"), 0755)

	_ = os.WriteFile(filepath.Join(appDir, "page.tsx"), []byte("export default function Home() {}"), 0644)
	_ = os.WriteFile(filepath.Join(appDir, "cart", "page.tsx"), []byte("export default function Cart() {}"), 0644)
	_ = os.WriteFile(filepath.Join(appDir, "products", "[id]", "page.tsx"), []byte("export default function Product() {}"), 0644)

	pages := DetectProjectPages(tmpDir)
	if len(pages) != 3 {
		t.Fatalf("expected 3 Next.js app pages, got %d", len(pages))
	}
}

func TestDetectProjectPagesExcludesNoiseFilesAndDiscoversSPARoutes(t *testing.T) {
	// 1. Exclude *.test.*, pages/api/*, layout.tsx, route.ts, *.d.ts, *.min.js
	nextDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(nextDir, "pages", "api"), 0755)
	_ = os.MkdirAll(filepath.Join(nextDir, "pages", "dashboard"), 0755)
	_ = os.WriteFile(filepath.Join(nextDir, "pages", "index.tsx"), []byte("export default function Home(){}"), 0644)
	_ = os.WriteFile(filepath.Join(nextDir, "pages", "index.test.tsx"), []byte("test('home', ()=>{})"), 0644)
	_ = os.WriteFile(filepath.Join(nextDir, "pages", "types.d.ts"), []byte("export type X = string"), 0644)
	_ = os.WriteFile(filepath.Join(nextDir, "pages", "vendor.min.js"), []byte("var a=1;"), 0644)
	_ = os.WriteFile(filepath.Join(nextDir, "pages", "api", "health.ts"), []byte("export default function handler(){}"), 0644)
	_ = os.WriteFile(filepath.Join(nextDir, "pages", "dashboard", "layout.tsx"), []byte("export default function Layout(){}"), 0644)
	_ = os.WriteFile(filepath.Join(nextDir, "pages", "dashboard", "route.ts"), []byte("export async function GET(){}"), 0644)
	_ = os.WriteFile(filepath.Join(nextDir, "pages", "dashboard", "overview.tsx"), []byte("export default function Overview(){}"), 0644)

	pages := DetectProjectPages(nextDir)
	seen := map[string]bool{}
	for _, p := range pages {
		seen[p.Path] = true
	}
	if !seen["/"] || !seen["/dashboard/overview"] {
		t.Fatalf("expected / and /dashboard/overview, got %+v", pages)
	}
	for _, forbidden := range []string{"/index.test", "/types.d", "/vendor.min", "/api/health", "/dashboard/layout", "/dashboard/route"} {
		if seen[forbidden] {
			t.Errorf("noise route %q should be excluded, got %+v", forbidden, pages)
		}
	}

	// 2. SPA React Router fallback when no file-based routes exist
	spaDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(spaDir, "src"), 0755)
	_ = os.WriteFile(filepath.Join(spaDir, "src", "App.tsx"), []byte(`
export function App() {
  return (
    <Routes>
      <Route path="/pricing" element={<Pricing />} />
      <Route path="/workspace/:id" element={<Workspace />} />
    </Routes>
  );
}
`), 0644)
	spaPages := DetectProjectPages(spaDir)
	spaSeen := map[string]bool{}
	for _, p := range spaPages {
		spaSeen[p.Path] = true
	}
	if !spaSeen["/pricing"] || !spaSeen["/workspace/:id"] {
		t.Fatalf("expected SPA router routes /pricing and /workspace/:id, got %+v", spaPages)
	}
}
