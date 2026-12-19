package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type EntryInjection struct {
	File string `json:"file"`
	Line string `json:"line"`
}

type AssetManifest struct {
	CreatedFiles    []string         `json:"created_files,omitempty"`
	EntryInjections []EntryInjection `json:"entry_injections,omitempty"`
	GitignoreBlock  bool             `json:"gitignore_block,omitempty"`
	PackageManager  string           `json:"package_manager,omitempty"`
}

type OnboardingStatus struct {
	SDKInstalled     bool   `json:"sdk_installed,omitempty"`
	ContextCompleted bool   `json:"context_completed,omitempty"` // Legacy compatibility flag.
	EvidenceReady    bool   `json:"evidence_ready,omitempty"`    // Static evidence indexed.
	SemanticApplied  bool   `json:"semantic_applied,omitempty"`  // Agent-authored semantics applied.
	Verified         bool   `json:"verified,omitempty"`          // Manually verified or confirmed by telemetry.
	SemanticState    string `json:"semantic_state,omitempty"`    // "none"|"evidence_ready"|"semantic_applied"|"verified"
	CompletedAt      string `json:"completed_at,omitempty"`
}

// Normalize ensures bidirectional synchronization between three-state lifecycle and legacy ContextCompleted
func (s *OnboardingStatus) Normalize() {
	if s == nil {
		return
	}
	// Downward compatibility: If legacy ContextCompleted is true, ensure EvidenceReady is true
	if s.ContextCompleted && !s.EvidenceReady {
		s.EvidenceReady = true
	}
	// Upward compatibility: If EvidenceReady is true, maintain ContextCompleted = true for legacy tooling
	if s.EvidenceReady {
		s.ContextCompleted = true
	}
	// Derive semantic state
	if s.Verified {
		s.SemanticState = "verified"
	} else if s.SemanticApplied {
		s.SemanticState = "semantic_applied"
	} else if s.EvidenceReady {
		s.SemanticState = "evidence_ready"
	} else if s.SemanticState == "" {
		s.SemanticState = "none"
	}
}

type LocalConfig struct {
	AppID             string                 `json:"app_id,omitempty"`
	AppToken          string                 `json:"app_token,omitempty"`
	AppName           string                 `json:"app_name,omitempty"`
	Description       string                 `json:"description,omitempty"`
	Industry          string                 `json:"industry,omitempty"`
	GenreID           string                 `json:"genre_id,omitempty"`
	SubgenreID        string                 `json:"subgenre_id,omitempty"`
	FeatureTags       []string               `json:"feature_tags,omitempty"`
	ApiURL            string                 `json:"api_url,omitempty"`
	Framework         string                 `json:"framework,omitempty"`
	Taxonomy          interface{}            `json:"taxonomy,omitempty"`
	Assets            *AssetManifest         `json:"assets,omitempty"`
	Onboarding        *OnboardingStatus      `json:"onboarding,omitempty"`
	PendingActivation interface{}            `json:"pending_activation,omitempty"`
	LastSyncedAt      string                 `json:"last_synced_at,omitempty"`
	CreatedAt         string                 `json:"created_at,omitempty"`
	Extra             map[string]interface{} `json:"-"`
}

func GetLocalConfig(dirs ...string) (*LocalConfig, error) {
	dir := "."
	if len(dirs) > 0 && dirs[0] != "" {
		dir = dirs[0]
	}
	cfgPath := filepath.Join(dir, LOCAL_CONFIG_FILE)
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil, err
	}

	// Decode tagged fields first.
	cfg := &LocalConfig{Extra: make(map[string]interface{})}
	// Complex fields such as Assets and PendingActivation decode directly.
	// Extra is excluded from JSON decoding.
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("failed to parse local config %s: %w", cfgPath, err)
	}

	// Collect the remaining fields in Extra.
	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("failed to parse local config %s: %w", cfgPath, err)
	}
	knownKeys := map[string]bool{
		"app_id": true, "app_token": true, "app_name": true, "description": true,
		"industry": true, "genre_id": true, "subgenre_id": true,
		"api_url": true, "framework": true, "feature_tags": true,
		"taxonomy": true, "assets": true, "onboarding": true, "pending_activation": true,
		"last_synced_at": true, "created_at": true,
	}
	for k, v := range raw {
		if !knownKeys[k] {
			cfg.Extra[k] = v
		}
	}
	if cfg.Onboarding != nil {
		cfg.Onboarding.Normalize()
	}
	return cfg, nil
}

func SaveLocalConfig(cfg *LocalConfig, dirs ...string) error {
	dir := "."
	if len(dirs) > 0 && dirs[0] != "" {
		dir = dirs[0]
	}
	cfgPath := filepath.Join(dir, LOCAL_CONFIG_FILE)
	raw := make(map[string]interface{})
	for k, v := range cfg.Extra {
		raw[k] = v
	}
	if cfg.AppID != "" {
		raw["app_id"] = cfg.AppID
	}
	if cfg.AppToken != "" {
		raw["app_token"] = cfg.AppToken
	}
	if cfg.AppName != "" {
		raw["app_name"] = cfg.AppName
	}
	if cfg.Description != "" {
		raw["description"] = cfg.Description
	}
	if cfg.Industry != "" {
		raw["industry"] = cfg.Industry
	}
	if cfg.GenreID != "" {
		raw["genre_id"] = cfg.GenreID
	}
	if cfg.SubgenreID != "" {
		raw["subgenre_id"] = cfg.SubgenreID
	}
	if cfg.ApiURL != "" {
		raw["api_url"] = cfg.ApiURL
	}
	if len(cfg.FeatureTags) > 0 {
		raw["feature_tags"] = cfg.FeatureTags
	}
	if cfg.Framework != "" {
		raw["framework"] = cfg.Framework
	}
	if cfg.Taxonomy != nil {
		raw["taxonomy"] = cfg.Taxonomy
	}
	if cfg.Assets != nil {
		raw["assets"] = cfg.Assets
	}
	if cfg.Onboarding != nil {
		cfg.Onboarding.Normalize()
		raw["onboarding"] = cfg.Onboarding
	}
	if cfg.PendingActivation != nil {
		raw["pending_activation"] = cfg.PendingActivation
	}
	if cfg.CreatedAt != "" {
		raw["created_at"] = cfg.CreatedAt
	}
	if cfg.LastSyncedAt != "" {
		raw["last_synced_at"] = cfg.LastSyncedAt
	} else {
		raw["last_synced_at"] = time.Now().UTC().Format(time.RFC3339)
	}

	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cfgPath, data, 0600)
}
