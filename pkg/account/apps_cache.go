package account

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/loopie/cli/pkg/config"
)

// CachedApp describes an app from the cloud catalog.
type CachedApp struct {
	AppID        string `json:"app_id"`
	AppName      string `json:"app_name"`
	DashboardURL string `json:"dashboard_url,omitempty"`
}

type appsCacheStore struct {
	ByAccount map[string][]CachedApp `json:"by_account"`
}

const defaultCacheAccountKey = "_default"

var appsCacheMu sync.Mutex

func appsCacheFilePath() string {
	return filepath.Join(config.GetGlobalConfigDir(), "apps_cache.json")
}

func appsCacheLockPath() string {
	return filepath.Join(config.GetGlobalConfigDir(), "apps_cache.lock")
}

func currentCacheAccountKey() string {
	entry, err := GetCurrentEntry()
	if err == nil && entry != nil && strings.TrimSpace(entry.Email) != "" {
		return strings.ToLower(strings.TrimSpace(entry.Email))
	}
	return defaultCacheAccountKey
}

func loadAppsCacheUnlocked() (*appsCacheStore, error) {
	data, err := os.ReadFile(appsCacheFilePath())
	if err != nil {
		if os.IsNotExist(err) {
			return &appsCacheStore{ByAccount: make(map[string][]CachedApp)}, nil
		}
		return nil, err
	}
	var store appsCacheStore
	if err := json.Unmarshal(data, &store); err == nil && store.ByAccount != nil {
		return &store, nil
	}
	// Legacy format ([]CachedApp without account isolation): ignore for named accounts
	// so previous account's apps cannot leak across accounts.
	var legacy []CachedApp
	if err := json.Unmarshal(data, &legacy); err == nil && legacy != nil {
		return &appsCacheStore{
			ByAccount: map[string][]CachedApp{
				defaultCacheAccountKey: legacy,
			},
		}, nil
	}
	return &appsCacheStore{ByAccount: make(map[string][]CachedApp)}, nil
}

// SaveCachedApps stores a separate app list for each account.
func SaveCachedApps(apps []CachedApp) error {
	key := currentCacheAccountKey()
	return withFileLock(appsCacheLockPath(), &appsCacheMu, func() error {
		store, err := loadAppsCacheUnlocked()
		if err != nil {
			store = &appsCacheStore{ByAccount: make(map[string][]CachedApp)}
		}
		if apps == nil {
			apps = []CachedApp{}
		}
		store.ByAccount[key] = apps
		data, err := json.MarshalIndent(store, "", "  ")
		if err != nil {
			return err
		}
		return atomicWriteFile(appsCacheFilePath(), data, 0600)
	})
}

// GetCachedApps reads the current account’s app list.
func GetCachedApps() []CachedApp {
	key := currentCacheAccountKey()
	var result []CachedApp
	_ = withFileLock(appsCacheLockPath(), &appsCacheMu, func() error {
		store, err := loadAppsCacheUnlocked()
		if err != nil || store == nil {
			return err
		}
		if apps, ok := store.ByAccount[key]; ok {
			result = apps
		}
		return nil
	})
	return result
}

// ClearCachedAppsForAccount removes cached apps only for the specified account.
func ClearCachedAppsForAccount(email string) error {
	key := strings.ToLower(strings.TrimSpace(email))
	if key == "" {
		return nil
	}
	return withFileLock(appsCacheLockPath(), &appsCacheMu, func() error {
		if _, err := os.Stat(appsCacheFilePath()); os.IsNotExist(err) {
			return nil
		}
		store, err := loadAppsCacheUnlocked()
		if err != nil || store == nil {
			return nil
		}
		delete(store.ByAccount, key)
		data, err := json.MarshalIndent(store, "", "  ")
		if err != nil {
			return err
		}
		return atomicWriteFile(appsCacheFilePath(), data, 0600)
	})
}

// ClearCachedApps removes the local apps_cache.json file if present.
func ClearCachedApps() error {
	return withFileLock(appsCacheLockPath(), &appsCacheMu, func() error {
		err := os.Remove(appsCacheFilePath())
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	})
}
