package scanner

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractReadmeFeaturesFiltersDeploymentAndCommands(t *testing.T) {
	dir := t.TempDir()
	readmeContent := `# Sample Application

## Features
- User Authentication: Secure login and multi-factor authentication
- Real-time Analytics Dashboard: View live traffic and retention metrics
- Data Export: Export reports to CSV and PDF formats
- npm install @loopie-sh/sdk
- docker run -d -p 8080:80 sample-app
- Prerequisites: Node.js 18+ and Docker
- Deployment: Deploy easily to Kubernetes or Vercel
- requirements.txt installation guide

## API
- GET /api/v1/metrics: Fetch overview metrics
- POST /api/v1/events: Ingest user events
`
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(readmeContent), 0644); err != nil {
		t.Fatal(err)
	}

	features := ExtractReadmeFeatures(dir)
	if len(features) == 0 {
		t.Fatal("expected declared features, got none")
	}

	// Verify real business features are present
	foundAuth := false
	foundAnalytics := false
	foundExport := false

	for _, f := range features {
		if f.Name == "User Authentication" {
			foundAuth = true
		}
		if f.Name == "Real-time Analytics Dashboard" {
			foundAnalytics = true
		}
		if f.Name == "Data Export" {
			foundExport = true
		}

		// Verify deployment / install commands are strictly excluded
		if f.Name == "npm install @loopie-sh/sdk" || f.Name == "docker run -d -p 8080:80 sample-app" {
			t.Errorf("command leaked into features: %q", f.Name)
		}
		if f.Name == "Prerequisites" || f.Name == "Deployment" || f.Name == "requirements.txt installation guide" {
			t.Errorf("deployment/prerequisite leaked into features: %q", f.Name)
		}
	}

	if !foundAuth || !foundAnalytics || !foundExport {
		t.Errorf("expected business features not all found: auth=%v, analytics=%v, export=%v", foundAuth, foundAnalytics, foundExport)
	}
}

func TestExtractReadmeSummaryNoTruncation(t *testing.T) {
	// E4 verification: README summary must not be truncated at 5 lines or 300 characters.
	dir := t.TempDir()
	longLines := []string{
		"# Long Overview Application",
		"Line 1: This is the first descriptive paragraph introducing the application architecture in detail.",
		"Line 2: This is the second paragraph providing deep architectural reasoning and background context.",
		"Line 3: This is the third paragraph detailing the core customer workflow and business use case.",
		"Line 4: This is the fourth paragraph explaining data pipelines and processing guarantees.",
		"Line 5: This is the fifth paragraph describing integration interfaces with external partner systems.",
		"Line 6: This is the sixth paragraph specifying governance, security posture, and compliance mandates.",
		"Line 7: This is the seventh paragraph covering multi-region high availability and disaster recovery.",
		"Line 8: This is the eighth paragraph highlighting observability and end-to-end telemetry insights.",
	}
	content := strings.Join(longLines, "\n\n")
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte(content), 0644)

	title, desc := ExtractReadmeSummary(dir)
	if title != "Long Overview Application" {
		t.Fatalf("unexpected title: %q", title)
	}

	// In the old code, desc was truncated to len(desc) <= 300 and at most 5 bodyLines.
	// Verify that with E4 fixed, desc contains line 8 and its length exceeds 500 characters.
	if !strings.Contains(desc, "Line 8") {
		t.Errorf("expected desc to contain Line 8 (not truncated to 5 lines), got: %s", desc)
	}
	if len(desc) <= 300 {
		t.Errorf("expected desc length > 300 characters (not truncated to 300), got %d chars", len(desc))
	}
}

func TestExtractReadmeFeaturesNo30FeatureLimit(t *testing.T) {
	// E5 verification: Declared features must not be truncated at 30 items.
	dir := t.TempDir()
	var lines []string
	lines = append(lines, "# Rich Feature Application", "## Features")
	totalFeatures := 36
	for i := 1; i <= totalFeatures; i++ {
		lines = append(lines, fmt.Sprintf("- Feature Item %02d: Detailed explanation of capability %02d", i, i))
	}
	content := strings.Join(lines, "\n")
	_ = os.WriteFile(filepath.Join(dir, "README.md"), []byte(content), 0644)

	features := ExtractReadmeFeatures(dir)
	if len(features) < totalFeatures {
		t.Fatalf("expected at least %d features (not capped at 30), got %d", totalFeatures, len(features))
	}
}
