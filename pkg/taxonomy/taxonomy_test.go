package taxonomy

import (
	"testing"
)

func TestGenreDisplayNamesCoverTaxonomyJSON(t *testing.T) {
	idx := BuildIndex()
	if len(idx.GenresMap) == 0 {
		t.Fatal("expected taxonomy index to load genres from taxonomy.json")
	}
	for id, g := range idx.GenresMap {
		if g.Name == "" {
			t.Errorf("genre %q missing display name in taxonomy.json", id)
		}
	}
}

func TestInferTaxonomyUsesDependenciesAndAvoidsBenchmarkFalsePositives(t *testing.T) {
	// 1. Dependency signal alone should guide classification
	res := InferTaxonomy(ProjectFacts{
		Name:        "internal-portal",
		Description: "team portal",
		Dependencies: map[string]interface{}{
			"@stripe/stripe-js": "^2.0.0",
			"shopify-buy":       "^2.20.0",
		},
	})
	if !res.IsValid || res.Genre == nil {
		t.Fatalf("expected valid taxonomy result, got %+v", res)
	}
	if res.Genre.ID == "game_strategy" || res.Genre.ID == "game_casual_puzzle" {
		t.Fatalf("unexpected game misclassification for portal with commerce deps: %+v", res.Genre)
	}

	// 2. Generic words like "merge" / "algorithm" should not misclassify non-games as puzzle games
	nonGame := InferTaxonomy(ProjectFacts{
		Name:        "diff-viewer",
		Description: "Three-way JSON merge and diff algorithm visualizer for developers",
	})
	if !nonGame.IsValid || nonGame.Genre == nil {
		t.Fatalf("expected valid taxonomy result, got %+v", nonGame)
	}
	if nonGame.Genre.ID == "game_casual_puzzle" {
		t.Fatalf("expected generic dev tool not to be classified as game_casual_puzzle, got %+v", nonGame.Genre)
	}
}
