package dashboard

import (
	"fmt"
	"math"
	"strings"
	"time"
	_ "time/tzdata"
)

func DefaultConfig(appID, appName string, product Product) Config {
	c := Config{Version: ConfigVersion, AppID: appID, AppName: appName, Revision: 1, UpdatedAt: time.Now().UTC(), Timezone: "Asia/Shanghai", Identity: "anonymous", Product: product, Instrumentation: []Instrumentation{}}
	c.Metrics = []Metric{
		{ID: "dau", Title: "Daily Active Visitors", Kind: "dau", Why: "Track traffic volume and sample size to separate traffic shifts from experience changes.", Definition: "Distinct anonymous visitors with a pageview or navigation event per calendar day; multi-day ranges show the daily average.", NextAction: "Correlate changes with acquisition channels and core feature usage.", Caveat: "Anonymous browser IDs do not equal cross-device individuals; there is no universal target for raw traffic."},
		{ID: "core_rate", Title: "Core Action Completion Rate", Kind: "core_rate", Priority: true, Why: "Measure whether visitors successfully receive the product's core value.", Definition: "Visitors who both visited and completed the core action on the same day / daily visiting visitors; multi-day ranges are weighted by visitor-days.", NextAction: "Inspect drop-off paths, failure states, and channel differences for non-completers.", Caveat: "A click is not a completion. Threshold ratings are provisional user examples, not validated benchmarks.", Interpretation: exampleInterpretation()},
		{ID: "d1_retention", Title: "Day-1 Visit Retention", Kind: "d1_retention", WindowDays: 1, Why: "Observe whether visitors return after their first experience.", Definition: "In the first-seen visitor cohort, visitors returning the next calendar day / cohort members whose next day has fully elapsed.", NextAction: "Analyze return visits alongside core action completion and natural usage cadence.", Caveat: "The cohort starts at first observation within data coverage, not all-time first acquisition; immature cohorts are excluded rather than counted as churn."},
		{ID: "channel_activation", Title: "New Visitor Activation by Channel", Kind: "channel_activation", WindowDays: 1, Priority: true, Why: "Compare how effectively new visitors from each source reach core value.", Definition: "Within each first-seen channel cohort, visitors completing the core action within 24h / cohort members whose 24h window has fully elapsed.", NextAction: "Compare audience intent and onboarding experience across channels after verifying sample size and attribution.", Caveat: "Attribution reflects first observation within data coverage, not historical first-touch acquisition."},
		{ID: "visible_duration", Title: "Median Foreground Visible Duration", Kind: "visible_duration", Why: "Distinguish active comparison from workflow friction when read alongside completion rates.", Definition: "Sum of visible_duration_ms per visitor per reported calendar day, then take the median across visitor-days (in seconds).", NextAction: "Check with core action completion whether long durations indicate friction or deeper engagement.", Caveat: "Foreground visibility does not equal active interaction; cross-day intervals attribute to the report day, and overlapping tabs are not deduplicated."},
	}

	pType := strings.ToLower(product.Type)
	if strings.Contains(pType, "ecommerce") || strings.Contains(pType, "shop") || strings.Contains(pType, "mall") {
		for i := range c.Metrics {
			if c.Metrics[i].Kind == "core_rate" {
				c.Metrics[i].Title = "Add-to-Cart Conversion Rate"
				c.Metrics[i].EventName = "cart_add_succeeded"
				c.Metrics[i].Why = "Measure purchase intent converted into a successful add-to-cart action."
			} else if c.Metrics[i].Kind == "channel_activation" {
				c.Metrics[i].Title = "Channel Add-to-Cart Activation Rate"
				c.Metrics[i].EventName = "cart_add_succeeded"
			}
		}
		c.Instrumentation = append(c.Instrumentation, Instrumentation{
			ID:         "core_success",
			EventName:  "cart_add_succeeded",
			Status:     "planned",
			Trigger:    "Emit only after the add-to-cart request succeeds; never on button click or request start.",
			Properties: []string{"product_id", "variant_id"},
		})
	} else if strings.Contains(pType, "tool") || strings.Contains(pType, "utility") || strings.Contains(pType, "dev") {
		for i := range c.Metrics {
			if c.Metrics[i].Kind == "core_rate" {
				c.Metrics[i].Title = "Core Tool Completion Rate"
				c.Metrics[i].EventName = "tool_execute_succeeded"
				c.Metrics[i].Why = "Measure the share of visitors who successfully complete a core tool task (e.g. generate, convert, export)."
			} else if c.Metrics[i].Kind == "channel_activation" {
				c.Metrics[i].Title = "Channel Task Activation Rate"
				c.Metrics[i].EventName = "tool_execute_succeeded"
			}
		}
		c.Instrumentation = append(c.Instrumentation, Instrumentation{
			ID:         "core_success",
			EventName:  "tool_execute_succeeded",
			Status:     "planned",
			Trigger:    "Emit after the core processing, generation, or export task explicitly succeeds.",
			Properties: []string{"task_type"},
		})
	} else if strings.Contains(pType, "game") {
		for i := range c.Metrics {
			if c.Metrics[i].Kind == "core_rate" {
				c.Metrics[i].Title = "Game Match / Level Completion Rate"
				c.Metrics[i].EventName = "game_settle_succeeded"
				c.Metrics[i].Why = "Measure the share of players who finish a match or level settlement."
			} else if c.Metrics[i].Kind == "channel_activation" {
				c.Metrics[i].Title = "Channel New Player Activation Rate"
				c.Metrics[i].EventName = "game_settle_succeeded"
			}
		}
		c.Instrumentation = append(c.Instrumentation, Instrumentation{
			ID:         "core_success",
			EventName:  "game_settle_succeeded",
			Status:     "planned",
			Trigger:    "Emit when a match finishes or a level settles normally.",
			Properties: []string{"game_mode", "level"},
		})
	}
	return c
}

// DetermineInitialWorkflow computes the appropriate workflow lifecycle state for a given config.
func DetermineInitialWorkflow(cfg Config) Workflow {
	state := WorkflowStateConfigured
	nextAction := "Local dashboard config is ready. Start your frontend app and run verification."
	var evidence []string

	hasPlanned := false
	hasInstalled := false
	for _, inst := range cfg.Instrumentation {
		if inst.Status == "planned" {
			hasPlanned = true
			evidence = append(evidence, fmt.Sprintf("Pending instrumentation: %s (%s)", inst.EventName, inst.Trigger))
		} else if inst.Status == "installed" {
			hasInstalled = true
			evidence = append(evidence, fmt.Sprintf("Installed instrumentation awaiting verification: %s (location: %s)", inst.EventName, inst.SourceLocation))
		}
	}

	if hasPlanned {
		state = WorkflowStateNeedsInstrumentation
		nextAction = "Add the minimal required frontend custom events at real success boundaries, then update their instrumentation status to installed."
	} else if hasInstalled {
		state = WorkflowStateNeedsVerification
		nextAction = "Custom instrumentation is in place. Run the project locally and trigger the business flow to verify event ingestion."
	}

	return Workflow{
		Version:          1,
		AppID:            cfg.AppID,
		WorkflowRevision: cfg.Revision,
		State:            state,
		NextAction:       nextAction,
		EvidenceRefs:     evidence,
		UpdatedAt:        time.Now().UTC(),
	}
}

func exampleInterpretation() *Interpretation {
	a, b, c := 25.0, 35.0, 45.0
	return &Interpretation{Direction: "higher", Source: "user_example", Provisional: true, Rules: []Rule{
		{Rating: "poor", Label: "Poor", Max: &a, Explanation: "Below the 25% example target; inspect non-completer paths."},
		{Rating: "fair", Label: "Fair", Min: &a, Max: &b, MinInclusive: true, Explanation: "Within the 25%-35% example band."},
		{Rating: "good", Label: "Good", Min: &b, Max: &c, MinInclusive: true, MaxInclusive: true, Explanation: "In the Good example band (35%-45%)."},
		{Rating: "excellent", Label: "Excellent", Min: &c, Explanation: "Above the 45% example target; still review sample size and channel mix."},
	}}
}

func Validate(c Config) error {
	if c.Version != ConfigVersion || strings.TrimSpace(c.AppID) == "" || c.Revision < 1 {
		return fmt.Errorf("invalid dashboard version, app_id or revision")
	}
	if c.Identity != "anonymous" && c.Identity != "user" {
		return fmt.Errorf("identity must be anonymous or user")
	}
	if _, err := time.LoadLocation(c.Timezone); err != nil || c.Timezone == "Local" || c.Timezone == "" {
		return fmt.Errorf("timezone must be an explicit IANA timezone")
	}
	if len(c.Metrics) == 0 {
		return fmt.Errorf("at least one metric is required")
	}
	ids := map[string]bool{}
	for _, m := range c.Metrics {
		if m.ID == "" || ids[m.ID] || m.Title == "" {
			return fmt.Errorf("metric IDs must be nonempty and unique, with a title")
		}
		ids[m.ID] = true
		switch m.Kind {
		case "dau", "core_rate", "visible_duration":
			if m.WindowDays != 0 {
				return fmt.Errorf("%s does not accept window_days", m.ID)
			}
		case "d1_retention":
			if m.WindowDays != 1 {
				return fmt.Errorf("D1 window_days must be 1")
			}
		case "channel_activation":
			if m.WindowDays < 1 || m.WindowDays > 365 {
				return fmt.Errorf("activation window_days must be 1..365")
			}
		default:
			return fmt.Errorf("unsupported metric kind %q", m.Kind)
		}
		if m.MinSample < 0 {
			return fmt.Errorf("min_sample cannot be negative")
		}
		if m.Interpretation != nil {
			if err := validateInterpretation(*m.Interpretation); err != nil {
				return fmt.Errorf("%s: %w", m.ID, err)
			}
		}
	}
	ids = map[string]bool{}
	events := map[string]bool{}
	for _, i := range c.Instrumentation {
		if i.ID == "" || ids[i.ID] || strings.TrimSpace(i.EventName) == "" || events[i.EventName] || i.Trigger == "" {
			return fmt.Errorf("instrumentation requires unique IDs and event names and a trigger")
		}
		ids[i.ID] = true
		events[i.EventName] = true
		if i.Status != "planned" && i.Status != "installed" && i.Status != "verified" {
			return fmt.Errorf("invalid instrumentation status %q", i.Status)
		}
		if i.Status != "planned" && (i.EffectiveFrom == nil || i.EffectiveFrom.IsZero()) {
			return fmt.Errorf("installed instrumentation %q requires effective_from", i.ID)
		}
	}
	return nil
}

func validateInterpretation(p Interpretation) error {
	if p.Direction != "higher" && p.Direction != "lower" {
		return fmt.Errorf("interpretation direction must be higher or lower")
	}
	if strings.TrimSpace(p.Source) == "" || len(p.Rules) != 4 {
		return fmt.Errorf("interpretation requires a source and four ordered rating rules")
	}
	ratings := []string{"poor", "fair", "good", "excellent"}
	if p.Direction == "lower" {
		ratings = []string{"excellent", "good", "fair", "poor"}
	}
	for n, r := range p.Rules {
		if r.Rating != ratings[n] || r.Label == "" {
			return fmt.Errorf("rules must ascend by numeric value and follow the declared direction")
		}
		for _, v := range []*float64{r.Min, r.Max} {
			if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
				return fmt.Errorf("thresholds must be finite")
			}
		}
		if (n == 0) != (r.Min == nil) || (n == len(p.Rules)-1) != (r.Max == nil) {
			return fmt.Errorf("rules must cover all values with open outer bounds")
		}
		if r.Min != nil && r.Max != nil && *r.Min >= *r.Max {
			return fmt.Errorf("threshold bounds must increase")
		}
		if n > 0 {
			prev := p.Rules[n-1]
			if *prev.Max != *r.Min || prev.MaxInclusive == r.MinInclusive {
				return fmt.Errorf("threshold rules must have no gaps or overlaps")
			}
		}
	}
	return nil
}

// DeletionDiff includes semantic changes: retaining an ID cannot bypass deletion approval.
func DeletionDiff(old, next Config) []InstrumentationChange {
	changes := []InstrumentationChange{}
	byID := map[string]Instrumentation{}
	for _, i := range next.Instrumentation {
		byID[i.ID] = i
	}
	for _, before := range old.Instrumentation {
		after, ok := byID[before.ID]
		if !ok {
			changes = append(changes, InstrumentationChange{ID: before.ID, Kind: "removed", Before: before})
			continue
		}
		removedProperty := false
		properties := map[string]bool{}
		for _, p := range after.Properties {
			properties[p] = true
		}
		for _, p := range before.Properties {
			if !properties[p] && before.Status != "planned" {
				removedProperty = true
			}
		}
		postponed := before.EffectiveFrom != nil && (after.EffectiveFrom == nil || after.EffectiveFrom.After(*before.EffectiveFrom))
		ranks := map[string]int{"planned": 0, "installed": 1, "verified": 2}
		disabled := ranks[after.Status] < ranks[before.Status]
		moved := before.Status != "planned" && before.SourceLocation != after.SourceLocation
		if before.EventName != after.EventName || before.Trigger != after.Trigger || moved || removedProperty || postponed || disabled {
			changes = append(changes, InstrumentationChange{ID: before.ID, Kind: "changed", Before: before, After: &after})
		}
	}

	// Removing an existing dashboard metric also requires explicit human confirmation.
	nextMetrics := map[string]Metric{}
	for _, m := range next.Metrics {
		nextMetrics[m.ID] = m
	}
	for _, before := range old.Metrics {
		if _, ok := nextMetrics[before.ID]; !ok {
			changes = append(changes, InstrumentationChange{
				ID:   before.ID,
				Kind: "metric_removed",
				Before: Instrumentation{
					ID:        before.ID,
					EventName: before.EventName,
					Trigger:   before.Title,
				},
			})
		}
	}
	return changes
}

func Capabilities() CapabilityCatalog {
	return CapabilityCatalog{Version: 1, ContractSource: "Loopie Web SDK src/events.ts, src/init.ts (built-in CLI snapshot, not proof of installed version)", CustomAPI: "SDK client.track(eventName, properties?); event_type=custom, event_name=business event name", Carrier: "web", CustomEvents: true, Identity: "anonymous_id; identify(userId) links accounts and should be verified during integration", DefaultEvents: []Capability{
		{Event: "pageview", Fields: []string{"anonymous_id", "created_at", "path", "properties.source", "properties.utm_source", "properties.referrer_host"}, Meaning: "Initial page visit"},
		{Event: "navigation", Fields: []string{"anonymous_id", "created_at", "path"}, Meaning: "SPA route navigation"},
		{Event: "click", Fields: []string{"anonymous_id", "created_at", "properties.element_selector", "properties.target_tag", "properties.target_signature"}, Meaning: "Click intent (does not guarantee action success)"},
		{Event: "scroll", Fields: []string{"anonymous_id", "created_at"}, Meaning: "Scroll behavior"},
		{Event: "engagement", Fields: []string{"anonymous_id", "created_at", "properties.visible_duration_ms"}, Meaning: "Foreground visible duration (does not equal active usage time)"},
		{Event: "session_start", Fields: []string{"anonymous_id", "created_at", "session_id"}, Meaning: "Session start"},
	}, Limits: []string{"This catalog describes SDK source capabilities; verify the installed SDK version and live event ingestion in your project.", "Business success events and continuous feature usage require frontend custom instrumentation.", "v1.0 does not instrument backend services; server-side facts like fulfillment or refunds cannot be inferred.", "Channel values come dynamically from real events and cannot be enumerated ahead of time.", "Accumulated visible duration across multiple open tabs may overlap."}}
}
