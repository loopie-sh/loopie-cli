package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

var (
	Version   = "2.3.6"
	GitCommit = "dev"
	BuildTime = ""
)

const (
	LOCAL_CONFIG_FILE  = ".loopie.json"
	GLOBAL_CONFIG_DIR  = ".loopie"
	GLOBAL_CONFIG_FILE = "config.json"
	DEFAULT_API_URL    = "https://loopie.one" // Production HTTPS endpoint.
	DEFAULT_ENV        = "production"
	DEVICE_ENV_FILE    = "loopie.env"
)

type GlobalConfig struct {
	Secret         string `json:"secret,omitempty"`
	Email          string `json:"email,omitempty"`
	UserID         string `json:"user_id,omitempty"`
	APIURL         string `json:"api_url,omitempty"`
	LastVerifiedAt int64  `json:"last_verified_at,omitempty"`
}

func GetGlobalConfigDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	dir := filepath.Join(home, GLOBAL_CONFIG_DIR)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		_ = os.MkdirAll(dir, 0700)
	}
	return dir
}

func GetGlobalConfigPath() string {
	return filepath.Join(GetGlobalConfigDir(), GLOBAL_CONFIG_FILE)
}

func GetGlobalConfig() (*GlobalConfig, error) {
	cfgPath := GetGlobalConfigPath()
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return &GlobalConfig{}, nil
		}
		return nil, err
	}
	var cfg GlobalConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse global config %s: %w", cfgPath, err)
	}
	return &cfg, nil
}

func SaveGlobalConfig(cfg *GlobalConfig) error {
	dir := GetGlobalConfigDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	cfgPath := GetGlobalConfigPath()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cfgPath, data, 0600)
}
