package account

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestParseAppsResponse(t *testing.T) {
	if _, ok := ParseAppsResponse(map[string]interface{}{}, "https://api.example.test"); ok {
		t.Fatal("expected missing apps array to be reported as not ok")
	}

	apps, ok := ParseAppsResponse(map[string]interface{}{
		"apps": []interface{}{
			map[string]interface{}{"app_id": "app_1", "app_name": "One"},
			map[string]interface{}{"app_id": "app_2", "app_name": "Two", "dashboard_url": "https://dash.example.test/app/app_2"},
			map[string]interface{}{"app_name": "No ID"},
			"not-a-map",
		},
	}, "https://api.example.test/")
	if !ok {
		t.Fatal("expected apps array to be parsed")
	}
	if len(apps) != 2 {
		t.Fatalf("expected 2 cached apps, got %d", len(apps))
	}
	if apps[0].DashboardURL != "https://api.example.test/app/app_1" {
		t.Errorf("unexpected fallback dashboard URL: %q", apps[0].DashboardURL)
	}
	if apps[1].DashboardURL != "https://dash.example.test/app/app_2" {
		t.Errorf("explicit dashboard URL was overwritten: %q", apps[1].DashboardURL)
	}
}

func TestAppsCacheWarmerThrottles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	var warmer AppsCacheWarmer
	var calls int32
	fetch := func() (map[string]interface{}, error) {
		atomic.AddInt32(&calls, 1)
		return map[string]interface{}{"apps": []interface{}{}}, nil
	}

	if !warmer.Trigger(time.Minute, "https://api.example.test", fetch) {
		t.Fatal("expected first trigger to start a refresh")
	}
	if warmer.Trigger(time.Minute, "https://api.example.test", fetch) {
		t.Fatal("expected second trigger within ttl to be throttled")
	}

	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&calls) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("expected exactly one fetch call, got %d", got)
	}
}
