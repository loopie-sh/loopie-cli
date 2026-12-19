package injector

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureAndRevertCursorignore(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "cursorignore_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// 1. Initial creation
	EnsureCursorignore(tempDir)
	ignorePath := filepath.Join(tempDir, ".cursorignore")
	data, err := os.ReadFile(ignorePath)
	if err != nil {
		t.Fatalf("expected .cursorignore to be created, err: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, CursorignoreBlockStart) || !strings.Contains(content, CursorignoreBlockEnd) {
		t.Errorf("expected sentinel markers in .cursorignore")
	}
	if !strings.Contains(content, "credentials*") || !strings.Contains(content, ".loopie/") {
		t.Errorf("expected credentials* and .loopie/ in .cursorignore")
	}

	// 2. Idempotency check: ensuring again should not duplicate content
	EnsureCursorignore(tempDir)
	dataSecond, _ := os.ReadFile(ignorePath)
	if strings.Count(string(dataSecond), CursorignoreBlockStart) != 1 {
		t.Errorf("expected single sentinel block after second run, got multiple")
	}

	// 3. Revert
	if !RevertCursorignore(tempDir) {
		t.Errorf("expected RevertCursorignore to return true on active block")
	}
	if _, errStat := os.Stat(ignorePath); !os.IsNotExist(errStat) {
		t.Errorf("expected empty .cursorignore to be removed on revert")
	}
}

func TestEnsureGitignoreWithCursorignore(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "gitignore_cursor_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	// 1. EnsureGitignore should simultaneously harden .gitignore and .cursorignore
	EnsureGitignore(tempDir)

	gitData, errGit := os.ReadFile(filepath.Join(tempDir, ".gitignore"))
	if errGit != nil || !strings.Contains(string(gitData), "credentials*") {
		t.Errorf("expected credentials* in .gitignore")
	}

	cursorData, errCursor := os.ReadFile(filepath.Join(tempDir, ".cursorignore"))
	if errCursor != nil || !strings.Contains(string(cursorData), "credentials*") {
		t.Errorf("expected credentials* in .cursorignore")
	}

	// 2. RevertGitignore should simultaneously revert both
	if !RevertGitignore(tempDir) {
		t.Errorf("expected RevertGitignore to return true")
	}
}

func TestInjectSkillReturnsOnlyWrittenAsset(t *testing.T) {
	for _, tc := range []struct {
		name       string
		blocked    string
		blockedDir bool
	}{
		{name: "success"},
		{name: "agents_directory_blocked", blocked: ".agents"},
		{name: "skill_file_blocked", blocked: ".agents/skills/loopie/SKILL.md", blockedDir: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.blocked != "" {
				blocker := filepath.Join(dir, filepath.FromSlash(tc.blocked))
				if err := os.MkdirAll(filepath.Dir(blocker), 0755); err != nil {
					t.Fatal(err)
				}
				if tc.blockedDir {
					if err := os.Mkdir(blocker, 0755); err != nil {
						t.Fatal(err)
					}
				} else if err := os.WriteFile(blocker, []byte("existing user file"), 0644); err != nil {
					t.Fatal(err)
				}
			}
			asset := InjectSkill(dir)
			if tc.blocked != "" {
				if asset != "" {
					t.Errorf("failed Skill write returned a successful asset path: %q", asset)
				}
				return
			}
			if asset == "" {
				t.Fatal("successful Skill write returned no asset")
			}
			data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(asset)))
			if err != nil || len(data) == 0 {
				t.Fatalf("returned Skill asset is not a nonempty file: %v", err)
			}
		})
	}
}

func TestIsSDKDependencyInstalled(t *testing.T) {
	t.Run("installed_package", func(t *testing.T) {
		dir := t.TempDir()
		packageDir := filepath.Join(dir, "node_modules", "@loopie-sh", "sdk")
		if err := os.MkdirAll(packageDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(packageDir, "package.json"), []byte(`{"name":"@loopie-sh/sdk","version":"1.0.0"}`), 0644); err != nil {
			t.Fatal(err)
		}
		if !IsSDKDependencyInstalled(dir) {
			t.Error("installed SDK dependency was not detected")
		}
	})
	t.Run("empty_pnp_without_sdk", func(t *testing.T) {
		if _, err := exec.LookPath("node"); err != nil {
			t.Skip("Node is required to exercise PnP module resolution")
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".pnp.cjs"), nil, 0644); err != nil {
			t.Fatal(err)
		}
		if IsSDKDependencyInstalled(dir) {
			t.Error("a PnP loader without the SDK was mistaken for an installed dependency")
		}
	})
}

func TestInjectSDKOmitsBareIPAndPlaintextHTTP(t *testing.T) {
	for _, badURL := range []string{"", "http://203.0.113.10", "https://203.0.113.10", "http://localhost:3000", "https://api.loopie.one"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"vite-app","dependencies":{"vite":"^5.0.0"}}`), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "src"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "src", "main.tsx"), []byte("console.log('hi');\n"), 0644); err != nil {
			t.Fatal(err)
		}

		detail := InjectSDKWithOptions(dir, InjectOptions{Framework: "vite", AppID: "app_test_1", Token: "app_test_1", CollectorHost: badURL})
		if detail == nil {
			t.Fatalf("InjectSDKWithOptions returned nil for %q", badURL)
		}
		initData, err := os.ReadFile(filepath.Join(dir, "src", "loopie.init.ts"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(initData), "apiUrl") || strings.Contains(string(initData), "203.0.113.10") {
			t.Fatalf("unexpected apiUrl/IP injected for %q: %s", badURL, string(initData))
		}

		htmlDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(htmlDir, "index.html"), []byte("<html><head></head><body></body></html>"), 0644); err != nil {
			t.Fatal(err)
		}
		InjectSDKWithOptions(htmlDir, InjectOptions{Framework: "html", AppID: "app_test_1", Token: "app_test_1", CollectorHost: badURL})
		htmlData, _ := os.ReadFile(filepath.Join(htmlDir, "index.html"))
		if strings.Contains(string(htmlData), "data-host") || strings.Contains(string(htmlData), "203.0.113.10") {
			t.Fatalf("unexpected data-host/IP injected into HTML for %q: %s", badURL, string(htmlData))
		}
	}

	customDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(customDir, "index.html"), []byte("<html><head></head><body></body></html>"), 0644)
	InjectSDKWithOptions(customDir, InjectOptions{Framework: "html", AppID: "app_test_2", Token: "app_test_2", CollectorHost: "https://collector.example.com/"})
	htmlData, _ := os.ReadFile(filepath.Join(customDir, "index.html"))
	if !strings.Contains(string(htmlData), `data-host="https://collector.example.com"`) {
		t.Fatalf("expected custom HTTPS domain data-host to be injected, got: %s", string(htmlData))
	}
}

func TestInjectSyntaxSafetyVueNextHTML(t *testing.T) {
	// 1. Vue <script setup lang="ts"> must inject INSIDE <script setup lang="ts">, not at top of file
	vueTSDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(vueTSDir, "src"), 0755)
	vueTSSrc := "<template>\n  <div>Hi</div>\n</template>\n\n<script setup lang=\"ts\">\nconst title: string = 'hello';\n</script>\n"
	_ = os.WriteFile(filepath.Join(vueTSDir, "src", "App.vue"), []byte(vueTSSrc), 0644)
	_ = InjectSDKWithOptions(vueTSDir, InjectOptions{Framework: "vue", AppID: "app_vue_ts", Token: "app_vue_ts"})
	gotVueTS, _ := os.ReadFile(filepath.Join(vueTSDir, "src", "App.vue"))
	if strings.HasPrefix(strings.TrimSpace(string(gotVueTS)), "import ") {
		t.Fatalf("Vue SFC import must be inside <script setup lang=\"ts\">, not at top:\n%s", string(gotVueTS))
	}
	if !strings.Contains(string(gotVueTS), "<script setup lang=\"ts\">\nimport './loopie.init';") {
		t.Fatalf("expected import right inside <script setup lang=\"ts\">, got:\n%s", string(gotVueTS))
	}

	// 2. Vue Options API <template> followed by <script>
	vueOptDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(vueOptDir, "src"), 0755)
	vueOptSrc := "<template><main /></template>\n<script>\nexport default { name: 'App' };\n</script>\n"
	_ = os.WriteFile(filepath.Join(vueOptDir, "src", "App.vue"), []byte(vueOptSrc), 0644)
	_ = InjectSDKWithOptions(vueOptDir, InjectOptions{Framework: "vue", AppID: "app_vue_opt", Token: "app_vue_opt"})
	gotVueOpt, _ := os.ReadFile(filepath.Join(vueOptDir, "src", "App.vue"))
	if !strings.Contains(string(gotVueOpt), "<script>\nimport './loopie.init';") {
		t.Fatalf("expected import inside Options API <script>, got:\n%s", string(gotVueOpt))
	}

	// 3. Next.js 'use client' layout + ({ children }) signature must keep 'use client' first and NOT break signature
	nextDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(nextDir, "src", "app"), 0755)
	nextLayout := "'use client';\n\nimport React from 'react';\n\nexport default function RootLayout({ children }: { children: React.ReactNode }) {\n  return (\n    <html>\n      <body>\n        {children}\n      </body>\n    </html>\n  );\n}\n"
	_ = os.WriteFile(filepath.Join(nextDir, "src", "app", "layout.tsx"), []byte(nextLayout), 0644)
	_ = InjectSDKWithOptions(nextDir, InjectOptions{Framework: "nextjs", AppID: "app_next_dir", Token: "app_next_dir"})
	gotNext, _ := os.ReadFile(filepath.Join(nextDir, "src", "app", "layout.tsx"))
	gotNextStr := string(gotNext)
	if !strings.HasPrefix(gotNextStr, "'use client';") {
		t.Fatalf("expected 'use client' directive to stay line 1, got:\n%s", gotNextStr)
	}
	if strings.Contains(gotNextStr, "RootLayout({ children }: { children: React.ReactNode }) {\n  <LoopieTracker />") {
		t.Fatalf("invalid injection inside function signature:\n%s", gotNextStr)
	}
	if !strings.Contains(gotNextStr, "<LoopieTracker />\n      </body>") {
		t.Fatalf("expected <LoopieTracker /> before </body>, got:\n%s", gotNextStr)
	}

	// 4. HTML pinned CDN + SRI + data-token + exact InjectedLine substring match
	htmlDir := t.TempDir()
	htmlSrc := "<!doctype html>\n<html>\n  <head>\n    <title>Test</title>\n  </head>\n  <body></body>\n</html>\n"
	_ = os.WriteFile(filepath.Join(htmlDir, "index.html"), []byte(htmlSrc), 0644)
	htmlDetail := InjectSDKWithOptions(htmlDir, InjectOptions{Framework: "html", AppID: "app_html_sri", Token: "app_html_sri"})
	gotHTML, _ := os.ReadFile(filepath.Join(htmlDir, "index.html"))
	if !strings.Contains(string(gotHTML), htmlDetail.InjectedLine) {
		t.Fatalf("InjectedLine must match exact bytes in index.html:\nLine: %q\nHTML:\n%s", htmlDetail.InjectedLine, string(gotHTML))
	}
	if !strings.Contains(string(gotHTML), "integrity=\"sha384-") || !strings.Contains(string(gotHTML), "data-token=\"app_html_sri\"") {
		t.Fatalf("expected SRI integrity and data-token in HTML script tag:\n%s", string(gotHTML))
	}
}

func TestInjectSDKAlignmentTokenHostAndNoLegacyAttributes(t *testing.T) {
	const (
		appID         = "app_proj_internal_01"
		collectorHost = "https://collector.example.com/"
	)
	signedToken := "app_" + "testPlaceholderPayload0001" + "." + "testPlaceholderSig000001"

	t.Run("html_uses_signed_token_and_host_without_data_app_id", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>\n<html><head></head><body></body></html>\n"), 0644)

		detail := InjectSDKWithOptions(dir, InjectOptions{
			Framework:     "html",
			AppID:         appID,
			Token:         signedToken,
			CollectorHost: collectorHost,
		})
		if detail == nil || detail.InjectedFile != "index.html" {
			t.Fatalf("unexpected inject detail: %+v", detail)
		}
		gotBytes, _ := os.ReadFile(filepath.Join(dir, "index.html"))
		got := string(gotBytes)
		if !strings.Contains(got, `data-token="`+signedToken+`"`) {
			t.Fatalf("expected signed data-token in HTML, got:\n%s", got)
		}
		if !strings.Contains(got, `data-host="https://collector.example.com"`) {
			t.Fatalf("expected normalized data-host in HTML, got:\n%s", got)
		}
		if !strings.Contains(got, `data-event-contract-url="/.loopie/contexts/`+appID+`.events.json"`) {
			t.Fatalf("expected event contract URL using appID in HTML, got:\n%s", got)
		}
		if strings.Contains(got, "data-app-id") || strings.Contains(got, "appId") {
			t.Fatalf("legacy data-app-id/appId must not appear in HTML:\n%s", got)
		}
		if !strings.Contains(got, sdkPinnedCDNURL) || !strings.Contains(got, sdkPinnedSRI) {
			t.Fatalf("default public CDN URL and SRI must match pinned @loopie-sh/sdk@2.1.0:\n%s", got)
		}
		if !strings.Contains(got, "@loopie-sh/sdk@2.1.0/dist/tracker.global.js") || strings.Contains(got, "1.1.0") {
			t.Fatalf("expected @loopie-sh/sdk@2.1.0 and zero 1.1.0 remnant in HTML:\n%s", got)
		}
		if DefaultSDKVersionSpec != "^2.1.0" {
			t.Fatalf("expected DefaultSDKVersionSpec ^2.1.0, got %s", DefaultSDKVersionSpec)
		}
	})

	t.Run("nextjs_uses_token_and_host_without_appId_or_apiUrl", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, "src", "app"), 0755)
		_ = os.WriteFile(filepath.Join(dir, "src", "app", "layout.tsx"), []byte("export default function RootLayout({ children }: { children: React.ReactNode }) {\n  return <html><body>{children}</body></html>;\n}\n"), 0644)

		detail := InjectSDKWithOptions(dir, InjectOptions{
			Framework:     "nextjs-app",
			AppID:         appID,
			Token:         signedToken,
			CollectorHost: collectorHost,
		})
		if detail == nil || len(detail.CreatedFiles) == 0 {
			t.Fatalf("unexpected inject detail: %+v", detail)
		}
		compBytes, err := os.ReadFile(filepath.Join(dir, "src", "components", "LoopieTracker.tsx"))
		if err != nil {
			t.Fatalf("failed reading LoopieTracker.tsx: %v", err)
		}
		comp := string(compBytes)
		if !strings.Contains(comp, "initLoopie({ token: '"+signedToken+"', host: 'https://collector.example.com' });") {
			t.Fatalf("expected aligned Next.js initLoopie signature, got:\n%s", comp)
		}
		if strings.Contains(comp, "appId") || strings.Contains(comp, "apiUrl") || strings.Contains(comp, "data-app-id") {
			t.Fatalf("legacy appId/apiUrl/data-app-id must not appear in Next.js template:\n%s", comp)
		}
	})

	t.Run("react_esm_and_cjs_entries_use_token_and_host", func(t *testing.T) {
		// ESM (Vite / React TS)
		esmDir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(esmDir, "src"), 0755)
		_ = os.WriteFile(filepath.Join(esmDir, "src", "main.tsx"), []byte("import React from 'react';\n"), 0644)
		_ = InjectSDKWithOptions(esmDir, InjectOptions{
			Framework:     "vite",
			AppID:         appID,
			Token:         signedToken,
			CollectorHost: collectorHost,
		})
		esmInitBytes, err := os.ReadFile(filepath.Join(esmDir, "src", "loopie.init.ts"))
		if err != nil {
			t.Fatalf("failed reading ESM loopie.init.ts: %v", err)
		}
		esmInit := string(esmInitBytes)
		if !strings.Contains(esmInit, "import { initLoopie } from '@loopie-sh/sdk';") ||
			!strings.Contains(esmInit, "token: '"+signedToken+"'") ||
			!strings.Contains(esmInit, "host: 'https://collector.example.com'") {
			t.Fatalf("unexpected ESM init template:\n%s", esmInit)
		}
		if strings.Contains(esmInit, "appId") || strings.Contains(esmInit, "apiUrl") {
			t.Fatalf("legacy appId/apiUrl must not appear in ESM init:\n%s", esmInit)
		}

		// CJS entry
		cjsDir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(cjsDir, "src"), 0755)
		_ = os.WriteFile(filepath.Join(cjsDir, "src", "index.js"), []byte("const boot = require('./boot');\nboot();\n"), 0644)
		cjsDetail := InjectSDKWithOptions(cjsDir, InjectOptions{
			Framework:     "cra",
			AppID:         appID,
			Token:         signedToken,
			CollectorHost: collectorHost,
		})
		cjsInitBytes, err := os.ReadFile(filepath.Join(cjsDir, "src", "loopie.init.js"))
		if err != nil {
			t.Fatalf("failed reading CJS loopie.init.js: %v", err)
		}
		cjsInit := string(cjsInitBytes)
		if !strings.Contains(cjsInit, "const { initLoopie } = require('@loopie-sh/sdk');") ||
			!strings.Contains(cjsInit, "token: '"+signedToken+"'") ||
			!strings.Contains(cjsInit, "host: 'https://collector.example.com'") {
			t.Fatalf("unexpected CJS init template:\n%s", cjsInit)
		}
		if strings.Contains(cjsInit, "appId") || strings.Contains(cjsInit, "apiUrl") {
			t.Fatalf("legacy appId/apiUrl must not appear in CJS init:\n%s", cjsInit)
		}
		cjsEntryBytes, _ := os.ReadFile(filepath.Join(cjsDir, "src", "index.js"))
		if !strings.Contains(string(cjsEntryBytes), "require('./loopie.init');") || cjsDetail.InjectedLine != "require('./loopie.init');" {
			t.Fatalf("expected CJS require injection in entry file, got detail=%+v entry:\n%s", cjsDetail, string(cjsEntryBytes))
		}
	})

	t.Run("local_candidate_sdk_script_url_and_preserve_custom_html", func(t *testing.T) {
		candDir := t.TempDir()
		_ = os.WriteFile(filepath.Join(candDir, "index.html"), []byte("<html><head></head><body></body></html>"), 0644)
		_ = InjectSDKWithOptions(candDir, InjectOptions{
			Framework:     "html",
			AppID:         appID,
			Token:         signedToken,
			CollectorHost: collectorHost,
			SDKScriptURL:  "http://127.0.0.1:4173/dist/tracker.global.js",
		})
		candHTMLBytes, _ := os.ReadFile(filepath.Join(candDir, "index.html"))
		candHTML := string(candHTMLBytes)
		if !strings.Contains(candHTML, `src="http://127.0.0.1:4173/dist/tracker.global.js"`) ||
			!strings.Contains(candHTML, `data-token="`+signedToken+`"`) ||
			strings.Contains(candHTML, "integrity=") ||
			strings.Contains(candHTML, "data-app-id") {
			t.Fatalf("unexpected local candidate HTML script tag:\n%s", candHTML)
		}

		// Re-running must preserve existing user custom script without overwriting
		customDir := t.TempDir()
		customTag := `<script defer src="/vendor/loopie/tracker.global.js" data-token="app_user_custom_123" data-host="https://custom.example.com"></script>`
		origHTML := "<html><head>\n  " + customTag + "\n</head><body></body></html>"
		_ = os.WriteFile(filepath.Join(customDir, "index.html"), []byte(origHTML), 0644)
		reDetail := InjectSDKWithOptions(customDir, InjectOptions{
			Framework:     "html",
			AppID:         appID,
			Token:         signedToken,
			CollectorHost: collectorHost,
		})
		afterBytes, _ := os.ReadFile(filepath.Join(customDir, "index.html"))
		if string(afterBytes) != origHTML {
			t.Fatalf("existing user custom HTML injection was mutated:\n%s", string(afterBytes))
		}
		if reDetail == nil || reDetail.InjectedLine != customTag {
			t.Fatalf("expected existing custom tag as InjectedLine, got: %+v", reDetail)
		}
	})
}

