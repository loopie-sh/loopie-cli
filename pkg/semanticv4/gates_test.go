package semanticv4

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/assets"
	"github.com/loopie/cli/pkg/evidence"
	"github.com/loopie/cli/pkg/exitcode"
)

func makeBaseV4Doc(t *testing.T, controls []agentproto.SemanticV4Control) *agentproto.SemanticV4Document {
	t.Helper()
	if controls == nil {
		controls = []agentproto.SemanticV4Control{makeValidControl(t, "el:base1", "page:tools", "\"Save\"", "Save the draft locally and close the editor")}
	}
	return &agentproto.SemanticV4Document{
		VersionContentLock: evidence.NewVersionContentLock(agentproto.SchemaVersionV4, "sha256:tree-2c-001"),
		AppID:              "loopie-web",
		GeneratedBy:        "loopie-go-" + EngineVersion,
		GeneratedAt:        "2026-12-07T00:00:00Z",
		ConservationLedger: evidence.ConservationLedger{
			Participating: len(controls),
			Expected:      len(controls),
			Processed:     len(controls),
			SilentSkipped: 0,
		},
		ProductProfile: agentproto.ProductProfile{
			AppType:        "internal_tool_hub",
			TargetAudience: "operations and engineering teams",
			CoreValueProp:  "discover, pin, and run internal productivity tools",
			AhaMoment:      "pinning a frequently used tool to the top of the workspace",
		},
		CoreTasks: []agentproto.CoreTaskItem{
			{TaskID: "task:pin", Name: "Pin tool", Steps: []string{"open tools", "click pin"}},
		},
		Pages: []agentproto.SemanticPage{
			{
				Key:         "page:tools",
				PageID:      "page:tools",
				Name:        "Tools",
				Paths:       []string{"/tools", "/tools/:slug"},
				UserNeed:    "Browse internal tools by group and open favorites",
				Description: "Browse enabled tools by group, pin favorites from the top corner of each card and narrow results using the filter bar",
			},
		},
		Controls: controls,
	}
}

func makeValidControl(t *testing.T, id, pageID, title, purpose string) agentproto.SemanticV4Control {
	t.Helper()
	sid, err := assets.CreateShortID("ctrl:"+id, nil)
	if err != nil {
		t.Fatalf("CreateShortID failed: %v", err)
	}
	return agentproto.SemanticV4Control{
		SemanticControl: agentproto.SemanticControl{
			EvidenceID: id,
			ElementID:  id,
			PageKey:    pageID,
			PageID:     pageID,
			Title:      title,
			Purpose:    purpose,
			Kind:       "button",
		},
		ThreeEvidence: evidence.StaticThreeEvidence{
			ClickBinding:       evidence.EvidenceStateConfirmed,
			InteractiveRole:    evidence.EvidenceStateConfirmed,
			KeyboardFocusable:  evidence.EvidenceStateConfirmed,
			BubblingContainer:  false,
			StaticStatus:       evidence.StaticStatusConfirmedInteractive,
			NeedsRuntimeVerify: false,
		},
		Locator: evidence.PenetrationLocator{
			LoopieID:    sid,
			LocatorType: evidence.LocatorTypeLoopieID,
		},
	}
}

func hasGateCode(errs []agentproto.ValidationError, code agentproto.HardGateCode) bool {
	for _, e := range errs {
		if e.Code == string(code) {
			return true
		}
	}
	return false
}

func assertApplyBlockedNoWrite(t *testing.T, opts ApplySemanticsOptions, wantCode agentproto.HardGateCode, wantExit int) ApplySemanticsResult {
	t.Helper()
	tmpDir := t.TempDir()
	target := filepath.Join(tmpDir, "semantics.json")
	if opts.TargetPath == "" {
		opts.TargetPath = target
	}
	res := ApplySemantics(opts)
	if res.Written {
		t.Fatalf("expected Written=false on gate failure, got true")
	}
	if res.ExitCode != wantExit {
		t.Fatalf("ExitCode = %d, want %d (errors=%+v, err=%v)", res.ExitCode, wantExit, res.GateResult.Errors, res.Err)
	}
	if wantCode != "" && !hasGateCode(res.GateResult.Errors, wantCode) {
		t.Fatalf("expected gate code %s, got errors: %+v", wantCode, res.GateResult.Errors)
	}
	if opts.TargetPath == target {
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatalf("target file must not be written when gate fails")
		}
	}
	return res
}

func assertApplyPassesAndWrites(t *testing.T, in GateCheckInput) ApplySemanticsResult {
	t.Helper()
	tmpDir := t.TempDir()
	target := filepath.Join(tmpDir, "semantics.json")
	guard := NewPathGuard(nil, []string{tmpDir}, nil, "test-2c")

	res := ApplySemantics(ApplySemanticsOptions{
		TargetPath: target,
		Guard:      guard,
		GateInput:  in,
	})
	if !res.Written || res.ExitCode != exitcode.ExitSuccess || !res.GateResult.Passed || len(res.GateResult.Errors) != 0 {
		t.Fatalf("expected positive case to pass and write (exit 0), got exit=%d written=%v errs=%+v err=%v",
			res.ExitCode, res.Written, res.GateResult.Errors, res.Err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("expected target file to exist after positive apply: %v", err)
	}
	return res
}

// Adversarial Cases #1-#20 aligned with blueprint_2C.md §4 (with fixtures cross-checked against adversarial_fixtures_2C.json).

func TestAdversarial01_D1_TemplateMassProduction(t *testing.T) {
	labels := []string{
		"Save", "Cancel", "Delete", "Copy", "Paste", "Pin", "Favorite", "Download", "Upload", "Share",
		"Refresh", "Filter", "Sort", "Back", "Next", "Previous", "Submit", "Retry", "Close", "Expand",
		"Collapse", "Select All", "Clear", "Export", "Import",
	}
	t.Run("negative", func(t *testing.T) {
		ctrls := make([]agentproto.SemanticV4Control, 0, len(labels))
		for i, lbl := range labels {
			ctrls = append(ctrls, makeValidControl(t,
				fmt.Sprintf("el:d1n%02d", i+1), "page:tools",
				fmt.Sprintf("%q", lbl),
				fmt.Sprintf("Clicks %q button to trigger the action (at top row %d)", lbl, i+1),
			))
		}
		doc := makeBaseV4Doc(t, ctrls)
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{Document: doc},
		}, agentproto.GateD1GenericFluff, exitcode.HardGateBlocked)
	})

	t.Run("positive", func(t *testing.T) {
		purposes := []string{
			"Save the draft locally and close the editor",
			"Discard unsaved changes and return to the tool list",
			"Remove the selected favorite and hide its card",
			"Copy a share link to the clipboard and show confirmation",
			"Paste configuration from the clipboard and highlight differences",
			"Move the tool to the top and preserve its position on reload",
			"Add the tool to favorites and increment the saved count",
			"Package tool settings as a zip and start the download",
			"Load local settings and overwrite current parameters",
			"Generate a seven-day share code and open sharing",
			"Refresh tool status and update its timestamp",
			"Filter out disabled tools",
			"Sort cards by most recent use",
			"Return to the parent group and preserve scroll position",
			"Validate required fields and open parameter settings",
			"Go back one step without losing parameters",
			"Start the tool and navigate to task details",
			"Rerun the failed task and replace its failure record",
			"Close the details drawer and restore list width",
			"Expand all tool cards in the group",
			"Collapse the group to its heading",
			"Select all tools on this page and update the selection count",
			"Remove selected tools and reset the batch toolbar",
			"Export selected tool descriptions as a Markdown file",
			"Import external tools into local groups",
		}
		ctrls := make([]agentproto.SemanticV4Control, 0, len(labels))
		for i, lbl := range labels {
			ctrls = append(ctrls, makeValidControl(t,
				fmt.Sprintf("el:d1p%02d", i+1), "page:tools",
				fmt.Sprintf("\"%s\"", lbl), purposes[i],
			))
		}
		doc := makeBaseV4Doc(t, ctrls)
		assertApplyPassesAndWrites(t, GateCheckInput{Document: doc})
	})
}

func TestAdversarial02_D2_QuotedComponentSymbols(t *testing.T) {
	ctx := DegasContext{
		SourceSymbols: map[string]bool{"SaveTrigger": true, "usePinnedTools": true},
		VisibleCorpus: []string{"Save", "Favorite", "Pin", "Cancel", "iPhone"},
	}

	t.Run("negative_source_symbol_and_component_suffix", func(t *testing.T) {
		ctrls := []agentproto.SemanticV4Control{
			makeValidControl(t, "el:d2n1", "page:tools", `"SaveTrigger" button`, "Saves the current draft to local storage and closes the editor"),
			makeValidControl(t, "el:d2n2", "page:tools", `"UserCardItem" card`, "Opens the member detail drawer showing role permissions"),
		}
		doc := makeBaseV4Doc(t, ctrls)
		res := assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{Document: doc, DegasCtx: ctx},
		}, agentproto.GateD1GenericFluff, exitcode.HardGateBlocked)
		if res.GateResult.Degas.D2.Passed || res.GateResult.Degas.D2.HitCount != 2 {
			t.Fatalf("expected D2 sub-code to record 2 hits, got %+v", res.GateResult.Degas.D2)
		}
	})

	t.Run("positive_visible_text_and_brand_camel", func(t *testing.T) {
		ctrls := []agentproto.SemanticV4Control{
			makeValidControl(t, "el:d2p1", "page:tools", "\"Save\"", "Save the draft locally and close the editor"),
			makeValidControl(t, "el:d2p2", "page:tools", "\"iPhone\" client download", "Open the mobile download page"),
		}
		doc := makeBaseV4Doc(t, ctrls)
		assertApplyPassesAndWrites(t, GateCheckInput{Document: doc, DegasCtx: ctx})
	})
}

func TestAdversarial03_D3_VagueGenericPurposes(t *testing.T) {
	t.Run("negative", func(t *testing.T) {
		ctrls := []agentproto.SemanticV4Control{
			makeValidControl(t, "el:d3n1", "page:tools", `"Feature"`, "corresponding feature"),
			makeValidControl(t, "el:d3n2", "page:tools", `"Item"`, "action bound to this item"),
			makeValidControl(t, "el:d3n3", "page:tools", `"Execute"`, "Click this button to perform the action"),
		}
		doc := makeBaseV4Doc(t, ctrls)
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{Document: doc},
		}, agentproto.GateD3VagueOutcome, exitcode.HardGateBlocked)
	})

	t.Run("positive", func(t *testing.T) {
		ctrls := []agentproto.SemanticV4Control{
			makeValidControl(t, "el:d3p1", "page:tools", "\"Favorite\"", "Pin the tool in \"My favorites\" and click again to remove it"),
		}
		doc := makeBaseV4Doc(t, ctrls)
		assertApplyPassesAndWrites(t, GateCheckInput{Document: doc})
	})
}

func TestAdversarial04_H1_FakeRoutes(t *testing.T) {
	t.Run("negative", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		doc.Pages[0].Paths = []string{"src/app/tools/page.tsx", "/_authenticated/dashboard", "/dashboard/index", "/ToolCard"}
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{
				Document:                doc,
				InventoryComponentStems: []string{"ToolCard"},
				RouteDirs:               []string{"dashboard", "tools"},
			},
		}, agentproto.GateH1FakeRoute, exitcode.HardGateBlocked)
	})

	t.Run("positive", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		doc.Pages[0].Paths = []string{"/tools", "/tools/:slug"}
		assertApplyPassesAndWrites(t, GateCheckInput{
			Document:                doc,
			InventoryComponentStems: []string{"ToolCard"},
			RouteDirs:               []string{"tools"},
		})
	})
}

func TestAdversarial05_H1_FakeFilePathAndEvidenceDrift(t *testing.T) {
	projRoot := t.TempDir()
	relPath := "src/app/tools/page.tsx"
	fullPath := filepath.Join(projRoot, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "import { useState } from \"react\";\n\nexport default function ToolsPage() {\n  const [pinned, setPinned] = useState(false);\n  return (\n    <main>\n      <button onClick={() => setPinned(true)}>Pin</button>\n    </main>\n  );\n}\n"
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	validSHA := DigestBytes([]byte(content))

	t.Run("negative_outside_root_bad_sha_and_wrong_window", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		res := assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{
				Document:    doc,
				ProjectRoot: projRoot,
				EvidenceSources: []SourceEvidenceRef{
					{EvidenceID: "ev:escape", Path: "../secret.ts", StartLine: 1, EndLine: 1, Snippet: "secret"},
					{EvidenceID: "ev:hash", Path: relPath, SHA256: strings.Repeat("0", 64), StartLine: 7, EndLine: 7, Snippet: "<button onClick={() => setPinned(true)}>Pin</button>"},
					{EvidenceID: "ev:window", Path: relPath, SHA256: validSHA, StartLine: 1, EndLine: 2, Snippet: "<button onClick={() => setPinned(true)}>Pin</button>"},
				},
			},
		}, agentproto.GateH1FakeFilePath, exitcode.HardGateBlocked)
		if !hasGateCode(res.GateResult.Errors, agentproto.GateH1EvidenceTruth) {
			t.Fatalf("expected GateH1EvidenceTruth as well, got %+v", res.GateResult.Errors)
		}
	})

	t.Run("positive", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		assertApplyPassesAndWrites(t, GateCheckInput{
			Document:    doc,
			ProjectRoot: projRoot,
			EvidenceSources: []SourceEvidenceRef{
				{EvidenceID: "ev:ok", Path: relPath, SHA256: validSHA, StartLine: 7, EndLine: 7, Snippet: "<button onClick={() => setPinned(true)}>Pin</button>"},
			},
		})
	})
}

func TestAdversarial06_H2_ReadQueueIncomplete(t *testing.T) {
	t.Run("negative", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		rq := &ReadQueue{
			DiscoveredFiles: []string{"src/app/tools/page.tsx", "src/components/SaveTrigger.tsx", "src/app/tools/dashboard.tsx"},
			DiscoveredPages: []string{"page:tools", "page:dashboard"},
			Files: []ReadQueueFile{
				{Path: "src/app/tools/page.tsx", Status: "read"},
				{Path: "src/components/SaveTrigger.tsx", Status: "pending"},
			},
			Pages: []ReadQueuePage{
				{PageID: "page:tools", Status: "excluded", Reason: ""},
			},
		}
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{Document: doc, ReadQueue: rq},
		}, agentproto.GateH2ReadQueueIncomplete, exitcode.HardGateBlocked)
	})

	t.Run("positive", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		rq := &ReadQueue{
			DiscoveredFiles: []string{"src/app/tools/page.tsx", "src/components/SaveTrigger.tsx"},
			DiscoveredPages: []string{"page:tools"},
			Files: []ReadQueueFile{
				{Path: "src/app/tools/page.tsx", Status: "read"},
				{Path: "src/components/SaveTrigger.tsx", Status: "excluded", Reason: "Static wrapper, interactions handled by  page:tools"},
			},
			Pages: []ReadQueuePage{
				{PageID: "page:tools", Status: "read"},
			},
		}
		assertApplyPassesAndWrites(t, GateCheckInput{Document: doc, ReadQueue: rq})
	})
}

func TestAdversarial07_H3_PageCoverageMissing(t *testing.T) {
	t.Run("negative", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		doc.Pages[0].Description = "Tools"
		doc.Controls[0].PageKey = "page:missing"
		doc.Controls[0].PageID = "page:missing"
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{Document: doc},
		}, agentproto.GateH3PageCoverage, exitcode.HardGateBlocked)
	})

	t.Run("positive", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		assertApplyPassesAndWrites(t, GateCheckInput{Document: doc})
	})
}

func TestAdversarial08_H4_PurposeMissing(t *testing.T) {
	t.Run("negative", func(t *testing.T) {
		ctrls := []agentproto.SemanticV4Control{
			makeValidControl(t, "el:d8n1", "page:tools", "\"Save\"", ""),
		}
		doc := makeBaseV4Doc(t, ctrls)
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{Document: doc},
		}, agentproto.GateH4PurposeQuality, exitcode.HardGateBlocked)
	})

	t.Run("positive_with_purpose_and_structured_unknown", func(t *testing.T) {
		c1 := makeValidControl(t, "el:d8p1", "page:tools", "\"Save\"", "Save the draft locally and close the editor")
		c2 := makeValidControl(t, "el:d8p2", "page:tools", "\"Unknown favorite icon\"", "")
		c2.Unknown = "Missing screenshot after clicking, unable to confirm favorite status"
		doc := makeBaseV4Doc(t, []agentproto.SemanticV4Control{c1, c2})
		assertApplyPassesAndWrites(t, GateCheckInput{
			Document: doc,
			ControlMeta: map[string]ControlGateMeta{
				"el:d8p1": {PurposeStatus: "declared", RuntimeStatus: "not_checked", InitialVisibility: "unknown"},
				"el:d8p2": {PurposeStatus: "declared", RuntimeStatus: "not_checked", InitialVisibility: "unknown"},
			},
		})
	})
}

func TestAdversarial09_H4_AntiParaphrase(t *testing.T) {
	t.Run("negative_location_suffix_ratio_exceeded", func(t *testing.T) {
		ctrls := make([]agentproto.SemanticV4Control, 0, 20)
		for i := 0; i < 20; i++ {
			purpose := fmt.Sprintf("Runs independent workflow %d and updates status record %d", i+1, i+1)
			if i < 10 {
				purpose += fmt.Sprintf(" (located in command-menu component line %d)", 32+i)
			}
			ctrls = append(ctrls, makeValidControl(t, fmt.Sprintf("el:d9n%02d", i+1), "page:tools", fmt.Sprintf("\"Button %d\"", i+1), purpose))
		}
		doc := makeBaseV4Doc(t, ctrls)
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{Document: doc},
		}, agentproto.GateH4AntiParaphrase, exitcode.HardGateBlocked)
	})

	t.Run("positive", func(t *testing.T) {
		ctrls := []agentproto.SemanticV4Control{
			makeValidControl(t, "el:d9p1", "page:tools", "\"Save\"", "Save the current draft and close the editor"),
			makeValidControl(t, "el:d9p2", "page:tools", "\"Cancel\"", "Cancel editing and discard pending changes"),
			makeValidControl(t, "el:d9p3", "page:tools", "\"Export\"", "Export selected tool settings as a zip file"),
		}
		doc := makeBaseV4Doc(t, ctrls)
		assertApplyPassesAndWrites(t, GateCheckInput{Document: doc})
	})
}

func TestAdversarial10_H5_TitleVerbatim(t *testing.T) {
	corpus := []string{"Updates", "Save", "Pin", "Copy link"}

	t.Run("negative_not_in_corpus_and_empty_quotes", func(t *testing.T) {
		ctrls := []agentproto.SemanticV4Control{
			makeValidControl(t, "el:d10n1", "page:tools", `"Refresh Status"`, "Reloads tool runtime status and updates timestamps"),
			makeValidControl(t, "el:d10n2", "page:tools", `""`, "Refreshes the active tool card list"),
		}
		doc := makeBaseV4Doc(t, ctrls)
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{Document: doc, TitleCorpus: corpus},
		}, agentproto.GateH5TitleVerbatim, exitcode.HardGateBlocked)
	})

	t.Run("positive_verbatim_and_unquoted", func(t *testing.T) {
		ctrls := []agentproto.SemanticV4Control{
			makeValidControl(t, "el:d10p1", "page:tools", "\"Updates\"", "Refresh tool status and update its timestamp"),
			makeValidControl(t, "el:d10p2", "page:tools", "Copy button above results", "Copy result text to the clipboard"),
		}
		doc := makeBaseV4Doc(t, ctrls)
		assertApplyPassesAndWrites(t, GateCheckInput{Document: doc, TitleCorpus: corpus})
	})
}

func TestAdversarial11_H6_HighSuspicionUndisposed(t *testing.T) {
	t.Run("negative", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{
				Document: doc,
				EventBindings: []EventBindingRecord{
					{CandidateID: "cand:go", HostTag: "div", StructureAnchor: "<div onclick={go()}>Go</div>", Disposition: "unresolved"},
					{CandidateID: "cand:push", HostTag: "span", StructureAnchor: "<span onClick={() => router.push('/x')}>Open</span>", Disposition: "excluded", ReasonCode: ""},
				},
			},
		}, agentproto.GateH6HighSuspicionUndisposed, exitcode.HardGateBlocked)
	})

	t.Run("positive", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		assertApplyPassesAndWrites(t, GateCheckInput{
			Document: doc,
			EventBindings: []EventBindingRecord{
				{CandidateID: "cand:go", HostTag: "div", StructureAnchor: "<div onclick={go()}>Go</div>", Disposition: "included", ControlID: "el:base1"},
				{
					CandidateID: "cand:push",
					HostTag:     "span",
					Disposition: "excluded",
					ReasonCode:  "out_of_scope",
					ReviewedSources: []SourceEvidenceRef{
						{Path: "src/app/tools/page.tsx", StartLine: 7, EndLine: 7, Snippet: "<span>Open</span>", Grounded: true},
					},
				},
			},
		})
	})
}

// TestAdversarial12_H6_ContainerMerge tests H6_CONTAINER_MERGE.
// Note: R4 Python version container_merge_check treated [DEV-MEASURE] as a non-blocking metric.
// Phase 1 CLI contract (cli_contract_v4_and_lab.md §2.6) makes it a Go hard gate H6_CONTAINER_MERGE(exit code 12).
func TestAdversarial12_H6_ContainerMerge(t *testing.T) {
	t.Run("negative_container_merges_three_buttons", func(t *testing.T) {
		ctrl := makeValidControl(t, "el:d12n1", "page:tools", "\"More actions\"", "Expand the tool card menu")
		ctrl.Kind = "container"
		doc := makeBaseV4Doc(t, []agentproto.SemanticV4Control{ctrl})
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{
				Document: doc,
				ControlMeta: map[string]ControlGateMeta{
					"el:d12n1": {
						StructureAnchor: `<div class="menu">`,
						NodeSnippet:     `<div class="menu"><button>Save</button><button>Save as</button><button>Export</button></div>`,
					},
				},
			},
		}, agentproto.GateH6ContainerMerge, exitcode.HardGateBlocked)
	})

	t.Run("positive_independent_buttons", func(t *testing.T) {
		ctrls := []agentproto.SemanticV4Control{
			makeValidControl(t, "el:d12p1", "page:tools", "\"Save\"", "Save the draft locally"),
			makeValidControl(t, "el:d12p2", "page:tools", "\"Save as\"", "Copy the current selection"),
			makeValidControl(t, "el:d12p3", "page:tools", "\"Export\"", "Export tool settings as a zip file"),
		}
		doc := makeBaseV4Doc(t, ctrls)
		assertApplyPassesAndWrites(t, GateCheckInput{
			Document: doc,
			ControlMeta: map[string]ControlGateMeta{
				"el:d12p1": {StructureAnchor: "<button onClick={save}>Save</button>", NodeSnippet: "<button onClick={save}>Save</button>"},
				"el:d12p2": {StructureAnchor: "<button onClick={saveAs}>Save as</button>", NodeSnippet: "<button onClick={saveAs}>Save as</button>"},
				"el:d12p3": {StructureAnchor: "<button onClick={exportZip}>Export</button>", NodeSnippet: "<button onClick={exportZip}>Export</button>"},
			},
		})
	})
}

func TestAdversarial13_ConservationImbalance(t *testing.T) {
	t.Run("negative_silent_skipped_nonzero", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		doc.ConservationLedger = evidence.ConservationLedger{
			Participating: 30, Expected: 30, Processed: 29, SilentSkipped: 1,
		}
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{Document: doc},
		}, agentproto.GateConservationImbalance, exitcode.ConservationImbalance)
	})

	t.Run("negative_equation_imbalance", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		doc.ConservationLedger = evidence.ConservationLedger{
			Participating: 30, Expected: 30, Processed: 28, SilentSkipped: 0,
		}
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{Document: doc},
		}, agentproto.GateConservationImbalance, exitcode.ConservationImbalance)
	})

	t.Run("positive", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		doc.ConservationLedger = evidence.ConservationLedger{
			Participating: 30, Expected: 30, Processed: 30, SilentSkipped: 0,
		}
		assertApplyPassesAndWrites(t, GateCheckInput{Document: doc})
	})
}

func TestAdversarial14_DictAndVersionDrift(t *testing.T) {
	t.Run("negative_dict_drift_exit_11", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		doc.DictVersion = "r5-dict-old"
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{Document: doc},
		}, agentproto.GateDictVersionDrift, exitcode.DictVersionDrift)
	})

	t.Run("negative_schema_v3_exit_12", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		doc.SchemaVersion = "3.0.0"
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{Document: doc},
		}, agentproto.GateH7SchemaContract, exitcode.HardGateBlocked)
	})

	t.Run("negative_source_tree_hash_drift_exit_11", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{
				Document:               doc,
				ExpectedSourceTreeHash: "sha256:different-tree-hash",
			},
		}, agentproto.GateDictVersionDrift, exitcode.DictVersionDrift)
	})

	t.Run("positive", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		assertApplyPassesAndWrites(t, GateCheckInput{
			Document:               doc,
			ExpectedSourceTreeHash: doc.SourceTreeHash,
		})
	})
}

func TestAdversarial15_PathGuardWriteGateExit13(t *testing.T) {
	base := t.TempDir()
	roDir := filepath.Join(base, "readonly")
	workDir := filepath.Join(base, "work")
	tempA := filepath.Join(base, "a")
	tempAB := filepath.Join(base, "ab")
	for _, d := range []string{roDir, workDir, tempA, tempAB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	guard := NewPathGuard([]string{roDir}, []string{workDir}, []string{tempA}, "2c-write-gate")
	doc := makeBaseV4Doc(t, nil)

	t.Run("negative_readonly_and_prefix_confusion_exit_13", func(t *testing.T) {
		for _, target := range []string{
			filepath.Join(roDir, "semantics.json"),
			filepath.Join(tempAB, "semantics.json"),
			filepath.Join(workDir, "..", "..", "etc", "passwd"),
		} {
			res := ApplySemantics(ApplySemanticsOptions{
				TargetPath: target,
				Guard:      guard,
				GateInput:  GateCheckInput{Document: doc},
			})
			if res.Written || res.ExitCode != exitcode.WriteGuardBlocked || !IsPathSandboxError(res.Err) {
				t.Fatalf("target %q: expected exit 13 PathSandboxError without write, got exit=%d written=%v err=%v",
					target, res.ExitCode, res.Written, res.Err)
			}
		}
	})

	t.Run("positive_writable_root", func(t *testing.T) {
		target := filepath.Join(workDir, "semantics.json")
		res := ApplySemantics(ApplySemanticsOptions{
			TargetPath: target,
			Guard:      guard,
			GateInput:  GateCheckInput{Document: doc},
		})
		if !res.Written || res.ExitCode != exitcode.ExitSuccess {
			t.Fatalf("expected writable root to succeed with exit 0, got exit=%d written=%v err=%v", res.ExitCode, res.Written, res.Err)
		}
	})
}

func TestAdversarial17_IdentityStabilityAndHandlerChange(t *testing.T) {
	baseAnchor := StructureAnchor(`<button onClick={copy}>Copy</button>`)
	textAnchor := StructureAnchor(`<button onClick={copy}>Copy link</button>`)
	handlerAnchor := StructureAnchor(`<button onClick={paste}>Copy</button>`)

	idBefore, err := ElementID(NaturalKey{ProjectID: "proj", Route: "/tools", Path: "src/app/tools/page.tsx", Kind: "button", StructureAnchor: baseAnchor, Ordinal: 1})
	if err != nil {
		t.Fatal(err)
	}
	idAfterText, err := ElementID(NaturalKey{ProjectID: "proj", Route: "/tools", Path: "src/app/tools/page.tsx", Kind: "button", StructureAnchor: textAnchor, Ordinal: 1})
	if err != nil {
		t.Fatal(err)
	}
	idAfterHandler, err := ElementID(NaturalKey{ProjectID: "proj", Route: "/tools", Path: "src/app/tools/page.tsx", Kind: "button", StructureAnchor: handlerAnchor, Ordinal: 1})
	if err != nil {
		t.Fatal(err)
	}

	if idBefore != idAfterText {
		t.Fatalf("display text edit must not re-mint element_id: %s != %s", idBefore, idAfterText)
	}
	if idBefore == idAfterHandler {
		t.Fatalf("handler change must re-mint element_id, but both were %s", idBefore)
	}
}

func TestAdversarial19_CrossLanguageShortIDSafety(t *testing.T) {
	// Negative: multi-key map is forbidden to avoid Go map sort-order vs JS insertion-order drift.
	if _, err := CreateSafeShortID(map[string]any{"b": 2, "a": 1}, nil); err == nil {
		t.Fatalf("expected CreateSafeShortID to reject multi-key map")
	}

	// Positive: fixed-field struct produces valid deterministic sl_ short ID.
	type fixedIdentity struct {
		Name string `json:"name"`
		Role string `json:"role"`
	}
	sid, err := CreateSafeShortID(fixedIdentity{Name: "Save<&>", Role: "button"}, nil)
	if err != nil || !IsValidShortID(sid) {
		t.Fatalf("expected valid sl_ short ID, got %q err=%v", sid, err)
	}
}

func TestH7Hardening(t *testing.T) {
	t.Run("H7 dangling runtime_verify_queue and bubbling_container mutex", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		doc.Controls[0].ThreeEvidence.BubblingContainer = true
		doc.Controls[0].ThreeEvidence.StaticStatus = evidence.StaticStatusConfirmedInteractive
		res := assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{
				Document:           doc,
				RuntimeVerifyQueue: []string{"el:dangling_999"},
			},
		}, agentproto.GateH7SchemaContract, exitcode.HardGateBlocked)
		if len(res.GateResult.Errors) < 2 {
			t.Fatalf("expected both bubbling mutex and dangling queue errors, got %+v", res.GateResult.Errors)
		}
	})

	t.Run("ControlMeta schema validation runs before H4", func(t *testing.T) {
		doc := makeBaseV4Doc(t, nil)
		res := assertApplyBlockedNoWrite(t, ApplySemanticsOptions{
			GateInput: GateCheckInput{
				Document: doc,
				ControlMeta: map[string]ControlGateMeta{
					"el:base1": {PurposeStatus: "bogus", RuntimeStatus: "checked", InitialVisibility: "visible"},
				},
			},
		}, agentproto.GateH7SchemaContract, exitcode.HardGateBlocked)
		if hasGateCode(res.GateResult.Errors, agentproto.GateH4PurposeQuality) {
			t.Fatalf("ControlMeta enum errors must be schema contract errors, not H4 errors: %+v", res.GateResult.Errors)
		}
		if _, exists := res.GateResult.Stats["d4"]; exists {
			t.Fatalf("Stats must not contain removed d4 entry: %+v", res.GateResult.Stats)
		}
	})
}

func TestCheckSourceEvidenceAndH6_UnicodePrefixRuneOffsets(t *testing.T) {
	root := t.TempDir()
	srcRel := "src/UnicodePrefix.tsx"
	srcAbs := filepath.Join(root, filepath.FromSlash(srcRel))
	if err := os.MkdirAll(filepath.Dir(srcAbs), 0o755); err != nil {
		t.Fatal(err)
	}
	// Multi-byte Unicode prefix before the target JSX elements causes UTF-8 byte offsets
	// to diverge sharply from Unicode rune offsets.
	content := "// Multibyte offset alignment fixture: naïve café déjà vu\n" +
		"export function Panel() {\n" +
		"  return (\n" +
		"    <div className=\"menu\">\n" +
		"      <button>Save settings</button>\n" +
		"      <button>Delete settings</button>\n" +
		"    </div>\n" +
		"  );\n" +
		"}\n"
	if err := os.WriteFile(srcAbs, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	sha := DigestBytes([]byte(content))
	ridx := NewRuneIndex(content)

	// 1. CheckSourceEvidence with HasNodeRange using rune offsets (from 2A/2B) must PASS.
	btnSnippet := "<button>Save settings</button>"
	btnByteIdx := strings.Index(content, btnSnippet)
	btnStartRune := ridx.ByteToRune(btnByteIdx)
	btnEndRune := ridx.ByteToRune(btnByteIdx + len(btnSnippet))
	btnLine := ridx.LineAtRune(btnStartRune)

	errs := CheckSourceEvidence(root, []SourceEvidenceRef{
		{
			EvidenceID:   "ev:cn-rune",
			Path:         srcRel,
			SHA256:       sha,
			StartLine:    btnLine,
			EndLine:      btnLine,
			Snippet:      btnSnippet,
			HasNodeRange: true,
			NodeOffset:   btnStartRune,
			NodeEnd:      btnEndRune,
		},
	})
	if len(errs) != 0 {
		t.Fatalf("expected CheckSourceEvidence with Unicode prefix + rune HasNodeRange to pass, got: %+v", errs)
	}

	// 2. CheckH6 container merge reading from disk using rune NodeOffset/NodeEnd must detect the 2 buttons.
	divSnippet := "<div className=\"menu\">\n      <button>Save settings</button>\n      <button>Delete settings</button>\n    </div>"
	divByteIdx := strings.Index(content, divSnippet)
	divStartRune := ridx.ByteToRune(divByteIdx)
	divEndRune := ridx.ByteToRune(divByteIdx + len(divSnippet))

	ctrl := makeValidControl(t, "el:cn-menu", "page:tools", "\"Actions menu\"", "Show edit and delete actions for these settings")
	ctrl.Kind = "container"
	doc := makeBaseV4Doc(t, []agentproto.SemanticV4Control{ctrl})

	h6Errs, _, h6Stats := CheckH6(GateCheckInput{
		Document:    doc,
		ProjectRoot: root,
		ControlMeta: map[string]ControlGateMeta{
			"el:cn-menu": {
				StructureAnchor: `<div className="menu">`,
				SourcePath:      srcRel,
				HasNodeOffset:   true,
				NodeOffset:      divStartRune,
				NodeEnd:         divEndRune,
			},
		},
	})
	if len(h6Errs) == 0 || h6Errs[0].Code != string(agentproto.GateH6ContainerMerge) {
		t.Fatalf("expected CheckH6 to detect H6_CONTAINER_MERGE with Unicode prefix rune offsets, got errs=%+v stats=%+v", h6Errs, h6Stats)
	}
}

func TestApplyLocalizedDescriptionWithVerbatimLabel(t *testing.T) {
	doc := makeBaseV4Doc(t, nil)
	doc.Pages[0].Description = "راجع الأدوات المتاحة ثم حدد الأداة واحفظ إعداداتها."
	doc.Controls[0].Title = `زر "Save"`
	doc.Controls[0].Purpose = "حفظ المسودة المحلية وإغلاق المحرر."
	in := GateCheckInput{Document: doc, TitleCorpus: []string{"Save"}}
	assertApplyPassesAndWrites(t, in)
	doc.Controls[0].Title = `زر "Enregistrer"`
	if len(CheckTitleVerbatim(doc.Controls, in.TitleCorpus)) != 1 {
		t.Fatal("translated source quote must fail H5")
	}
}
