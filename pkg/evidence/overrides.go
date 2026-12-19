package evidence

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// LoadOverrides reads and parses the .loopie/overrides.json file
func LoadOverrides(overridesPath string) (*OverrideConfig, error) {
	data, err := os.ReadFile(overridesPath)
	if err != nil {
		return nil, err
	}

	var cfg OverrideConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse overrides file at %s: %w", overridesPath, err)
	}

	return &cfg, nil
}

// ApplyOverrides matches declared gaps against overrides and binds resolved semantics
func ApplyOverrides(index *EvidenceIndex, overridesPath string) ([]FactGapEvidence, error) {
	if index == nil {
		return nil, fmt.Errorf("evidence index is nil")
	}

	cfg, err := LoadOverrides(overridesPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil // No overrides file present is a normal condition
		}
		return nil, err
	}

	var resolved []FactGapEvidence
	now := time.Now().UTC()

	// Map overrides by gap ID and fingerprint
	byGapID := make(map[string]OverrideItem)
	byFingerprint := make(map[string]OverrideItem)

	for _, item := range cfg.Overrides {
		if item.TargetGapID != "" {
			byGapID[item.TargetGapID] = item
		}
		if item.TargetFingerprint != "" {
			byFingerprint[item.TargetFingerprint] = item
		}
	}

	for i := range index.Gaps {
		gap := &index.Gaps[i]
		var matched *OverrideItem

		if item, ok := byGapID[gap.GapID]; ok {
			matched = &item
		} else if item, ok := byFingerprint[gap.ObjectFingerprint]; ok {
			matched = &item
		}

		if matched != nil {
			// Check fingerprint drift if explicit target_fingerprint is set
			if matched.TargetFingerprint != "" && matched.TargetFingerprint != gap.ObjectFingerprint {
				gap.Status = "override_drifted"
				continue
			}

			binding := &OverrideBinding{
				OverrideID:     fmt.Sprintf("ovr_%s_%s", gap.GapID, gap.ObjectFingerprint[:min(8, len(gap.ObjectFingerprint))]),
				Source:         "user_manual_override",
				BoundAt:        now,
				Fingerprint:    gap.ObjectFingerprint,
				ResolvedRole:   matched.ResolvedSemantics.Role,
				ResolvedLabel:  matched.ResolvedSemantics.Label,
				ResolvedAction: matched.ResolvedSemantics.Action,
			}
			if binding.ResolvedRole == "" && matched.ResolvedSemantics.ConversionRole != "" {
				binding.ResolvedRole = matched.ResolvedSemantics.ConversionRole
			}

			gap.OverrideBinding = binding
			gap.Status = "resolved_by_override"
			gap.ContentHash = ComputeContentHash(gap.GapID, string(gap.GapType), gap.SourceLoc, gap.Status, binding.ResolvedRole, binding.ResolvedLabel)

			// Propagate resolved semantics to matching controls
			for cIdx := range index.Controls {
				ctrl := &index.Controls[cIdx]
				if ctrl.SourceLoc == gap.SourceLoc {
					if binding.ResolvedLabel != "" {
						ctrl.StaticText = binding.ResolvedLabel
					}
					if binding.ResolvedRole != "" {
						ctrl.LegacyRoleHint = fmt.Sprintf("override:%s", binding.ResolvedRole)
					}
					ctrl.Status = "verified_positive"
					handler := ""
					if len(ctrl.Handlers) > 0 {
						handler = ctrl.Handlers[0].HandlerExpr
					}
					ctrl.ContentHash = ComputeContentHash(ctrl.EvidenceID, ctrl.SourceLoc, ctrl.Tag, ctrl.StaticText, handler)
				}
			}

			resolved = append(resolved, *gap)
		}
	}

	return resolved, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
