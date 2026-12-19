package test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/loopie/cli/cmd"
	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/contextgen"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// =============================================================================
// CI Gate 1: Contract Consistency Gate
// =============================================================================

func TestCIGate1_ContractConsistency(t *testing.T) {
	// 1. Verify SSOT sync between cli_doc and pkg/assets/skill-template (8 files, 100% SHA-256 match)
	cliDocRoot := filepath.Join("..", "..", "\u6587\u6863\u533a", "cli_doc")
	skillTplRoot := filepath.Join("..", "pkg", "assets", "skill-template")
	syncPairs := [][2]string{
		{"SKILL_en-US.md", "SKILL.md"},
		{"manifest.json", "manifest.json"},
		{filepath.Join("references", "analytics-theory.md"), filepath.Join("references", "analytics-theory.md")},
		{filepath.Join("references", "cli.md"), filepath.Join("references", "cli.md")},
		{filepath.Join("scripts", "run.ps1"), filepath.Join("scripts", "run.ps1")},
		{filepath.Join("scripts", "run.sh"), filepath.Join("scripts", "run.sh")},
		{filepath.Join("scripts", "setup.ps1"), filepath.Join("scripts", "setup.ps1")},
		{filepath.Join("scripts", "setup.sh"), filepath.Join("scripts", "setup.sh")},
	}
	if _, err := os.Stat(cliDocRoot); err != nil {
		if isReleaseStrict() {
			t.Fatalf("[Gate 1] LOOPIE_RELEASE_STRICT=1 but SSOT doc root unavailable (%s): %v", cliDocRoot, err)
		}
		t.Logf("[Gate 1] SSOT doc root unavailable (%s); skipping SHA-256 sync check", cliDocRoot)
		syncPairs = nil
	}
	for _, pair := range syncPairs {
		srcPath := filepath.Join(cliDocRoot, pair[0])
		dstPath := filepath.Join(skillTplRoot, pair[1])
		srcBytes, err := os.ReadFile(srcPath)
		if err != nil {
			t.Fatalf("[Gate 1] failed to read SSOT file %s: %v", srcPath, err)
		}
		dstBytes, err := os.ReadFile(dstPath)
		if err != nil {
			t.Fatalf("[Gate 1] failed to read skill-template file %s: %v", dstPath, err)
		}
		sSum := sha256.Sum256(srcBytes)
		dSum := sha256.Sum256(dstBytes)
		if sSum != dSum {
			t.Errorf("[Gate 1] SSOT SHA-256 mismatch: %s (%s) != %s (%s)",
				srcPath, hex.EncodeToString(sSum[:]), dstPath, hex.EncodeToString(dSum[:]))
		}
	}

	// 2. Collect all commands + flags from actions.json and skill-template docs
	type docSource struct {
		name    string
		content string
	}
	var docs []docSource

	var actionsFile cmd.ActionsFile
	if err := json.Unmarshal(assets.ActionsJSON, &actionsFile); err != nil {
		t.Fatalf("[Gate 1] failed to unmarshal actions.json: %v", err)
	}
	var actionCmdBuf strings.Builder
	for _, a := range actionsFile.Actions {
		for _, c := range a.Commands {
			actionCmdBuf.WriteString(c)
			actionCmdBuf.WriteByte('\n')
		}
	}
	docs = append(docs, docSource{name: "pkg/assets/actions.json", content: actionCmdBuf.String()})

	for _, rel := range []string{"SKILL.md", filepath.Join("references", "cli.md")} {
		b, err := os.ReadFile(filepath.Join(skillTplRoot, rel))
		if err != nil {
			t.Fatalf("[Gate 1] failed to read %s: %v", rel, err)
		}
		docs = append(docs, docSource{name: filepath.ToSlash(filepath.Join("skill-template", rel)), content: string(b)})
	}

	// 3. Check retired commands & known invalid flag documentation
	retiredCmdRe := regexp.MustCompile(`(?m)(?:loopie|<CLI>)[ \t]+(mcp|canvas|dashboards)\b`)
	badTimeoutDocRe := regexp.MustCompile(`--timeout\s*<seconds>`)

	// Extract loopie / <CLI> command invocations from backtick spans, fenced code blocks, and actions.json
	frontmatterRe := regexp.MustCompile(`(?s)\A---\r?\n.*?\r?\n---\r?\n`)
	codeSpanRe := regexp.MustCompile("\x60([^\x60\r\n]+)\x60")
	fencedBlockRe := regexp.MustCompile("(?s)\x60\x60\x60[^\r\n]*\r?\n(.*?)\x60\x60\x60")
	cmdLineRe := regexp.MustCompile(`(?m)(?:^|[\s"'|(])(?:loopie|<CLI>)[ \t]+([a-z0-9][^\r\n` + "\x60" + `"';|)]*)`)
	longFlagRe := regexp.MustCompile(`--([a-z][a-z0-9-]*)`)

	for _, doc := range docs {
		body := frontmatterRe.ReplaceAllString(doc.content, "")
		if m := retiredCmdRe.FindString(body); m != "" {
			t.Errorf("[Gate 1] %s contains retired command reference %q", doc.name, m)
		}
		if badTimeoutDocRe.MatchString(body) {
			t.Errorf("[Gate 1] %s documents invalid '--timeout <seconds>' (must be --query-timeout <seconds>)", doc.name)
		}

		// Collect command snippets from actions.json directly, plus fenced code blocks and inline code spans in markdown
		var snippets []string
		if doc.name == "pkg/assets/actions.json" {
			snippets = append(snippets, body)
		} else {
			for _, fm := range fencedBlockRe.FindAllStringSubmatch(body, -1) {
				snippets = append(snippets, fm[1])
			}
			for _, cm := range codeSpanRe.FindAllStringSubmatch(body, -1) {
				snippets = append(snippets, cm[1])
			}
		}

		for _, snip := range snippets {
			matches := cmdLineRe.FindAllStringSubmatch(snip, -1)
			for _, m := range matches {
				invoc := strings.TrimSpace(m[1])
				if invoc == "" || strings.HasPrefix(invoc, "<") || strings.HasPrefix(invoc, "-") || strings.HasPrefix(invoc, "[") {
					continue
				}
				// Skip explicitly documented anti-example "loopie init_register_sdk" in SKILL docs
				if strings.HasPrefix(invoc, "init_register_sdk") {
					continue
				}
				tokens := splitCommandTokens(invoc)
				if len(tokens) == 0 {
					continue
				}

				// Walk Cobra command tree from RootCmd
				targetCmd, remaining := resolveCobraCommand(cmd.RootCmd, tokens)
				if targetCmd == cmd.RootCmd {
					t.Errorf("[Gate 1] %s references unknown top-level command %q in invocation %q", doc.name, tokens[0], invoc)
					continue
				}
				if len(remaining) > 0 && targetCmd.HasSubCommands() {
					nextTok := remaining[0]
					if !strings.HasPrefix(nextTok, "-") && !strings.HasPrefix(nextTok, "[") && !strings.HasPrefix(nextTok, "<") && nextTok != "list" && targetCmd.Name() != "action" && targetCmd.Name() != "auth" {
						t.Errorf("[Gate 1] %s references unknown subcommand %q under %q in invocation %q", doc.name, nextTok, targetCmd.CommandPath(), invoc)
					}
				}

				for _, fm := range longFlagRe.FindAllStringSubmatch(invoc, -1) {
					flagName := fm[1]
					if hasCobraFlag(targetCmd, flagName) {
						continue
					}
					if targetCmd.Name() == "query" && flagName == "metric" {
						continue
					}
					t.Errorf("[Gate 1] %s uses unknown flag --%s on command %q (invocation: %q)", doc.name, flagName, targetCmd.CommandPath(), invoc)
				}
			}
		}
	}
}

func splitCommandTokens(s string) []string {
	var tokens []string
	var cur strings.Builder
	inQuote := byte(0)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			inQuote = ch
			continue
		}
		if ch == ' ' || ch == '\t' {
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func resolveCobraCommand(root *cobra.Command, tokens []string) (*cobra.Command, []string) {
	curr := root
	idx := 0
	for idx < len(tokens) {
		tok := tokens[idx]
		if strings.HasPrefix(tok, "-") || strings.HasPrefix(tok, "[") || strings.HasPrefix(tok, "<") {
			break
		}
		var matched *cobra.Command
		for _, sub := range curr.Commands() {
			if sub.Name() == tok || sub.HasAlias(tok) {
				matched = sub
				break
			}
		}
		if matched == nil {
			break
		}
		curr = matched
		idx++
	}
	return curr, tokens[idx:]
}

func hasCobraFlag(c *cobra.Command, name string) bool {
	if c.Flags().Lookup(name) != nil || c.InheritedFlags().Lookup(name) != nil || c.PersistentFlags().Lookup(name) != nil {
		return true
	}
	found := false
	c.Root().PersistentFlags().VisitAll(func(f *pflag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}

// =============================================================================
// CI Gate 2: Zero Dev Residuals Gate
// =============================================================================

func TestCIGate2_ZeroDevResiduals(t *testing.T) {
	scanTargets := []string{
		filepath.Join("..", "cmd"),
		filepath.Join("..", "pkg"),
		filepath.Join("..", "test"),
		filepath.Join("..", "init.ps1"),
		filepath.Join("..", "init.sh"),
		filepath.Join("..", "..", "\u5de5\u5177\u4e0e\u811a\u672c", "\u6784\u5efa\u4e0e\u53d1\u5e03"),
	}

	type forbiddenPattern struct {
		label string
		re    *regexp.Regexp
	}
	patterns := []forbiddenPattern{
		{"bare_test_ip_8.136.15.20", regexp.MustCompile(`121\.43\.31\.96`)},
		{"lan_proxy_192.168.50.1", regexp.MustCompile(`192\.168\.50\.1:7890`)},
		{"dev_localhost_3001", regexp.MustCompile(`localhost:3001`)},
		{"personal_qq_email", regexp.MustCompile(`@qq\.com`)},
		{"personal_user_don", regexp.MustCompile(`(?i)C:\\Users\\don|C:/Users/don`)},
		{"dev_workspace_path", regexp.MustCompile("D:\\\\\u5de5\u4f5c\u533a|D:/\u5de5\u4f5c\u533a")},
		{"internal_script_switch_ip", regexp.MustCompile(`switch_test_server_ip`)},
		{"plaintext_token_in_git_url", regexp.MustCompile(`https://\$\{token\}@github\.com|x-access-token:\$\{token\}@github\.com`)},
		{"hardcoded_github_ip", regexp.MustCompile(`140\.82\.112\.6`)},
		{"benchmark_26_phrase", regexp.MustCompile("\u4e8c\u5341\u516d\u4e2a\u6a21\u62df\u9879\u76ee")},
		{"benchmark_repo_it_tools", regexp.MustCompile(`01_it-tools`)},
		{"benchmark_repo_medusa", regexp.MustCompile(`09_nextjs-starter-medusa|medusa-next`)},
		{"benchmark_repo_blackjack", regexp.MustCompile(`26_blackjack`)},
	}

	// Only explicitly annotated negative security test files that construct/verify forbidden patterns are exempted.
	exemptFiles := map[string]bool{
		filepath.Clean(filepath.Join("..", "test", "ci_gates_test.go")): true,
		filepath.Clean(filepath.Join("..", "cmd", "manual_test.go")):    true, // TestManualHTMLPrivacyAndXSSSanitization negative check
	}

	var violations []string
	checkFile := func(path string) {
		clean := filepath.Clean(path)
		if exemptFiles[clean] {
			return
		}
		ext := strings.ToLower(filepath.Ext(clean))
		// Skip vendored binary/minified assets where false positives don't apply, but scan all code, html, locales, scripts
		if strings.HasSuffix(clean, "echarts.min.js") {
			return
		}
		switch ext {
		case ".go", ".ps1", ".sh", ".cjs", ".js", ".ts", ".json", ".html", ".md", ".txt", "":
		default:
			return
		}

		data, err := os.ReadFile(clean)
		if err != nil {
			t.Fatalf("[Gate 2] failed to read %s: %v", clean, err)
		}
		content := string(data)
		for _, p := range patterns {
			if p.re.MatchString(content) {
				violations = append(violations, fmt.Sprintf("%s matched forbidden residual [%s]", clean, p.label))
			}
		}
	}

	for _, target := range scanTargets {
		info, err := os.Stat(target)
		if err != nil {
			if strings.HasPrefix(filepath.Clean(target), ".."+string(filepath.Separator)+"..") {
				if isReleaseStrict() {
					t.Fatalf("[Gate 2] LOOPIE_RELEASE_STRICT=1 but external scan target unavailable (%s): %v", target, err)
				}
				t.Logf("[Gate 2] external scan target unavailable (%s); skipped", target)
				continue
			}
			t.Fatalf("[Gate 2] scan target missing: %s (%v)", target, err)
		}
		if !info.IsDir() {
			checkFile(target)
			continue
		}
		err = filepath.WalkDir(target, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "node_modules" || name == "dist" {
					return filepath.SkipDir
				}
				return nil
			}
			checkFile(p)
			return nil
		})
		if err != nil {
			t.Fatalf("[Gate 2] walk failed on %s: %v", target, err)
		}
	}

	if len(violations) > 0 {
		t.Fatalf("[Gate 2] detected %d dev residual violation(s):\n  - %s", len(violations), strings.Join(violations, "\n  - "))
	}
}

// =============================================================================
// CI Gate 3: 5-Archetype Brand-New Blackbox Regression Gate
// =============================================================================

func TestCIGate3_FiveArchetypesBlackboxRegression(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	var appSeq atomic.Int32
	mockAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/connect" {
			n := appSeq.Add(1)
			appID := fmt.Sprintf("app_gate3_%d", n)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"ok":            true,
				"app_id":        appID,
				"dashboard_url": "https://loopie.one/app/" + appID,
			})
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer mockAPI.Close()

	type archetypeCase struct {
		name  string
		setup func(t *testing.T, dir string)
		check func(t *testing.T, dir string, appID string)
	}

	cases := []archetypeCase{
		{
			name: "1_nextjs_app_router_use_client_and_chinese_route",
			setup: func(t *testing.T, dir string) {
				writeFixtureFile(t, dir, "package.json", `{"name":"cn-nextjs-portal","dependencies":{"next":"14.2.0","react":"18.3.0"}}`)
				writeFixtureFile(t, dir, "src/app/layout.tsx", `import React from 'react';
export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="zh-CN">
      <body>{children}</body>
    </html>
  );
}
`)
				writeFixtureFile(t, dir, "src/app/\u8ba2\u5355\u7ba1\u7406/\u8be6\u60c5\u9875/page.tsx", `'use client';
import React from 'react';
export default function OrderDetailClientPage() {
  return (
    <section>
      <h1>`+"\u8ba2\u5355\u7ba1\u7406\u8be6\u60c5"+`</h1>
      <button onClick={() => console.log('pay')}>`+"\u63d0\u4ea4\u8ba2\u5355"+`</button>
    </section>
  );
}
`)
			},
			check: func(t *testing.T, dir string, appID string) {
				// 'use client' must stay on line 1; layout.tsx must remain syntactically balanced
				clientPage, err := os.ReadFile(filepath.Join(dir, "src", "app", "\u8ba2\u5355\u7ba1\u7406", "\u8be6\u60c5\u9875", "page.tsx"))
				if err != nil {
					t.Fatal(err)
				}
				if !strings.HasPrefix(strings.TrimSpace(string(clientPage)), "'use client';") {
					t.Fatalf("Next.js 'use client' directive was displaced:\n%s", string(clientPage))
				}
				layoutAfterClean, err := os.ReadFile(filepath.Join(dir, "src", "app", "layout.tsx"))
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(layoutAfterClean), "LoopieTracker") {
					t.Fatalf("clean sdk left LoopieTracker in layout.tsx:\n%s", string(layoutAfterClean))
				}
			},
		},
		{
			name: "2_vue3_script_setup_and_options_api",
			setup: func(t *testing.T, dir string) {
				writeFixtureFile(t, dir, "package.json", `{"name":"vue3-saas-console","dependencies":{"vue":"3.4.0","vite":"5.2.0"}}`)
				writeFixtureFile(t, dir, "src/main.ts", `import { createApp } from 'vue';
import App from './App.vue';
createApp(App).mount('#app');
`)
				writeFixtureFile(t, dir, "src/App.vue", `<script setup lang="ts">
const publishReport = () => console.log('publish');
</script>
<template>
  <main>
    <h1>Analytics Workspace</h1>
    <button @click="publishReport">Export Report</button>
  </main>
</template>
`)
				writeFixtureFile(t, dir, "src/components/BillingOptions.vue", `<script>
export default {
  name: 'BillingOptions',
  methods: {
    upgradePlan() { console.log('upgrade'); }
  }
}
</script>
<template>
  <div>
    <button @click="upgradePlan">Upgrade Plan</button>
  </div>
</template>
`)
			},
			check: func(t *testing.T, dir string, appID string) {
				evBytes, err := os.ReadFile(filepath.Join(dir, ".loopie", "contexts", appID+".evidence.json"))
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(evBytes), "Export Report") || !strings.Contains(string(evBytes), "Upgrade Plan") {
					t.Fatalf("Vue3 controls missing from evidence.json:\n%s", string(evBytes))
				}
			},
		},
		{
			name: "3_vite_react_apostrophe_self_closing_try_again_create_deal",
			setup: func(t *testing.T, dir string) {
				writeFixtureFile(t, dir, "package.json", `{"name":"crm-vite-react","dependencies":{"react":"18.3.0","vite":"5.2.0"}}`)
				writeFixtureFile(t, dir, "src/main.tsx", `import React from 'react';
import ReactDOM from 'react-dom/client';
import { PipelineBoard } from './PipelineBoard';
ReactDOM.createRoot(document.getElementById('root')!).render(<PipelineBoard />);
`)
				writeFixtureFile(t, dir, "src/PipelineBoard.tsx", `import React from 'react';
export function PipelineBoard() {
  return (
    <div>
      <p>Don't lose unsaved pipeline edits.</p>
      <CloseBtn onClick={() => {}} />
      <button onClick={() => console.log('retry')}>Try Again</button>
      <button onClick={() => console.log('deal')}>Create Deal</button>
    </div>
  );
}
`)
			},
			check: func(t *testing.T, dir string, appID string) {
				uiBytes, err := os.ReadFile(filepath.Join(dir, ".loopie", "contexts", appID+".json"))
				if err != nil {
					t.Fatal(err)
				}
				var ui contextgen.UIDictionary
				if err := json.Unmarshal(uiBytes, &ui); err != nil {
					t.Fatalf("invalid UI dictionary JSON: %v", err)
				}
				foundTryAgain := false
				foundCreateDeal := false
				for _, r := range ui.Routes {
					for _, c := range r.ControlsByID {
						if c.Text == "Try Again" {
							foundTryAgain = true
							if c.Role == "Core Conversion" || (c.LegacyHint != nil && c.LegacyHint.Role == "Core Conversion") {
								t.Fatalf("Try Again must NOT be classified as Core Conversion, got control=%+v", c)
							}
						}
						if c.Text == "Create Deal" {
							foundCreateDeal = true
						}
					}
				}
				if !foundTryAgain || !foundCreateDeal {
					t.Fatalf("expected both Try Again (%v) and Create Deal (%v) extracted after Don't & <CloseBtn />", foundTryAgain, foundCreateDeal)
				}
			},
		},
		{
			name: "4_standard_static_html",
			setup: func(t *testing.T, dir string) {
				writeFixtureFile(t, dir, "index.html", `<!DOCTYPE html>
<html lang="en">
<head><meta charset="utf-8"><title>Waitlist Landing</title></head>
<body>
  <main>
    <h1>Join the Beta</h1>
    <button id="join-btn">Start Free Trial</button>
  </main>
</body>
</html>
`)
			},
			check: func(t *testing.T, dir string, appID string) {
				htmlBytes, err := os.ReadFile(filepath.Join(dir, "index.html"))
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(htmlBytes), "tracker.global.js") {
					t.Fatalf("clean sdk left CDN script in index.html:\n%s", string(htmlBytes))
				}
			},
		},
		{
			name: "5_monorepo_with_1000_plus_vendor_deps",
			setup: func(t *testing.T, dir string) {
				writeFixtureFile(t, dir, "package.json", `{"name":"mono-root","private":true,"dependencies":{"react":"18.3.0","vite":"5.2.0"}}`)
				writeFixtureFile(t, dir, "src/main.tsx", `import React from 'react';
import ReactDOM from 'react-dom/client';
ReactDOM.createRoot(document.getElementById('root')!).render(<button>Launch Campaign</button>);
`)
				// Generate 1,050 simulated dependency files under node_modules/
				for i := 0; i < 1050; i++ {
					rel := fmt.Sprintf("node_modules/pkg-%04d/index.js", i)
					writeFixtureFile(t, dir, rel, `export function vendorBtn() { return "<button>Vendor Noise</button>"; }`)
				}
			},
			check: func(t *testing.T, dir string, appID string) {
				evBytes, err := os.ReadFile(filepath.Join(dir, ".loopie", "contexts", appID+".evidence.json"))
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(evBytes), "node_modules") || strings.Contains(string(evBytes), "Vendor Noise") {
					t.Fatalf("node_modules leaked into evidence.json:\n%s", string(evBytes))
				}
				var idx evidence.EvidenceIndex
				if err := json.Unmarshal(evBytes, &idx); err != nil {
					t.Fatal(err)
				}
				if idx.Summary.TotalControls > 20 {
					t.Fatalf("unexpectedly high control count (%d), node_modules may have been scanned", idx.Summary.TotalControls)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projDir, err := os.MkdirTemp("", "loopie-gate3-"+tc.name+"-*")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				// Retry briefly on Windows if Defender/indexer holds a just-written file handle
				for i := 0; i < 5; i++ {
					if rErr := os.RemoveAll(projDir); rErr == nil {
						return
					}
					time.Sleep(150 * time.Millisecond)
				}
				_ = os.RemoveAll(projDir)
			})
			tc.setup(t, projDir)

			// 1. init --no-install --json
			initOut := runCLIBlackbox(t, projDir, "init", "--name", tc.name, "--no-install", "--api-url", mockAPI.URL, "--json")
			var initResp map[string]interface{}
			if err := json.Unmarshal(initOut, &initResp); err != nil {
				t.Fatalf("init --json invalid JSON: %v\nraw: %s", err, string(initOut))
			}
			if initResp["ok"] != true {
				t.Fatalf("init failed: %+v", initResp)
			}
			appID, _ := initResp["app_id"].(string)
			if appID == "" {
				t.Fatalf("init returned empty app_id: %+v", initResp)
			}

			// 2. context generate --json
			ctxOut := runCLIBlackbox(t, projDir, "context", "generate", "--json")
			var ctxResp map[string]interface{}
			if err := json.Unmarshal(ctxOut, &ctxResp); err != nil {
				t.Fatalf("context generate --json invalid JSON: %v\nraw: %s", err, string(ctxOut))
			}
			if ctxResp["ok"] != true {
				t.Fatalf("context generate failed: %+v", ctxResp)
			}

			// Assert all 4 context artifacts exist, are 100% valid UTF-8, and contain no U+FFFD
			ctxDir := filepath.Join(projDir, ".loopie", "contexts")
			for _, ext := range []string{".md", ".json", ".events.json", ".evidence.json"} {
				p := filepath.Join(ctxDir, appID+ext)
				raw, err := os.ReadFile(p)
				if err != nil {
					t.Fatalf("missing context artifact %s: %v", p, err)
				}
				if !utf8.Valid(raw) {
					t.Fatalf("artifact %s contains invalid UTF-8 bytes", p)
				}
				if strings.ContainsRune(string(raw), '\uFFFD') {
					t.Fatalf("artifact %s contains replacement char U+FFFD", p)
				}
			}

			// 3. clean sdk --force --json
			cleanOut := runCLIBlackbox(t, projDir, "clean", "sdk", "--force", "--json")
			var cleanResp map[string]interface{}
			if err := json.Unmarshal(cleanOut, &cleanResp); err != nil {
				t.Fatalf("clean sdk --json invalid JSON: %v\nraw: %s", err, string(cleanOut))
			}
			if cleanResp["ok"] != true {
				t.Fatalf("clean sdk failed: %+v", cleanResp)
			}

			// clean sdk must preserve .loopie.json, .gitignore (when created/present), and Skill
			for _, preserved := range []string{
				filepath.Join(projDir, ".loopie.json"),
				filepath.Join(projDir, ".agents", "skills", "loopie", "SKILL.md"),
			} {
				if _, err := os.Stat(preserved); err != nil {
					t.Fatalf("clean sdk unexpectedly removed %s: %v", preserved, err)
				}
			}
			// If .gitignore existed (from init skill or project), ensure it still exists
			if _, err := os.Stat(filepath.Join(projDir, ".gitignore")); err != nil {
				t.Fatalf("clean sdk unexpectedly removed .gitignore: %v", err)
			}

			tc.check(t, projDir, appID)
		})
	}
}

func writeFixtureFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func runCLIBlackbox(t *testing.T, workDir string, args ...string) []byte {
	t.Helper()
	c := exec.Command(testCLIBinPath, args...)
	c.Dir = workDir
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("CLI %v in %s failed (%v):\n%s", args, workDir, err, string(out))
	}
	return out
}

// =============================================================================
// CI Gate 4: Zero Python & Zero External Runtime Gate
// =============================================================================

func TestCIGate4_ZeroExternalRuntime(t *testing.T) {
	pythonToolNames := map[string]bool{
		"python": true, "python.exe": true,
		"python3": true, "python3.exe": true,
		"py": true, "py.exe": true,
		"pip": true, "pip.exe": true,
		"pip3": true, "pip3.exe": true,
	}
	nodeToolNames := map[string]bool{
		"node": true, "node.exe": true,
		"npm": true, "npm.cmd": true, "npm.exe": true,
		"npx": true, "npx.cmd": true, "npx.exe": true,
	}
	semanticCorePkgs := []string{
		filepath.Clean(filepath.Join("..", "pkg", "evidence")),
		filepath.Clean(filepath.Join("..", "pkg", "extractor")),
		filepath.Clean(filepath.Join("..", "pkg", "contextgen")),
		filepath.Clean(filepath.Join("..", "pkg", "agentproto")),
		filepath.Clean(filepath.Join("..", "pkg", "taxonomy")),
		filepath.Clean(filepath.Join("..", "pkg", "scanner")),
	}
	isSemanticCorePath := func(path string) bool {
		clean := filepath.Clean(path)
		for _, pkgDir := range semanticCorePkgs {
			if strings.HasPrefix(clean, pkgDir+string(filepath.Separator)) || clean == pkgDir {
				return true
			}
		}
		return false
	}

	var violations []string
	fset := token.NewFileSet()

	for _, rootDir := range []string{filepath.Join("..", "cmd"), filepath.Join("..", "pkg")} {
		err := filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "node_modules" || name == "dist" {
					return filepath.SkipDir
				}
				return nil
			}
			clean := filepath.Clean(p)
			if strings.HasPrefix(clean, filepath.Clean(filepath.Join("..", "pkg", "assets"))+string(filepath.Separator)) &&
				strings.EqualFold(filepath.Ext(clean), ".py") {
				violations = append(violations, fmt.Sprintf("%s: embedded .py asset is forbidden in production binary", clean))
			}
			if filepath.Ext(clean) != ".go" || strings.HasSuffix(clean, "_test.go") {
				return nil
			}

			fileAST, parseErr := parser.ParseFile(fset, clean, nil, 0)
			if parseErr != nil {
				t.Fatalf("[Gate 4] failed to parse %s: %v", clean, parseErr)
			}

			inSemanticCore := isSemanticCorePath(clean)
			isScannerDetector := clean == filepath.Clean(filepath.Join("..", "pkg", "scanner", "detector.go"))

			ast.Inspect(fileAST, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkgIdent, ok := sel.X.(*ast.Ident)
				if !ok || pkgIdent.Name != "exec" {
					return true
				}
				if sel.Sel.Name != "Command" && sel.Sel.Name != "CommandContext" && sel.Sel.Name != "LookPath" {
					return true
				}

				cmdArgIdx := 0
				if sel.Sel.Name == "CommandContext" {
					cmdArgIdx = 1
				}
				if len(call.Args) <= cmdArgIdx {
					return true
				}
				pos := fset.Position(call.Pos())

				for _, litVal := range extractASTStringLiterals(call.Args[cmdArgIdx]) {
					base := strings.ToLower(filepath.Base(litVal))
					if pythonToolNames[base] || strings.Contains(strings.ToLower(litVal), "python") {
						violations = append(violations, fmt.Sprintf("%s:%d calls forbidden python runtime (%q)", clean, pos.Line, litVal))
					}
					if inSemanticCore && nodeToolNames[base] {
						// pkg/scanner/detector.go DetectHostEnvironment only runs `node -v` for diagnostic metadata;
						// it must never invoke npm/npx or run any Node script.
						if isScannerDetector && sel.Sel.Name == "LookPath" {
							continue
						}
						violations = append(violations, fmt.Sprintf("%s:%d semantic core calls external JS runtime (%q)", clean, pos.Line, litVal))
					}
				}
				if inSemanticCore && isScannerDetector && (sel.Sel.Name == "Command" || sel.Sel.Name == "CommandContext") {
					// Verify detector.go only invokes `node -v` and never executes scripts or npm/npx.
					arg1 := ""
					if len(call.Args) > cmdArgIdx+1 {
						lits := extractASTStringLiterals(call.Args[cmdArgIdx+1])
						if len(lits) > 0 {
							arg1 = lits[0]
						}
					}
					if arg1 != "-v" {
						violations = append(violations, fmt.Sprintf("%s:%d unexpected exec.%s in scanner/detector.go (arg=%q)", clean, pos.Line, sel.Sel.Name, arg1))
					}
				}
				for _, arg := range call.Args[cmdArgIdx+1:] {
					for _, litVal := range extractASTStringLiterals(arg) {
						lowerLit := strings.ToLower(litVal)
						if strings.Contains(lowerLit, ".py") || pythonToolNames[strings.ToLower(filepath.Base(litVal))] {
							violations = append(violations, fmt.Sprintf("%s:%d passes python/script arg (%q)", clean, pos.Line, litVal))
						}
					}
				}
				return true
			})

			// Also verify no non-test production Go file references python/pip invocation strings outside explicit regex/filter allowlist.
			rawBytes, readErr := os.ReadFile(clean)
			if readErr != nil {
				t.Fatalf("[Gate 4] failed to read %s: %v", clean, readErr)
			}
			pyCallRe := regexp.MustCompile(`(?i)\b(python3?|pip3?)\s+[-a-z0-9_./\\]`)
			for idx, line := range strings.Split(string(rawBytes), "\n") {
				if pyCallRe.MatchString(line) {
					// detector.go filters out README install lines like "pip install ..." and "python 3"
					if isScannerDetector && (strings.Contains(line, `pip `) || strings.Contains(line, `python\s+\d`)) {
						continue
					}
					violations = append(violations, fmt.Sprintf("%s:%d contains python/pip command reference: %s", clean, idx+1, strings.TrimSpace(line)))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("[Gate 4] walk failed on %s: %v", rootDir, err)
		}
	}

	// Verify release/build/packaging and installer scripts have zero Python dependencies or .py bundling.
	distScripts := []string{
		filepath.Join("..", "..", "\u5de5\u5177\u4e0e\u811a\u672c", "\u6784\u5efa\u4e0e\u53d1\u5e03", "release.ps1"),
		filepath.Join("..", "..", "\u5de5\u5177\u4e0e\u811a\u672c", "\u6784\u5efa\u4e0e\u53d1\u5e03", "build.ps1"),
		filepath.Join("..", "..", "\u5de5\u5177\u4e0e\u811a\u672c", "\u6784\u5efa\u4e0e\u53d1\u5e03", "prepare_npm_packages.ps1"),
		filepath.Join("..", "init.ps1"),
		filepath.Join("..", "init.sh"),
	}
	pyScriptLeakRe := regexp.MustCompile(`(?i)(\.py\b|\bpython3?\b|\bpip3?\b|requirements\.txt)`)
	for _, scriptPath := range distScripts {
		data, err := os.ReadFile(scriptPath)
		if err != nil {
			if strings.HasPrefix(filepath.Clean(scriptPath), ".."+string(filepath.Separator)+"..") {
				if isReleaseStrict() {
					t.Fatalf("[Gate 4] LOOPIE_RELEASE_STRICT=1 but external distribution script unavailable (%s): %v", scriptPath, err)
				}
				t.Logf("[Gate 4] external distribution script unavailable (%s); skipped", scriptPath)
				continue
			}
			t.Fatalf("[Gate 4] missing distribution script %s: %v", scriptPath, err)
		}
		if match := pyScriptLeakRe.FindString(string(data)); match != "" {
			violations = append(violations, fmt.Sprintf("%s references forbidden Python dependency (%q)", filepath.Clean(scriptPath), match))
		}
	}

	if len(violations) > 0 {
		t.Fatalf("[Gate 4] zero external runtime violations (%d):\n  - %s", len(violations), strings.Join(violations, "\n  - "))
	}
}

func extractASTStringLiterals(expr ast.Expr) []string {
	var out []string
	ast.Inspect(expr, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		if unquoted, err := strconv.Unquote(lit.Value); err == nil {
			out = append(out, unquoted)
		}
		return true
	})
	return out
}

// =============================================================================
// CI Gate 5: International Release Hygiene Gate
// =============================================================================

func isReleaseStrict() bool {
	return strings.TrimSpace(os.Getenv("LOOPIE_RELEASE_STRICT")) == "1"
}

func resolveReleaseScriptsDir() string {
	if envDir := strings.TrimSpace(os.Getenv("LOOPIE_RELEASE_SCRIPTS_DIR")); envDir != "" {
		if info, err := os.Stat(envDir); err == nil && info.IsDir() {
			return envDir
		}
	}
	// Discover release scripts directory without hardcoding non-ASCII path literals.
	grandParent := filepath.Join("..", "..")
	entries, err := os.ReadDir(grandParent)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		subEntries, err := os.ReadDir(filepath.Join(grandParent, e.Name()))
		if err != nil {
			continue
		}
		for _, se := range subEntries {
			if !se.IsDir() {
				continue
			}
			cand := filepath.Join(grandParent, e.Name(), se.Name())
			if _, err := os.Stat(filepath.Join(cand, "prepare_npm_packages.ps1")); err == nil {
				return cand
			}
		}
	}
	return ""
}

func isChinesePunctuation(r rune) bool {
	switch r {
	case '\u3001', '\u3002', '\u300A', '\u300B', '\u3010', '\u3011',
		'\uFF01', '\uFF0C', '\uFF1A', '\uFF1B', '\uFF1F', '\uFF08', '\uFF09', '\uFF5E':
		return true
	}
	return false
}

// isForbiddenEscapedCJKRune reports whether a Unicode code point decoded from an
// escape sequence belongs to CJK ideographs, CJK symbols/punctuation, or
// halfwidth/fullwidth CJK punctuation.
func isForbiddenEscapedCJKRune(r rune) bool {
	switch {
	case r >= 0x3400 && r <= 0x4DBF:
		return true
	case r >= 0x4E00 && r <= 0x9FFF:
		return true
	case r >= 0xF900 && r <= 0xFAFF:
		return true
	case r >= 0x3000 && r <= 0x303F:
		return true
	case r >= 0xFF01 && r <= 0xFF1F:
		return true
	case r == 0xFF5E:
		return true
	}
	return false
}

func TestCIGate5_InternationalReleaseHygiene(t *testing.T) {
	cliRoot := filepath.Join("..")
	var violations []string

	// R3: Ensure legacy .shiplens artifacts do not exist in CLI root
	for _, forbiddenPath := range []string{".shiplens", ".shiplens.json"} {
		full := filepath.Join(cliRoot, forbiddenPath)
		if _, err := os.Stat(full); err == nil {
			violations = append(violations, fmt.Sprintf("forbidden legacy artifact exists: %s", filepath.Clean(full)))
		}
	}

	// R4: Required public repository root files
	requiredFiles := []struct {
		name         string
		mustContains []string
	}{
		{"README.md", []string{"@loopie-sh/cli", "https://loopie.one"}},
		{"LICENSE", []string{"Apache License", "Version 2.0"}},
		{"NOTICE", []string{"Loopie CLI", "Apache ECharts"}},
		{"init.ps1", []string{"loopie-sh/loopie-cli"}},
		{"init.sh", []string{"loopie-sh/loopie-cli"}},
	}
	for _, req := range requiredFiles {
		p := filepath.Join(cliRoot, req.name)
		data, err := os.ReadFile(p)
		if err != nil || len(strings.TrimSpace(string(data))) == 0 {
			violations = append(violations, fmt.Sprintf("missing or empty required public root file: %s", req.name))
			continue
		}
		content := string(data)
		for _, needle := range req.mustContains {
			if !strings.Contains(content, needle) {
				violations = append(violations, fmt.Sprintf("required root file %s missing expected content %q", req.name, needle))
			}
		}
	}

	// R1 & R2: Scan all public CLI files and release scripts for CJK/Chinese punctuation and legacy brand leaks
	legacyBrandRe := regexp.MustCompile(`(?i)shiplens`)
	jaNativeLabel := "\u65E5\u672C\u8A9E"

	scanRoots := []string{
		filepath.Join(cliRoot, "cmd"),
		filepath.Join(cliRoot, "pkg"),
		filepath.Join(cliRoot, "test"),
		filepath.Join(cliRoot, "tests"),
		filepath.Join(cliRoot, "scripts"),
		filepath.Join(cliRoot, "docs"),
		filepath.Join(cliRoot, "init.ps1"),
		filepath.Join(cliRoot, "init.sh"),
		filepath.Join(cliRoot, "README.md"),
		filepath.Join(cliRoot, "LICENSE"),
		filepath.Join(cliRoot, "NOTICE"),
		filepath.Join(cliRoot, "main.go"),
	}

	releaseScriptsDir := resolveReleaseScriptsDir()
	if releaseScriptsDir != "" {
		scanRoots = append(scanRoots, releaseScriptsDir)
	} else if isReleaseStrict() {
		violations = append(violations, "LOOPIE_RELEASE_STRICT=1 but release scripts directory could not be located")
	} else {
		t.Logf("[Gate 5] external release scripts directory unavailable; skipping external script scan")
	}

	ciGateSelf := filepath.Clean(filepath.Join(cliRoot, "test", "ci_gates_test.go"))
	manualLocalesDir := filepath.Clean(filepath.Join(cliRoot, "pkg", "assets", "manual", "locales"))
	echartsVendorPath := filepath.Clean(filepath.Join(cliRoot, "pkg", "assets", "manual", "vendor", "echarts.min.js"))
	manualIndexHTML := filepath.Clean(filepath.Join(cliRoot, "pkg", "assets", "manual", "index.html"))
	manualDashHTML := filepath.Clean(filepath.Join(cliRoot, "pkg", "assets", "manual", "dashboard.html"))
	benchmarkGroundTruthDir := filepath.Clean(filepath.Join(cliRoot, "tests", "benchmark", "ground_truth"))

	isCJKExemptFile := func(clean string) bool {
		if strings.HasPrefix(clean, manualLocalesDir+string(filepath.Separator)) || clean == manualLocalesDir {
			return true
		}
		if clean == echartsVendorPath {
			return true
		}
		if strings.HasPrefix(clean, benchmarkGroundTruthDir+string(filepath.Separator)) || clean == benchmarkGroundTruthDir {
			return true
		}
		return false
	}

	// Matches \UXXXXXXXX, \uXXXX, \u{XXXX}, and \x{XXXX} escape forms (case-insensitive hex digits).
	escapedCJKRe := regexp.MustCompile(`\\U([0-9a-fA-F]{8})|\\u(?:\{([0-9a-fA-F]+)\}|([0-9a-fA-F]{4}))|\\x\{([0-9a-fA-F]+)\}`)

	scanFile := func(path string) {
		clean := filepath.Clean(path)
		ext := strings.ToLower(filepath.Ext(clean))
		switch ext {
		case ".go", ".ps1", ".sh", ".cjs", ".js", ".ts", ".json", ".html", ".md", ".txt", ".py", "":
		default:
			return
		}
		data, err := os.ReadFile(clean)
		if err != nil {
			violations = append(violations, fmt.Sprintf("failed to read %s: %v", clean, err))
			return
		}
		content := string(data)

		// R2: Zero shiplens brand leaks (exempt ci_gates_test.go which defines the regex)
		if clean != ciGateSelf && legacyBrandRe.MatchString(content) {
			violations = append(violations, fmt.Sprintf("%s contains forbidden legacy brand reference (shiplens)", clean))
		}

		// R1: Precise CJK & Chinese punctuation scan
		if isCJKExemptFile(clean) {
			return
		}
		lines := strings.Split(content, "\n")
		for idx, line := range lines {
			// Line-level allowlist: native Japanese language selector label in manual/dashboard HTML
			checkLine := line
			if clean == manualIndexHTML || clean == manualDashHTML {
				checkLine = strings.ReplaceAll(checkLine, jaNativeLabel, "")
			}
			for _, r := range checkLine {
				if unicode.Is(unicode.Han, r) || isChinesePunctuation(r) {
					violations = append(violations, fmt.Sprintf("%s:%d contains forbidden CJK/Chinese punctuation character %q (U+%04X)", clean, idx+1, r, r))
					break
				}
			}
		}

		// R1b: Zero Unicode-escaped CJK ideographs / Chinese punctuation.
		// Exempt ci_gates_test.go itself, which defines the gate patterns and path escapes.
		if clean != ciGateSelf {
			for _, m := range escapedCJKRe.FindAllStringSubmatchIndex(content, -1) {
				hexVal := ""
				for g := 2; g+1 < len(m); g += 2 {
					if m[g] >= 0 {
						hexVal = content[m[g]:m[g+1]]
						break
					}
				}
				if hexVal == "" {
					continue
				}
				cp, err := strconv.ParseUint(hexVal, 16, 32)
				if err != nil || !isForbiddenEscapedCJKRune(rune(cp)) {
					continue
				}
				lineNo := strings.Count(content[:m[0]], "\n") + 1
				violations = append(violations, fmt.Sprintf("%s:%d contains forbidden Unicode-escaped CJK/punctuation sequence %s (U+%04X)", clean, lineNo, content[m[0]:m[1]], cp))
			}
		}
	}

	for _, target := range scanRoots {
		info, err := os.Stat(target)
		if err != nil {
			// docs/ is expected not to exist; missing optional dir is fine
			if filepath.Base(target) == "docs" || filepath.Base(target) == "scripts" || filepath.Base(target) == "tests" {
				continue
			}
			violations = append(violations, fmt.Sprintf("scan target missing: %s (%v)", target, err))
			continue
		}
		if !info.IsDir() {
			scanFile(target)
			continue
		}
		err = filepath.WalkDir(target, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "node_modules" || name == "dist" || name == "npm-packages" || name == ".test_artifacts" {
					return filepath.SkipDir
				}
				return nil
			}
			scanFile(p)
			return nil
		})
		if err != nil {
			violations = append(violations, fmt.Sprintf("walk failed on %s: %v", target, err))
		}
	}

	if len(violations) > 0 {
		t.Fatalf("[Gate 5] international release hygiene failed with %d violation(s):\n  - %s", len(violations), strings.Join(violations, "\n  - "))
	}
}
