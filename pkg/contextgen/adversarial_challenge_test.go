package contextgen

import (
	"strings"
	"testing"

	"github.com/loopie/cli/pkg/extractor"
	"github.com/loopie/cli/pkg/scanner"
)

// TestAdversarialBoundaryChallenge runs adversarial stress-testing on boundary and confusion tokens
func TestAdversarialBoundaryChallenge(t *testing.T) {
	dummyPage := scanner.PageDefinition{Path: "/test-boundary", Name: "Boundary Test Page"}

	// 1. Synthetic adversarial words containing "pro"
	// NONE of these should be misidentified as commercial subscription OEC or describe "paid plan subscription"
	proAdversarial := []struct {
		text    string
		tag     string
		handler string
	}{
		{text: "professional", tag: "button"},
		{text: "Professional Services", tag: "button"},
		{text: "product-detail", tag: "button"},
		{text: "Product Details", tag: "a"},
		{text: "province-select", tag: "select"},
		{text: "Select Province", tag: "select"},
		{text: "progressive-rendering", tag: "div"},
		{text: "protocol-handshake", tag: "input"},
		{text: "proposal-submission", tag: "button"},
		{text: "property-inspector", tag: "div"},
		{text: "provider-credentials", tag: "select"},
		{text: "prompt-engineer", tag: "textarea"},
	}

	for _, tc := range proAdversarial {
		el := extractor.InteractiveElement{Text: tc.text, Tag: tc.tag, ClickHandler: tc.handler}
		role := InferConversionRole(el)
		desc := generateControlDescriptionWithCatalog(el, dummyPage, role, nil)

		// Must not trigger commercial subscription description
		if strings.Contains(desc, "paid plan subscription") || strings.Contains(desc, "checkout flow") {
			t.Errorf("[PRO ADVERSARIAL] False commercial subscription description for %q (role=%s): %s", tc.text, role, desc)
		}
		// province & product must never be OEC
		if strings.Contains(strings.ToLower(tc.text), "province") || strings.Contains(strings.ToLower(tc.text), "product") {
			if role == "Core Conversion" {
				t.Errorf("[PRO ADVERSARIAL] False positive OEC for %q: got %s", tc.text, role)
			}
		}
	}

	// 2. Synthetic adversarial words containing "try"
	// NONE of these should be misidentified as trial OEC or describe "trial" / "free"
	tryAdversarial := []struct {
		text    string
		tag     string
		handler string
	}{
		{text: "retry-order", tag: "button"},
		{text: "Retry Order", tag: "button"},
		{text: "retry", tag: "button"},
		{text: "Try Again", tag: "button"},
		{text: "try again", tag: "button"},
		{text: "country-select", tag: "select"},
		{text: "country_select", tag: "select"},
		{text: "Country Code", tag: "select"},
		{text: "countryside-tours", tag: "a"},
		{text: "entry-level", tag: "input"},
		{text: "Time Entry", tag: "input"},
		{text: "entry", tag: "input"},
		{text: "chemistry-lab", tag: "div"},
		{text: "geometry-tool", tag: "div"},
		{text: "industry-analytics", tag: "div"},
		{text: "pantry-inventory", tag: "div"},
		{text: "sentry-logging", tag: "input"},
		{text: "ministry-portal", tag: "a"},
		{text: "tapestry-art", tag: "div"},
		{text: "carpentry-shop", tag: "div"},
	}

	for _, tc := range tryAdversarial {
		el := extractor.InteractiveElement{Text: tc.text, Tag: tc.tag, ClickHandler: tc.handler}
		role := InferConversionRole(el)
		desc := generateControlDescriptionWithCatalog(el, dummyPage, role, nil)

		// Must not falsely describe as trial or free
		if strings.Contains(desc, "trial") {
			t.Errorf("[TRY ADVERSARIAL] False trial description for %q (role=%s): %s", tc.text, role, desc)
		}

		// country, entry, retry, and "try again" must never be OEC
		lower := strings.ToLower(tc.text)
		if strings.Contains(lower, "country") || strings.Contains(lower, "entry") || strings.Contains(lower, "try again") || strings.Contains(lower, "retry") {
			if role == "Core Conversion" {
				t.Errorf("[TRY ADVERSARIAL] False positive OEC for %q: got %s", tc.text, role)
			}
		}
	}

	// 3. Legitimate Conversion controls: MUST NOT be falsely downgraded or mislabeled
	legitimateControls := []struct {
		text        string
		tag         string
		roleType    string
		handler     string
		expectRole  string
		mustContain string
	}{
		{text: "Pro", tag: "button", expectRole: "Core Conversion", mustContain: "paid plan subscription"},
		{text: "Upgrade to Pro", tag: "button", expectRole: "Core Conversion", mustContain: "paid plan subscription"},
		{text: "Pro Plan", tag: "button", expectRole: "Core Conversion", mustContain: "paid plan subscription"},
		{text: "Free Trial", tag: "button", expectRole: "Core Conversion", mustContain: "Core Conversion Button"},
		{text: "Try Free", tag: "button", expectRole: "Core Conversion", mustContain: "Core Conversion Button"},
		{text: "Add to Cart", tag: "button", expectRole: "Core Conversion", mustContain: "shopping cart"},
		{text: "Add to Bag", tag: "button", expectRole: "Core Conversion", mustContain: "shopping cart"},
		{text: "Cart", tag: "button", expectRole: "Core Conversion", mustContain: "shopping cart"},
		{text: "Cart", tag: "a", roleType: "link", expectRole: "Navigation", mustContain: "Navigates to"},
		{text: "Checkout", tag: "button", expectRole: "Core Conversion", mustContain: "checkout"},
		{text: "Buy Now", tag: "button", expectRole: "Core Conversion", mustContain: "checkout flow"},
	}

	for _, tc := range legitimateControls {
		el := extractor.InteractiveElement{Text: tc.text, Tag: tc.tag, RoleType: tc.roleType, ClickHandler: tc.handler}
		role := InferConversionRole(el)
		if role != tc.expectRole {
			t.Errorf("[LEGITIMATE] Expected role %q for %q, got %q", tc.expectRole, tc.text, role)
		}

		desc := generateControlDescriptionWithCatalog(el, dummyPage, role, nil)
		if !strings.Contains(desc, tc.mustContain) {
			t.Errorf("[LEGITIMATE] Description for %q missing %q: got %s", tc.text, tc.mustContain, desc)
		}
	}
}
