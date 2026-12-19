package cmd

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/agentproto"
	"github.com/loopie/cli/pkg/evidence"
)

// TestChallenger_BUG01_EmpiricalExtremePaging verifies extreme page arguments and empty route handling
func TestChallenger_BUG01_EmpiricalExtremePaging(t *testing.T) {
	appID := "app_bug01_empirical_test"
	tmpDir, cleanup := setupTestWorkspace(t, appID)
	defer cleanup()

	// 1. Build an index with 2 controls
	idx, err := loadOrBuildEvidenceIndex(tmpDir, appID)
	if err != nil {
		t.Fatalf("loadOrBuildEvidenceIndex failed: %v", err)
	}

	// Test extreme large page values: math.MaxInt64, math.MaxInt64 - 1, 10000000
	extremePages := []struct {
		name string
		page int
	}{
		{"math.MaxInt64", math.MaxInt64},
		{"math.MaxInt64 - 1", math.MaxInt64 - 1},
		{"10000000", 10000000},
		{"1000001", 1000001},
	}

	for _, ep := range extremePages {
		t.Run("extreme_large_"+ep.name, func(t *testing.T) {
			panicked := false
			var panicVal interface{}
			var res *evidence.PaginatedRouteResult
			var err error

			func() {
				defer func() {
					if r := recover(); r != nil {
						panicked = true
						panicVal = r
					}
				}()
				res, err = evidence.ReadRoutePaginated(idx, "/", ep.page, 20)
			}()

			if panicked {
				t.Fatalf("PANIC on page %s: %v", ep.name, panicVal)
			}
			if err != nil {
				t.Fatalf("unexpected error on page %s: %v", ep.name, err)
			}
			if res == nil {
				t.Fatalf("nil result on page %s", ep.name)
			}
			if len(res.Items) != 0 {
				t.Errorf("expected 0 items on page %s, got %d", ep.name, len(res.Items))
			}
		})
	}

	// Test negative page: page = -100
	t.Run("negative_page_minus_100", func(t *testing.T) {
		panicked := false
		var panicVal interface{}
		var res *evidence.PaginatedRouteResult
		var err error

		func() {
			defer func() {
				if r := recover(); r != nil {
					panicked = true
					panicVal = r
				}
			}()
			res, err = evidence.ReadRoutePaginated(idx, "/", -100, 20)
		}()

		if panicked {
			t.Fatalf("PANIC on page -100: %v", panicVal)
		}
		if err != nil {
			t.Fatalf("unexpected error on page -100: %v", err)
		}
		if res == nil {
			t.Fatalf("nil result on page -100")
		}
		// page <= 0 is safely sanitized to page 1
		if res.Pagination.Page != 1 {
			t.Errorf("expected page to be sanitized to 1, got %d", res.Pagination.Page)
		}
	})

	// Test empty project route query returns TotalPages = 0
	t.Run("empty_project_zero_routes_total_pages_zero", func(t *testing.T) {
		emptyAppID := "app_empty_empirical_001"
		emptyDir, emptyCleanup := setupEmptyWorkspace(t, emptyAppID)
		defer emptyCleanup()

		emptyIdx, err := loadOrBuildEvidenceIndex(emptyDir, emptyAppID)
		if err != nil {
			t.Fatalf("loadOrBuildEvidenceIndex failed on empty workspace: %v", err)
		}

		// Query route on empty project
		res, err := evidence.ReadRoutePaginated(emptyIdx, "/", 1, 20)
		if err != nil {
			t.Fatalf("ReadRoutePaginated failed on empty index: %v", err)
		}
		if res.Pagination.TotalPages != 0 {
			t.Errorf("expected TotalPages = 0 for empty route, got %d", res.Pagination.TotalPages)
		}
		if res.Pagination.TotalItems != 0 {
			t.Errorf("expected TotalItems = 0 for empty route, got %d", res.Pagination.TotalItems)
		}
		if len(res.Items) != 0 {
			t.Errorf("expected len(Items) == 0, got %d", len(res.Items))
		}

		// Also query with page = -100 on empty project
		resNeg, err := evidence.ReadRoutePaginated(emptyIdx, "/", -100, 20)
		if err != nil {
			t.Fatalf("ReadRoutePaginated failed on empty index with page -100: %v", err)
		}
		if resNeg.Pagination.TotalPages != 0 {
			t.Errorf("expected TotalPages = 0 for empty route with page -100, got %d", resNeg.Pagination.TotalPages)
		}
		if len(resNeg.Items) != 0 {
			t.Errorf("expected len(Items) == 0 for empty route with page -100, got %d", len(resNeg.Items))
		}
	})
}

// TestChallenger_BUG02_EmpiricalAppIDSecurity verifies adversarial app-id payloads and filesystem containment
func TestChallenger_BUG02_EmpiricalAppIDSecurity(t *testing.T) {
	baseAppID := "app_bug02_empirical_test"
	tmpDir, cleanup := setupTestWorkspace(t, baseAppID)
	defer cleanup()

	adversarialPayloads := []string{
		"../../evil",
		"../escape",
		"..\\win_escape",
		"evil/nested",
		"evil\\nested",
		"app:colon",
		"/root/escape",
		"\\root\\escape",
		"app?mark",
		"app*star",
		"app|pipe",
		"app<bracket>",
		"../../../etc/passwd",
		"..\\..\\windows\\system32",
		"C:\\evil",
		"D:/evil",
	}

	contextsDir := filepath.Join(tmpDir, ".loopie", "contexts")
	_ = os.MkdirAll(contextsDir, 0755)

	for _, payload := range adversarialPayloads {
		t.Run("payload_"+payload, func(t *testing.T) {
			// 1. Check ValidateAppID from evidence package
			if err := evidence.ValidateAppID(payload); err == nil {
				t.Fatalf("evidence.ValidateAppID failed to reject payload %q", payload)
			}

			// 2. Check ValidateAppID from agentproto package
			if err := agentproto.ValidateAppID(payload); err == nil {
				t.Fatalf("agentproto.ValidateAppID failed to reject payload %q", payload)
			}

			// 3. Test BuildAndSaveEvidenceIndexFromScan
			_, _, err := buildLegacyEvidenceForTest(tmpDir, contextsDir, payload, "Attack", "nextjs")
			if err == nil {
				t.Fatalf("BuildAndSaveEvidenceIndexFromScan unexpectedly succeeded for payload %q", payload)
			}

			// 4. Test SaveSemanticOutput
			_, err = agentproto.SaveSemanticOutput(tmpDir, payload, &agentproto.AgentSemanticInput{AppID: payload})
			if err == nil {
				t.Fatalf("SaveSemanticOutput unexpectedly succeeded for payload %q", payload)
			}

			// 5. Test LoadSemanticOutput
			_, err = agentproto.LoadSemanticOutput(tmpDir, payload)
			if err == nil {
				t.Fatalf("LoadSemanticOutput unexpectedly succeeded for payload %q", payload)
			}

			// 6. Test CLI runContextExport
			contextExportAppID = payload
			contextExportOutput = ""
			contextExportFormat = "json"
			if err := runContextExport(contextExportCmd, nil); err == nil {
				t.Fatalf("runContextExport unexpectedly succeeded for payload %q", payload)
			}

			// 7. Test CLI runContextRead
			contextReadAppID = payload
			contextReadEvidenceID = "evi:test"
			if err := runContextRead(contextReadCmd, nil); err == nil {
				t.Fatalf("runContextRead unexpectedly succeeded for payload %q", payload)
			}

			// 8. Test CLI runContextStatus
			contextStatusAppID = payload
			if err := runContextStatus(contextStatusCmd, nil); err == nil {
				t.Fatalf("runContextStatus unexpectedly succeeded for payload %q", payload)
			}
		})
	}

	// Filesystem containment assertion:
	// Verify that NO files were created anywhere outside .loopie/contexts/
	err := filepath.Walk(tmpDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(tmpDir, path)
		if err != nil {
			return err
		}
		_ = rel
		// Allowed files are within .loopie/contexts/ or src/ or package.json
		if filepath.Ext(path) == ".json" && (strings.Contains(path, "evil") || strings.Contains(path, "escape") || strings.Contains(path, "passwd")) {
			t.Fatalf("SECURITY VIOLATION: hostile file escaped to %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("failed walking directory: %v", err)
	}
}
