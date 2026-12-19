package agentproto

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/loopie/cli/pkg/evidence"
)

// ValidateAppID validates that appID is non-empty and does not contain path traversal characters or invalid path separators
func ValidateAppID(appID string) error {
	return evidence.ValidateAppID(appID)
}

// SaveSemanticOutput serializes and writes AgentSemanticInput to .loopie/contexts/<app_id>.semantic.json
func SaveSemanticOutput(dir string, appID string, input *AgentSemanticInput) (string, error) {
	if dir == "" {
		dir = "."
	}
	appID = strings.TrimSpace(appID)
	if appID == "" {
		if input != nil && strings.TrimSpace(input.AppID) != "" {
			appID = strings.TrimSpace(input.AppID)
		} else {
			return "", fmt.Errorf("app_id cannot be empty")
		}
	}
	if err := ValidateAppID(appID); err != nil {
		return "", err
	}
	if input == nil {
		return "", fmt.Errorf("agent semantic input cannot be nil")
	}

	targetDir := filepath.Join(dir, ".loopie", "contexts")
	targetPath := filepath.Join(targetDir, fmt.Sprintf("%s.semantic.json", appID))
	if err := evidence.ValidateContextTargetPath(targetDir, targetPath, appID); err != nil {
		return "", err
	}
	cleanTarget := filepath.Clean(targetPath)

	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create context directory %s: %w", targetDir, err)
	}

	data, err := json.MarshalIndent(input, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal semantic output: %w", err)
	}

	if err := os.WriteFile(cleanTarget, data, 0644); err != nil {
		return "", fmt.Errorf("failed to write semantic output to %s: %w", cleanTarget, err)
	}

	return cleanTarget, nil
}

// LoadSemanticOutput reads and parses AgentSemanticInput from .loopie/contexts/<app_id>.semantic.json
func LoadSemanticOutput(dir string, appID string) (*AgentSemanticInput, error) {
	if dir == "" {
		dir = "."
	}
	appID = strings.TrimSpace(appID)
	if appID == "" {
		return nil, fmt.Errorf("app_id cannot be empty")
	}
	if err := ValidateAppID(appID); err != nil {
		return nil, err
	}

	targetDir := filepath.Join(dir, ".loopie", "contexts")
	targetPath := filepath.Join(targetDir, fmt.Sprintf("%s.semantic.json", appID))
	if err := evidence.ValidateContextTargetPath(targetDir, targetPath, appID); err != nil {
		return nil, err
	}
	cleanTarget := filepath.Clean(targetPath)

	data, err := os.ReadFile(cleanTarget)
	if err != nil {
		return nil, fmt.Errorf("failed to read semantic output file at %s: %w", cleanTarget, err)
	}

	var input AgentSemanticInput
	if err := json.Unmarshal(data, &input); err != nil {
		return nil, fmt.Errorf("failed to parse semantic output JSON at %s: %w", cleanTarget, err)
	}

	return &input, nil
}
