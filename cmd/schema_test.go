package cmd

import (
	"testing"
)

func TestSchemaCommandRegistration(t *testing.T) {
	found := false
	for _, c := range RootCmd.Commands() {
		if c.Name() == "schema" {
			found = true
			if len(c.Aliases) < 2 {
				t.Errorf("Expected at least 2 aliases for schema command, got %v", c.Aliases)
			}
			hasDim := false
			hasMeta := false
			for _, a := range c.Aliases {
				if a == "dimensions" {
					hasDim = true
				}
				if a == "meta" {
					hasMeta = true
				}
			}
			if !hasDim || !hasMeta {
				t.Errorf("Expected aliases to contain 'dimensions' and 'meta', got %v", c.Aliases)
			}
			break
		}
	}
	if !found {
		t.Error("schema command is not registered on RootCmd")
	}
}

func TestRenderSchemaOutput(t *testing.T) {
	mockRes := map[string]interface{}{
		"app_id": "test_app_123",
		"metrics": []interface{}{
			map[string]interface{}{
				"key":                "pageviews",
				"label":              "Pageviews",
				"description":        "Number of pageview events",
				"default_chart_type": "line",
			},
		},
		"dimensions": []interface{}{
			map[string]interface{}{
				"key":         "country",
				"label":       "Country",
				"description": "Country code",
			},
		},
		"filter_operators": []interface{}{
			map[string]interface{}{
				"key":         "eq",
				"label":       "Equals",
				"description": "Field value must equal the specified value",
			},
		},
	}

	// Verify call does not panic.
	renderSchemaOutput("test_app_123", mockRes)
}
