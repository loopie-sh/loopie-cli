package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/loopie/cli/pkg/contextgen"
)

// TestContextBundleExportEmitsSdkV2Contract proves the wired CLI export command
// (not just the library helper) writes the SDK-facing v2 contract shape.
func TestContextBundleExportEmitsSdkV2Contract(t *testing.T) {
	appID := "app_a33_bundle_v2"
	tmpDir, cleanup := setupV4TestWorkspace(t, appID)
	defer cleanup()

	if _, err := captureJSON(t, func() error { return runContextGenerate(contextGenCmd, nil) }); err != nil {
		t.Fatalf("context generate failed: %v", err)
	}
	evPath := filepath.Join(tmpDir, ".loopie", "contexts", appID+".evidence.json")
	idxV3, isV3, err := loadEvidenceIndexV3(evPath)
	if err != nil || !isV3 || idxV3 == nil {
		t.Fatalf("load evidence v3 failed: isV3=%v err=%v", isV3, err)
	}
	docV4 := buildValidV4Doc(appID, idxV3)
	inPath := filepath.Join(tmpDir, "v4-input.json")
	rawV4, _ := json.MarshalIndent(docV4, "", "  ")
	if err := os.WriteFile(inPath, rawV4, 0644); err != nil {
		t.Fatal(err)
	}
	contextApplyFile = inPath
	if _, err := captureJSON(t, func() error { return runContextApply(contextApplyCmd, nil) }); err != nil {
		t.Fatalf("context apply v4 failed: %v", err)
	}

	outPath := filepath.Join(tmpDir, "deploy", "a33.event-contract.json")
	contextExportSource = "bundle"
	contextExportOutput = outPath
	contextExportArchive = false
	contextExportInputFile = ""
	res, err := captureJSON(t, func() error { return runContextExport(contextExportCmd, nil) })
	if err != nil {
		t.Fatalf("context export --source bundle failed: %v", err)
	}
	if res["schema"] != contextgen.EventContractV2Schema || res["schema_version"] != "2" {
		t.Fatalf("export response did not advertise v2 contract: %+v", res)
	}

	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read exported contract: %v", err)
	}
	var contract contextgen.ContractV2
	if err := json.Unmarshal(raw, &contract); err != nil {
		t.Fatalf("exported file is not a v2 contract: %v", err)
	}
	if contract.Schema != contextgen.EventContractV2Schema || len(contract.Pages) == 0 {
		t.Fatalf("unexpected exported contract: %+v", contract)
	}
	allowed := map[string]bool{"test_id": true, "aria_label": true, "text": true, "tag": true, "role": true, "ordinal": true, "object_id": true, "state": true, "scope": true}
	var decoded map[string]interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, p := range decoded["pages"].([]interface{}) {
		for _, b := range p.(map[string]interface{})["bindings"].([]interface{}) {
			for key := range b.(map[string]interface{})["anchor"].(map[string]interface{}) {
				if !allowed[key] {
					t.Fatalf("CLI export emitted illegal anchor key %q (selector/name are forbidden)", key)
				}
			}
		}
	}
	if vErrs := contextgen.ValidateContractV2(&contract); len(vErrs) > 0 {
		t.Fatalf("CLI-exported contract failed strict v2 validation: %+v", vErrs)
	}
}
