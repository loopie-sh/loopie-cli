package semanticv4

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/exitcode"
)

type gateCorpusFile struct {
	Purposes []struct {
		ID       string `json:"id"`
		Lang     string `json:"lang"`
		Category string `json:"category"`
		Text     string `json:"text"`
		Expected struct {
			Generic        bool   `json:"generic"`
			Reason         string `json:"reason"`
			LocationSuffix bool   `json:"location_suffix"`
			SampleSuffix   bool   `json:"sample_suffix"`
		} `json:"expected"`
	} `json:"purposes"`
	PurposeGroups struct {
		ShortSampleGroups []struct {
			ID          string   `json:"id"`
			Size        int      `json:"size"`
			Description string   `json:"description"`
			Items       []string `json:"items"`
		} `json:"short_sample_groups"`
	} `json:"purpose_groups"`
	Routes []struct {
		ID            string `json:"id"`
		Route         string `json:"route"`
		ExpectedValid bool   `json:"expected_valid"`
		Category      string `json:"category"`
		Note          string `json:"note"`
	} `json:"routes"`
	Paths []struct {
		ID              string `json:"id"`
		Case            string `json:"case"`
		Root            string `json:"root"`
		Target          string `json:"target"`
		ExpectedAllowed bool   `json:"expected_allowed"`
		Note            string `json:"note"`
		Symlink         *struct {
			Path   string `json:"path"`
			Target string `json:"target"`
		} `json:"symlink"`
	} `json:"paths"`
}

func loadGateCorpus(t *testing.T) gateCorpusFile {
	t.Helper()
	corpusPath := filepath.Join("testdata", "gate_corpus.json")
	raw, err := os.ReadFile(corpusPath)
	if err != nil {
		t.Fatalf("read gate corpus %s: %v", corpusPath, err)
	}
	var corpus gateCorpusFile
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatalf("parse gate corpus: %v", err)
	}
	if len(corpus.Purposes) != 50 {
		t.Fatalf("expected 50 purpose corpus entries, got %d", len(corpus.Purposes))
	}
	if len(corpus.Routes) != 12 {
		t.Fatalf("expected 12 route corpus entries, got %d", len(corpus.Routes))
	}
	if len(corpus.Paths) != 8 {
		t.Fatalf("expected 8 path corpus entries, got %d", len(corpus.Paths))
	}
	return corpus
}

func TestGateCorpusPurposes(t *testing.T) {
	corpus := loadGateCorpus(t)

	for _, p := range corpus.Purposes {
		p := p
		t.Run(p.ID+"_"+p.Category, func(t *testing.T) {
			generic, reason := IsGenericPurpose(p.Text)
			if generic != p.Expected.Generic {
				t.Fatalf("IsGenericPurpose(%q) = (%v, %q), want generic=%v", p.Text, generic, reason, p.Expected.Generic)
			}
			if p.Expected.Generic && p.Expected.Reason != "" && reason != p.Expected.Reason {
				t.Fatalf("IsGenericPurpose(%q) reason = %q, want %q", p.Text, reason, p.Expected.Reason)
			}
			if p.Expected.LocationSuffix {
				cleaned, stripped := StripLocationSuffixes(p.Text)
				if !stripped || cleaned == p.Text {
					t.Fatalf("expected location suffix to be stripped from %q, got %q stripped=%v", p.Text, cleaned, stripped)
				}
				if NormalizePurpose(p.Text) != NormalizePurpose(cleaned) {
					t.Fatalf("NormalizePurpose must strip location suffix for %q", p.Text)
				}
			}
			if p.Expected.SampleSuffix {
				norm := NormalizePurpose(p.Text)
				if !strings.Contains(norm, "disabledwhenunavailable") {
					t.Fatalf("sample-specific disabled phrase must not be stripped: %q -> %q", p.Text, norm)
				}
			}
		})
	}

	// Standalone placeholder markers must be flagged as explicit_placeholder.
	for _, text := range []string{"TODO", "TBD", "TBA", "placeholder", "lorem ipsum"} {
		generic, reason := IsGenericPurpose(text)
		if !generic || reason != "explicit_placeholder" {
			t.Fatalf("IsGenericPurpose(%q) = (%v, %q), want (true, explicit_placeholder)", text, generic, reason)
		}
	}

	// All boilerplate purposes together must trigger D3 with exit 12 (and D3 must record every hit).
	var boilerplate []string
	for _, p := range corpus.Purposes {
		if p.Category == "boilerplate" {
			boilerplate = append(boilerplate, p.Text)
		}
	}
	ctrls := make([]agentproto.SemanticV4Control, 0, len(boilerplate))
	for i, text := range boilerplate {
		ctrls = append(ctrls, makeValidControl(t, fmt.Sprintf("el:bp%02d", i+1), "page:tools", fmt.Sprintf("\"Button %d\"", i+1), text))
	}
	doc := makeBaseV4Doc(t, ctrls)
	res := RunHardGates(GateCheckInput{Document: doc})
	if res.ExitCode != exitcode.HardGateBlocked {
		t.Fatalf("boilerplate corpus should block with exit 12, got exit=%d errors=%+v", res.ExitCode, res.Errors)
	}
	if !hasGateCode(res.Errors, agentproto.GateD3VagueOutcome) {
		t.Fatalf("expected GateD3VagueOutcome for boilerplate corpus, got %+v", res.Errors)
	}
	if res.Degas.D3.Passed || res.Degas.D3.GenericCount != len(boilerplate) {
		t.Fatalf("expected D3 to flag all %d boilerplate purposes, got %+v", len(boilerplate), res.Degas.D3)
	}

	// Normal purposes (English + location suffix + disabled phrase) must all pass D3 cleanly.
	var normalControls []DegasControl
	for _, p := range corpus.Purposes {
		if p.Expected.Generic {
			continue
		}
		normalControls = append(normalControls, DegasControl{ElementID: p.ID, Purpose: p.Text})
	}
	normalRes := CheckGenericPurposes(normalControls)
	if !normalRes.Passed || normalRes.GenericCount != 0 {
		t.Fatalf("non-generic corpus purposes must not be flagged: %+v", normalRes)
	}

	// Short sample groups (10/20/33) must pass, tolerate a single hit, and block on >=2 hits.
	for _, g := range corpus.PurposeGroups.ShortSampleGroups {
		g := g
		t.Run(g.ID, func(t *testing.T) {
			if len(g.Items) != g.Size {
				t.Fatalf("group %s size=%d but items=%d", g.ID, g.Size, len(g.Items))
			}
			makeControls := func(items []string) []DegasControl {
				out := make([]DegasControl, 0, len(items))
				for i, item := range items {
					out = append(out, DegasControl{ElementID: fmt.Sprintf("el:%s_%02d", g.ID, i+1), Purpose: item})
				}
				return out
			}
			clean := CheckGenericPurposes(makeControls(g.Items))
			if !clean.Passed || clean.GenericCount != 0 {
				t.Fatalf("short group %s must pass: %+v", g.ID, clean)
			}

			oneHit := append([]string(nil), g.Items...)
			oneHit[len(oneHit)-1] = "TODO"
			oneRes := CheckGenericPurposes(makeControls(oneHit))
			if !oneRes.Passed || oneRes.GenericCount != 1 {
				t.Fatalf("short group %s must tolerate a single hit: %+v", g.ID, oneRes)
			}

			twoHits := append([]string(nil), g.Items...)
			twoHits[len(twoHits)-1] = "TODO"
			twoHits[len(twoHits)-2] = "TBD"
			twoRes := CheckGenericPurposes(makeControls(twoHits))
			if twoRes.Passed || twoRes.GenericCount != 2 {
				t.Fatalf("short group %s must block on >=2 hits: %+v", g.ID, twoRes)
			}
		})
	}

	// Label-copy detection: purpose identical to the control title/label is generic.
	copyRes := CheckGenericPurposes([]DegasControl{
		{ElementID: "el:c1", Title: `"Save"`, Purpose: "Save"},
		{ElementID: "el:c2", Title: `"Delete"`, Purpose: "Delete"},
	})
	if copyRes.GenericCount != 2 {
		t.Fatalf("expected both label-copy purposes flagged, got %+v", copyRes)
	}
}

func TestGateCorpusRoutes(t *testing.T) {
	corpus := loadGateCorpus(t)
	stems := []string{"UserList", "AdminHeader", "UserCard"}
	for _, r := range corpus.Routes {
		r := r
		t.Run(r.ID+"_"+r.Category, func(t *testing.T) {
			page := agentproto.SemanticPage{
				Key:    "page:corpus",
				PageID: "page:corpus",
				Name:   "Corpus",
				Paths:  []string{r.Route},
			}
			errs := CheckPageRoutes([]agentproto.SemanticPage{page}, nil, stems, nil)
			gotValid := len(errs) == 0
			if gotValid != r.ExpectedValid {
				t.Fatalf("route %q valid=%v, want %v (errs=%+v)", r.Route, gotValid, r.ExpectedValid, errs)
			}
			if !r.ExpectedValid && !hasGateCode(errs, agentproto.GateH1FakeRoute) {
				t.Fatalf("route %q must fail with GateH1FakeRoute, got %+v", r.Route, errs)
			}
		})
	}

	// With routeDirs present, unsupported component stems are still rejected.
	badPage := agentproto.SemanticPage{Key: "page:tools", PageID: "page:tools", Name: "Tools", Paths: []string{"/ToolCard"}}
	errs := CheckPageRoutes([]agentproto.SemanticPage{badPage}, nil, []string{"ToolCard"}, []string{"tools"})
	if len(errs) == 0 || !hasGateCode(errs, agentproto.GateH1FakeRoute) {
		t.Fatalf("expected component stem route to be rejected when routeDirs exist, got %+v", errs)
	}
}

func TestGateCorpusPaths(t *testing.T) {
	corpus := loadGateCorpus(t)
	for _, p := range corpus.Paths {
		p := p
		t.Run(p.ID+"_"+p.Case, func(t *testing.T) {
			root := p.Root
			target := p.Target
			if p.Symlink != nil {
				base := t.TempDir()
				appDir := filepath.Join(base, "app")
				publicDir := filepath.Join(base, "public")
				outsideDir := filepath.Join(base, "outside")
				repl := func(s string) string {
					s = strings.ReplaceAll(s, "C:/Work/App", filepath.ToSlash(appDir))
					s = strings.ReplaceAll(s, "C:/Users/Public", filepath.ToSlash(publicDir))
					s = strings.ReplaceAll(s, "C:/Work/Outside", filepath.ToSlash(outsideDir))
					return s
				}
				root = repl(p.Root)
				target = repl(p.Target)
				linkPath := filepath.FromSlash(repl(p.Symlink.Path))
				linkTarget := filepath.FromSlash(repl(p.Symlink.Target))
				if err := os.MkdirAll(appDir, 0o755); err != nil {
					t.Fatal(err)
				}
				if p.Case == "symlink_escape" {
					if err := os.MkdirAll(linkTarget, 0o755); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.MkdirAll(filepath.Dir(linkPath), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(linkTarget, linkPath); err != nil {
					t.Fatalf("create symlink %s -> %s: %v", linkPath, linkTarget, err)
				}
			}
			_, allowed := ResolveUnderRoot(root, target)
			if allowed != p.ExpectedAllowed {
				t.Fatalf("ResolveUnderRoot(%q, %q) allowed=%v, want %v", root, target, allowed, p.ExpectedAllowed)
			}
		})
	}

	// Positive controls: relative and absolute targets inside a real root are allowed.
	base := t.TempDir()
	resolved, ok := ResolveUnderRoot(base, "src/app.tsx")
	if !ok || !strings.HasSuffix(filepath.ToSlash(resolved), "/src/app.tsx") {
		t.Fatalf("expected relative target under root to resolve, got (%q, %v)", resolved, ok)
	}
	absInside := filepath.Join(base, "src", "app.tsx")
	if _, ok := ResolveUnderRoot(base, absInside); !ok {
		t.Fatalf("expected absolute target under root to resolve: %q", absInside)
	}
}

func TestPathGuardCacheConcurrentAndReusable(t *testing.T) {
	base := t.TempDir()
	readonlyDir := filepath.Join(base, "ro")
	writableDir := filepath.Join(base, "work")
	for _, d := range []string{readonlyDir, writableDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	guard := NewPathGuard([]string{readonlyDir}, []string{writableDir}, nil, "cache-test")
	okTarget := filepath.Join(writableDir, "artifact.json")
	badTarget := filepath.Join(readonlyDir, "artifact.json")

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := guard.CheckWrite(okTarget, "ok"); err != nil {
				t.Errorf("expected writable target allowed: %v", err)
			}
			if err := guard.CheckWrite(badTarget, "bad"); err == nil {
				t.Errorf("expected readonly target blocked")
			}
		}()
	}
	wg.Wait()

	guard.cacheMu.RLock()
	before := len(guard.cache)
	guard.cacheMu.RUnlock()
	if err := guard.CheckWrite(okTarget, "ok"); err != nil {
		t.Fatalf("repeat writable check failed: %v", err)
	}
	if err := guard.CheckWrite(badTarget, "bad"); err == nil {
		t.Fatalf("repeat readonly check must stay blocked")
	}
	guard.cacheMu.RLock()
	after := len(guard.cache)
	guard.cacheMu.RUnlock()
	if after != before {
		t.Fatalf("repeated checks should hit cache: entries before=%d after=%d", before, after)
	}
}
