package account

import (
	"strings"
	"sync"
	"time"
)

// ParseAppsResponse converts a ListApps response payload into cached apps.
// Missing dashboard URLs fall back to the base URL and app ID. The second
// return value is false when the payload does not contain an apps array.
func ParseAppsResponse(res map[string]interface{}, baseURL string) ([]CachedApp, bool) {
	appsList, ok := res["apps"].([]interface{})
	if !ok {
		return nil, false
	}
	var cachedApps []CachedApp
	for _, item := range appsList {
		m, ok := item.(map[string]interface{})
		if !ok {
			continue
		}
		appID, _ := m["app_id"].(string)
		appName, _ := m["app_name"].(string)
		dashURL, _ := m["dashboard_url"].(string)
		if dashURL == "" && appID != "" {
			dashURL = strings.TrimRight(baseURL, "/") + "/app/" + appID
		}
		if appID != "" {
			cachedApps = append(cachedApps, CachedApp{
				AppID:        appID,
				AppName:      appName,
				DashboardURL: dashURL,
			})
		}
	}
	return cachedApps, true
}

// AppsCacheWarmer throttles background refreshes of the cached app catalog.
type AppsCacheWarmer struct {
	mu   sync.Mutex
	last time.Time
}

// Trigger starts an asynchronous refresh at most once per ttl. The fetch
// callback supplies the raw ListApps response; failures are silent.
func (w *AppsCacheWarmer) Trigger(ttl time.Duration, baseURL string, fetch func() (map[string]interface{}, error)) bool {
	w.mu.Lock()
	if !w.last.IsZero() && time.Since(w.last) < ttl {
		w.mu.Unlock()
		return false
	}
	w.last = time.Now()
	w.mu.Unlock()

	go func() {
		res, err := fetch()
		if err != nil {
			return
		}
		apps, ok := ParseAppsResponse(res, baseURL)
		if !ok {
			return
		}
		_ = SaveCachedApps(apps)
	}()
	return true
}
