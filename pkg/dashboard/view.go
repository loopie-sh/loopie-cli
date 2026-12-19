package dashboard

import "fmt"

// View is independent from metric definitions; hiding a card never deletes measurement.
type View struct {
	Version int        `json:"version"`
	Cards   []CardView `json:"cards"`
}

type CardView struct {
	ID          string `json:"id"`
	Hidden      bool   `json:"hidden"`
	Pinned      bool   `json:"pinned"`
	Chart       string `json:"chart"`
	DisplayDays int    `json:"display_days"`
}

func DefaultView(c Config) View {
	v := View{Version: 1, Cards: []CardView{}}
	for i, m := range c.Metrics {
		v.Cards = append(v.Cards, CardView{ID: m.ID, Pinned: i < 2, Chart: "line", DisplayDays: 1})
	}
	return v
}

func ValidateView(v View, c Config) error {
	if v.Version != 1 {
		return fmt.Errorf("unsupported dashboard view version")
	}
	known := map[string]bool{}
	for _, m := range c.Metrics {
		known[m.ID] = true
	}
	seen := map[string]bool{}
	for _, card := range v.Cards {
		if !known[card.ID] || seen[card.ID] {
			return fmt.Errorf("unknown or duplicate metric %q", card.ID)
		}
		seen[card.ID] = true
		if card.DisplayDays != 1 && card.DisplayDays != 7 && card.DisplayDays != 30 {
			return fmt.Errorf("display_days must be 1, 7 or 30")
		}
		switch card.Chart {
		case "line", "area", "bar", "channels", "table":
		default:
			return fmt.Errorf("unsupported chart %q", card.Chart)
		}
	}
	if len(seen) != len(known) {
		return fmt.Errorf("view must include every metric; use hidden to remove a card")
	}
	return nil
}

func SamePeriods(a, b View) bool {
	if len(a.Cards) != len(b.Cards) {
		return false
	}
	days := map[string]int{}
	for _, card := range a.Cards {
		days[card.ID] = card.DisplayDays
	}
	for _, card := range b.Cards {
		if days[card.ID] != card.DisplayDays {
			return false
		}
	}
	return true
}

// ReconcileView preserves explicit choices and only appends newly defined metrics.
func ReconcileView(v View, c Config) View {
	known := map[string]bool{}
	for _, m := range c.Metrics {
		known[m.ID] = true
	}
	result := View{Version: 1, Cards: []CardView{}}
	seen := map[string]bool{}
	for _, card := range v.Cards {
		if known[card.ID] && !seen[card.ID] {
			result.Cards = append(result.Cards, card)
			seen[card.ID] = true
		}
	}
	for _, m := range c.Metrics {
		if !seen[m.ID] {
			result.Cards = append(result.Cards, CardView{ID: m.ID, Chart: "line", DisplayDays: 1})
		}
	}
	return result
}
