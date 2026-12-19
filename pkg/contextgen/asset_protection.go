package contextgen

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// AssetConflict represents a detected conflict between user-confirmed assets and new scan candidates
type AssetConflict struct {
	AssetID           string      `json:"asset_id"`
	AssetType         string      `json:"asset_type"` // "event", "metric", "override"
	CurrentConfirmed  interface{} `json:"current_confirmed"`
	ProposedCandidate interface{} `json:"proposed_candidate,omitempty"`
	ConflictReason    string      `json:"conflict_reason"`
	Status            string      `json:"status"` // "pending_confirmation"
	DetectedAt        string      `json:"detected_at"`
}

// ConflictReport summarizes unresolved asset conflicts preventing silent overwrites
type ConflictReport struct {
	AppID                  string          `json:"app_id"`
	UpdatedAt              string          `json:"updated_at"`
	HasUnresolvedConflicts bool            `json:"has_unresolved_conflicts"`
	Conflicts              []AssetConflict `json:"conflicts"`
}

// PendingConflictsPath returns the path to .loopie/pending-conflicts.json
func PendingConflictsPath(dir string) string {
	if dir == "" {
		dir = "."
	}
	if filepath.Base(dir) == "contexts" {
		return filepath.Join(filepath.Dir(dir), "pending-conflicts.json")
	}
	return filepath.Join(dir, ".loopie", "pending-conflicts.json")
}

// LoadPendingConflicts loads the conflict report from .loopie/pending-conflicts.json if present
func LoadPendingConflicts(dir string) (*ConflictReport, error) {
	path := PendingConflictsPath(dir)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var report ConflictReport
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, fmt.Errorf("failed to parse conflict report at %s: %w", path, err)
	}
	return &report, nil
}

// SavePendingConflicts writes the conflict report to .loopie/pending-conflicts.json
func SavePendingConflicts(dir string, report *ConflictReport) error {
	if dir == "" {
		dir = "."
	}
	path := PendingConflictsPath(dir)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal conflict report: %w", err)
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}

func isConfirmedEvent(ev EventDefinition) bool {
	st := strings.ToLower(strings.TrimSpace(ev.Status))
	return st == "verified" || st == "installed" || st == "confirmed" || st == "pending_confirmation" || strings.HasPrefix(st, "verified")
}

// ProtectExistingAssets protects confirmed events, metric IDs, and manual overrides against silent overwriting.
// If new scan candidates diverge from confirmed assets, the confirmed asset is preserved, its status is set to
// "pending_confirmation", and an AssetConflict is recorded in .loopie/pending-conflicts.json.
func ProtectExistingAssets(contextsDir, sourceDir, appID string, contract *EventContract) (*ConflictReport, error) {
	if contract == nil {
		return nil, fmt.Errorf("event contract is nil")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	conflicts := make([]AssetConflict, 0)

	// 1. Load existing event contracts
	existingEvents := make(map[string]EventDefinition)

	// Check target context event file
	targetEventPath := filepath.Join(contextsDir, fmt.Sprintf("%s.events.json", appID))
	if data, err := os.ReadFile(targetEventPath); err == nil {
		var prevContract EventContract
		if json.Unmarshal(data, &prevContract) == nil {
			for _, ev := range prevContract.Events {
				existingEvents[ev.EventID] = ev
			}
		}
	}

	// Check .loopie/events.json if exists
	if sourceDir != "" {
		altEventPath := filepath.Join(sourceDir, ".loopie", "events.json")
		if data, err := os.ReadFile(altEventPath); err == nil {
			var altContract EventContract
			if json.Unmarshal(data, &altContract) == nil {
				for _, ev := range altContract.Events {
					if _, exists := existingEvents[ev.EventID]; !exists {
						existingEvents[ev.EventID] = ev
					}
				}
			}
		}
	}

	// Index new candidate events by ID and SourceRef
	newEventsByID := make(map[string]int)
	newEventsBySource := make(map[string]int)
	for i, ev := range contract.Events {
		newEventsByID[ev.EventID] = i
		if ev.SourceRef != "" {
			newEventsBySource[ev.SourceRef] = i
		}
	}

	// Compare existing confirmed events against new candidates
	for prevID, prevEv := range existingEvents {
		if !isConfirmedEvent(prevEv) {
			continue
		}

		idx, foundByID := newEventsByID[prevID]
		if !foundByID && prevEv.SourceRef != "" {
			idx, foundByID = newEventsBySource[prevEv.SourceRef]
		}

		if foundByID {
			cand := contract.Events[idx]

			// Check for conflict / drift
			hasConflict := false
			conflictReason := ""

			// Conflict 1: Page route drifted
			if prevEv.Page != "" && cand.Page != "" && prevEv.Page != cand.Page {
				hasConflict = true
				conflictReason = fmt.Sprintf("event route changed from %q to %q", prevEv.Page, cand.Page)
			}

			// Conflict 2: DOM binding or action fundamentally changed
			if !hasConflict && len(prevEv.Binding.DOMCandidates) > 0 && len(cand.Binding.DOMCandidates) > 0 {
				if prevEv.Binding.DOMCandidates[0] != cand.Binding.DOMCandidates[0] {
					hasConflict = true
					conflictReason = fmt.Sprintf("DOM tag changed from %q to %q", prevEv.Binding.DOMCandidates[0], cand.Binding.DOMCandidates[0])
				}
			}

			// Conflict 3: Semantic role or tags diverged
			if !hasConflict && len(prevEv.SemanticTags) > 0 && len(cand.SemanticTags) > 0 {
				if prevEv.SemanticTags[0] != cand.SemanticTags[0] {
					hasConflict = true
					conflictReason = fmt.Sprintf("semantic role changed from %q to %q", prevEv.SemanticTags[0], cand.SemanticTags[0])
				}
			}

			if hasConflict {
				// Prevent silent overwrite: Preserve existing confirmed definition, mark pending_confirmation
				preserved := prevEv
				preserved.Status = "pending_confirmation"
				contract.Events[idx] = preserved

				conflicts = append(conflicts, AssetConflict{
					AssetID:           prevID,
					AssetType:         "event",
					CurrentConfirmed:  prevEv,
					ProposedCandidate: cand,
					ConflictReason:    conflictReason,
					Status:            "pending_confirmation",
					DetectedAt:        now,
				})
			} else {
				// No destructive conflict: Preserve confirmed status and custom user fields
				cand.Status = prevEv.Status
				if len(prevEv.SuccessEvents) > 0 && len(cand.SuccessEvents) == 0 {
					cand.SuccessEvents = prevEv.SuccessEvents
				}
				if prevEv.Label != "" && (cand.Label == "" || strings.HasPrefix(cand.Label, "btn_")) {
					cand.Label = prevEv.Label
				}
				contract.Events[idx] = cand
			}
		} else {
			// Confirmed event missing in new scan: Do not silently delete! Retain in contract as pending_confirmation
			retained := prevEv
			retained.Status = "pending_confirmation"
			contract.Events = append(contract.Events, retained)

			conflicts = append(conflicts, AssetConflict{
				AssetID:           prevID,
				AssetType:         "event",
				CurrentConfirmed:  prevEv,
				ProposedCandidate: nil,
				ConflictReason:    fmt.Sprintf("confirmed event %q was not detected in new source scan", prevID),
				Status:            "pending_confirmation",
				DetectedAt:        now,
			})
		}
	}

	// 2. Protect confirmed dashboard metrics
	if sourceDir != "" {
		dashPath := filepath.Join(sourceDir, ".loopie", "dashboard.json")
		if dashData, err := os.ReadFile(dashPath); err == nil {
			var dashCfg struct {
				Metrics []struct {
					ID        string `json:"id"`
					Title     string `json:"title"`
					EventName string `json:"event_name"`
					Priority  bool   `json:"priority"`
				} `json:"metrics"`
			}
			if json.Unmarshal(dashData, &dashCfg) == nil {
				// Check that each confirmed metric's event still exists and is not broken
				currentEvents := make(map[string]EventDefinition)
				for _, ev := range contract.Events {
					currentEvents[ev.EventID] = ev
				}

				for _, m := range dashCfg.Metrics {
					if m.EventName != "" {
						ev, exists := currentEvents[m.EventName]
						if !exists {
							conflicts = append(conflicts, AssetConflict{
								AssetID:           m.ID,
								AssetType:         "metric",
								CurrentConfirmed:  m,
								ProposedCandidate: nil,
								ConflictReason:    fmt.Sprintf("dashboard metric %q depends on event %q which is not detected", m.ID, m.EventName),
								Status:            "pending_confirmation",
								DetectedAt:        now,
							})
						} else if ev.Status == "pending_confirmation" {
							conflicts = append(conflicts, AssetConflict{
								AssetID:           m.ID,
								AssetType:         "metric",
								CurrentConfirmed:  m,
								ProposedCandidate: ev,
								ConflictReason:    fmt.Sprintf("dashboard metric %q depends on event %q which has an unresolved conflict", m.ID, m.EventName),
								Status:            "pending_confirmation",
								DetectedAt:        now,
							})
						}
					}
				}
			}
		}

		// 3. Protect manual overrides in .loopie/overrides.json
		overridesPath := filepath.Join(sourceDir, ".loopie", "overrides.json")
		if ovrData, err := os.ReadFile(overridesPath); err == nil {
			var ovrCfg struct {
				Overrides []struct {
					TargetGapID       string `json:"target_gap_id"`
					TargetFingerprint string `json:"target_fingerprint"`
				} `json:"overrides"`
			}
			if json.Unmarshal(ovrData, &ovrCfg) == nil {
				for _, ovr := range ovrCfg.Overrides {
					if ovr.TargetGapID != "" {
						// Look for any existing conflict if gap was drifted
						if strings.HasPrefix(ovr.TargetGapID, "drifted_") {
							conflicts = append(conflicts, AssetConflict{
								AssetID:           ovr.TargetGapID,
								AssetType:         "override",
								CurrentConfirmed:  ovr,
								ProposedCandidate: nil,
								ConflictReason:    fmt.Sprintf("manual override target %q indicates object drift", ovr.TargetGapID),
								Status:            "pending_confirmation",
								DetectedAt:        now,
							})
						}
					}
				}
			}
		}
	}

	report := &ConflictReport{
		AppID:                  appID,
		UpdatedAt:              now,
		HasUnresolvedConflicts: len(conflicts) > 0,
		Conflicts:              conflicts,
	}

	// Persist conflict report:
	// If isolated contextsDir is used (outside sourceDir), write inside contextsDir or its parent.
	// Only write to sourceDir/.loopie if sourceDir/.loopie already exists or has conflicts in normal workflow.
	isIsolated := contextsDir != "" && sourceDir != "" && !strings.HasPrefix(filepath.Clean(contextsDir), filepath.Clean(filepath.Join(sourceDir, ".loopie")))
	if isIsolated {
		if len(conflicts) > 0 {
			contextConflictPath := filepath.Join(contextsDir, fmt.Sprintf("%s.conflicts.json", appID))
			if data, err := json.MarshalIndent(report, "", "  "); err == nil {
				_ = os.WriteFile(contextConflictPath, append(data, '\n'), 0644)
			}
		}
	} else if sourceDir != "" {
		if len(conflicts) > 0 {
			_ = SavePendingConflicts(sourceDir, report)
		} else {
			_ = os.Remove(PendingConflictsPath(sourceDir))
		}
	}

	return report, nil
}

// AppendAssetConflicts appends additional asset conflicts (such as protected user-edited markdown) into pending-conflicts.json.
func AppendAssetConflicts(dir, appID string, extra []AssetConflict) error {
	if len(extra) == 0 || dir == "" {
		return nil
	}
	report, err := LoadPendingConflicts(dir)
	if err != nil || report == nil {
		report = &ConflictReport{
			AppID:     appID,
			UpdatedAt: time.Now().UTC().Format(time.RFC3339),
			Conflicts: []AssetConflict{},
		}
	}
	seen := make(map[string]bool, len(report.Conflicts))
	for _, c := range report.Conflicts {
		seen[c.AssetType+":"+c.AssetID] = true
	}
	for _, c := range extra {
		key := c.AssetType + ":" + c.AssetID
		if !seen[key] {
			report.Conflicts = append(report.Conflicts, c)
			seen[key] = true
		}
	}
	report.HasUnresolvedConflicts = len(report.Conflicts) > 0
	report.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return SavePendingConflicts(dir, report)
}
