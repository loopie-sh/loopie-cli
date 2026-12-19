# Loopie Data Analytics Theory & Textbook Prompt Library

> This document compiles 36 prompt templates, mathematical formulas, and statistical inference foundations distilled from 5 classic analytics textbooks. Consult on demand for deep causal inference, A/B experiment statistical validation, churn prediction modeling, and growth strategy planning.

---

## Mandatory Degradation Rules for Insufficient Data

Before executing any prompt, inspect available date range, valid sample size, required events/fields, group completeness, and data quality. Never stop analysis or reply only "insufficient data" simply because data falls short of ideal requirements; always use the highest analytical tier supported by available data and produce bounded conclusions.

1. **Standard Mode**: When data satisfies the prompt's time, sample, field, and quality requirements, execute all original steps in full.
2. **Degraded Mode**: When data is partially insufficient, use all available dates, reduce non-essential segments and cross-dimensions, and prioritize reporting sample size, baseline, effect size, confidence intervals, funnel drop-off points, or trend direction. Label conclusions as "directional" or "interim"—never claim an experiment winner, statistical significance, established causality, or confirmed long-term trends.
3. **Minimum Viable Mode**: When inferential statistics cannot be performed, still output descriptive statistics, data quality issues, observable signals, current risks, and next collection recommendations. Never fabricate missing data.
4. **Insufficient Time Window**: Use all available dates and explicitly state which weekdays or weekends are covered. Short-term metrics such as D1 or D3 may serve as proxies, but must never be presented as D7, D30, or long-term retention.
5. **Insufficient Sample Size**: Report current sample size, observed effect, confidence interval, progress toward target sample size, and estimated time to completion; never call a winner. When MDE, baseline, or variance is missing, provide scenario ranges with explicitly stated assumptions instead of halting analysis.
6. **Missing Fields**: Substitute the closest semantically equivalent proxy metric, clearly documenting the substitution and bias risks. Merge small-sample segments into higher-level cohorts to avoid unstable breakdowns.
7. **Outlier Handling**: Trim or exclude outliers only when rules are predefined and unfiltered results are retained as a sensitivity comparison; never drop data ad hoc to achieve significance.

Every degraded report must briefly list: `Data Sufficiency`, `Applied Degradation`, `Supported Conclusions`, `Unsupported Conclusions`, and `Data or Time Needed for Full Standard`. Degradation relaxes analytical granularity and steps, never factual accuracy or trustworthiness standards.

---

## Metric Definition Addendum: Canvas Heatmaps & Rage Clicks (A32)

> This section clarifies three frequently misstated definitions for web game / level scenarios. Where older text conflicts, this section and `references/cli.md` take precedence.

1. **`rage_click` threshold**: Same Canvas element, 2-second sliding window, Euclidean distance ≤ 30px from the burst origin per click, triggered on the **5th click** within the window (i.e., "more than 4 clicks"). Always state "2s / 30px / > 4 clicks (triggered on the 5th click)"; **never** write "4 or more clicks", which is off by one from the implementation.
2. **`rage_click` query path**: **No standalone backend route** exists; all queries go through `POST /api/ai/apps/{app_id}/analytics/query` (requires `panels`), with CLI equivalent `loopie query`. Never document `rage_click` as a standalone endpoint.
3. **Canvas `dead_click` does not exist**: In `game` mode, Canvas clicks do not emit standard `click` events, and the SDK has removed Canvas `dead_click`. Neither frontend nor AI may infer or compute it. Use only `heatmap_grid_snapshot` (32×32, `cell = row * 32 + col`) for spatial distribution, and never infer button semantics from pixel percentages.

---

## Part I: A/B Experimentation Statistics

> Source: *Trustworthy Online Controlled Experiments*, Ron Kohavi, Diane Tang, Ya Xu

---

### Experiment Design

#### [How to Design an Overall Evaluation Criterion (OEC) Balancing Short-Term and Long-Term Goals?] (Append: Data Acquisition Suffix)
```text
How to design an Overall Evaluation Criterion (OEC) that balances short-term and long-term goals?
1. Identify long-term business objectives (e.g., user growth, profit margin) and clarify whether they are directly measurable within a short experiment window (typically 1-2 weeks).
2. Find high-sensitivity, short-term attributable leading surrogate metrics for those long-term objectives.
3. Construct the Overall Evaluation Criterion (OEC): if multiple objectives exist, combine them into a composite score via weighted formula while ensuring the OEC resists gaming ("gameability").
---
Theoretical Foundation:
Ron Kohavi et al. define OEC in Trustworthy Online Controlled Experiments: "If you use multiple metrics to measure success for an experiment, ideally you may want to combine them into an Overall Evaluation Criterion (OEC), which is believed to causally impact long-term objectives."

OEC bridges the gap between short-term experiments and long-term business goals by forcing organizations to formalize metric tradeoffs upfront. An effective OEC must be: Measurable, Attributable, and Sensitive and Timely.

Formulation: $OEC = \alpha \times M_1 + \beta \times M_2 + ...$, where weights $\alpha, \beta$ reflect each metric's business priority toward long-term objectives.

Agent Role: Using the provided business goal docs, extract behavioral metrics measurable within 2 weeks, evaluate their validity as leading indicators of long-term goals, and propose a game-resistant OEC formula.
---
Source:
Trustworthy Online Controlled Experiments, Ron Kohavi, Diane Tang, Ya Xu — Part II, Chapter 7 "Metrics for Experimentation and the Overall Evaluation Criterion"
```

#### [How to Correctly Calculate Sample Size for Minimum Detectable Effect (MDE)?] (Append: Data Acquisition Suffix)
```text
How to correctly calculate sample size to satisfy Minimum Detectable Effect (MDE)?
1. Determine the Minimum Detectable Effect ($\delta$)—the smallest improvement considered practically meaningful by the business.
2. Estimate the historical variance $\sigma^2$ of the target metric. For heavily skewed metrics (e.g., long-tail revenue), apply log transformation or capping first to reduce skewness.
3. Apply the sample size formula to estimate total required samples $N$, ensuring at least 80% statistical power and controlling Type I error at 5%.
4. Set a minimum experiment duration (recommended at least one full calendar week, e.g., 7 or 14 days); do not stop early even if target sample size is reached ahead of schedule.
---
Theoretical Foundation:
Kohavi et al. provide the sample size approximation: "The total number of samples you need to achieve 80% power can be derived from the power formula above, and is approximately: $N = \frac{16 \sigma^2}{\delta^2}$."

Statistical sensitivity depends on sample size and metric variance: smaller $\delta$ (detecting subtler gains) or larger $\sigma^2$ (noisier metrics) demands more samples. Underpowered traffic causes Type II errors (missing true effects).

Agent Role: Request historical baseline variance $\sigma^2$ and MDE $\delta$, compute the minimum total sample size, and recommend capping or transformation if the metric is heavily skewed (such as revenue per user).
---
Source:
Trustworthy Online Controlled Experiments, Ron Kohavi, Diane Tang, Ya Xu — Part V, Chapter 17 "The Statistics behind Online Controlled Experiments"
```

---

### Experiment Trustworthiness Verification

#### [How to Detect Experiment Split Defects Using Sample Ratio Mismatch (SRM) Testing?] (Append: Data Acquisition Suffix)
```text
How to detect experiment traffic-splitting defects using Sample Ratio Mismatch (SRM)?
1. Obtain the intended traffic allocation ratio between Control and Treatment (e.g., 50:50).
2. Retrieve actual analyzed user counts per variant.
3. Run a chi-squared goodness-of-fit test measuring deviation between observed and expected counts: $\chi^2 = \sum \frac{(O_i - E_i)^2}{E_i}$.
4. If $p\text{-value} < 0.001$, flag an SRM anomaly, investigate funnel discrepancies caused by redirects, delayed activation, or bot filtering, and immediately halt all business metric interpretation.
---
Theoretical Foundation:
Kohavi et al. identify SRM as the primary trustworthiness guardrail: "The Sample Ratio Mismatch (SRM) metric looks at the ratio of users between two variants... When the p-value for the Sample Ratio metric is low, there is a sample ratio mismatch (SRM), and all other metrics are probably invalid."

They further warn: "An SRM check is critical. Even a small imbalance can cause a reversal in the Treatment effect. SRMs are commonly due to missing users that are either extremely good, such as heavy users, or extremely bad, those users with no click count."

SRM is a fundamental yet highly effective guardrail for detecting systematic corruption in traffic assignment.

Agent Role: Run the chi-squared test on provided variant counts; if statistically significant SRM is found, emit a red alert, halt downstream business metric analysis, and direct the user to debug the data pipeline.
---
Source:
Trustworthy Online Controlled Experiments, Ron Kohavi, Diane Tang, Ya Xu — Part V, Chapter 21 "Sample Ratio Mismatch and Other Trust-Related Guardrail Metrics"
```

#### [How to Set Guardrail Metrics That Protect Core Experience and System Performance?] (Append: Data Acquisition Suffix)
```text
How to set guardrail metrics that protect core experience and system performance?
1. Identify critical system and experience metrics that must never be degraded by an experiment (e.g., page load latency, JavaScript error rate, client crash rate, error count).
2. Convert them into higher-sensitivity variants—for example, transforming "crashes per user" into a binary "whether the user experienced a crash during the experiment"—to detect regressions faster.
3. During experiment analysis, check guardrail metrics for significant degradation before inspecting goal metrics.
4. If a guardrail regresses negatively, enforce a tradeoff review to evaluate whether experiment gains justify the guardrail cost.
---
Theoretical Foundation:
Kohavi et al. highlight the role of guardrails: "Many organizational guardrail metrics are similar to latency, sensitive metrics that measure phenomena known to impact the goal or driver metrics, but that most teams should not be affecting."

Independent of experiment-specific OECs, guardrails fall into two categories: (1) Business protection (revenue floors, unsubscribe ceilings) and (2) Experiment trustworthiness (SRM, crash rates).

Agent Role: Isolate guardrail metrics from experiment outputs and inspect their $p$-values and deltas $\Delta$ first. On significant degradation (e.g., crash rate increase with $p < 0.05$), emit a blocking warning and pause experiment launch conclusions.
---
Source:
Trustworthy Online Controlled Experiments, Ron Kohavi, Diane Tang, Ya Xu — Part II, Chapter 6 "Organizational Metrics (Guardrail Metrics)"
```

#### [How to Avoid Simpson's Paradox When Combining Multi-Phase Experiment Data?] (Append: Data Acquisition Suffix)
```text
How to avoid Simpson's Paradox when combining data across multiple experiment ramp-up phases?
1. Check whether traffic allocation changed during the experiment (e.g., ramping up from 1% to 50%).
2. If allocation changed, never pool raw data across different split phases to compute overall conversion rates.
3. Split data into constant-ratio phases and compute Treatment vs. Control lift $\Delta$ separately for each phase.
4. To synthesize an overall estimate, combine per-phase deltas using phase-level weighting rather than pooling raw numerators and denominators.
---
Theoretical Foundation:
Kohavi et al. warn about Simpson's Paradox: "If an experiment goes through ramp-up... combining the results can result in directionally incorrect estimates of the Treatment effects... This phenomenon is called Simpson's paradox because it is unintuitive."

For example, in an ad test: during 1% ramp-up, Treatment CTR is 2% vs. Control 1.5%; during 50% ramp-up, Treatment CTR is 1.8% vs. Control 1.4%. Treatment wins in both phases, yet naive pooling can paradoxically show Control higher due to shifting phase traffic weights.

Agent Role: Automatically detect traffic-ratio step changes in time-series data. When detected, segment into stationary phases, compute lifts independently, explain why naive pooling fails, and apply phase-weighted aggregation.
---
Source:
Trustworthy Online Controlled Experiments, Ron Kohavi, Diane Tang, Ya Xu — Part I, Chapter 3 "Twyman's Law and Experimentation Trustworthiness"
```

#### [How to Handle the Multiple Testing Problem When Monitoring Many Metrics?] (Append: Data Acquisition Suffix)
```text
How to handle the Multiple Testing Problem when monitoring a large number of metrics?
1. Before launching the experiment, partition monitored metrics into three tiers: Tier 1 (primary target metrics expected to move), Tier 2 (secondary metrics possibly affected indirectly), and Tier 3 (background monitoring metrics unlikely to be affected).
2. Assign stricter significance thresholds by tier: Tier 1 $\alpha = 0.05$, Tier 2 $\alpha = 0.01$, Tier 3 $\alpha = 0.001$.
3. Declare statistical significance only when a metric's $p\text{-value}$ falls below its tier threshold.
4. Treat Tier 3 fluctuations that only clear $0.05$ as false-positive noise rather than over-interpreting them.
---
Theoretical Foundation:
Kohavi et al. explain: "When testing multiple things in parallel, the number of false discoveries increases. This is called the 'multiple testing' problem... Apply tiered significance levels to each group (e.g., 0.05, 0.01 and 0.001 respectively)."

From a Bayesian viewpoint, metrics with low prior probability of movement require stronger evidence (smaller $p$-values). Observing 100 metrics simultaneously under a true null still yields ~5 "significant" hits at $\alpha = 0.05$.

Agent Role: Require pre-tiering of metrics during large-scale exploration, filter and highlight genuinely significant shifts by tier thresholds, and suppress routine false positives.
---
Source:
Trustworthy Online Controlled Experiments, Ron Kohavi, Diane Tang, Ya Xu — Part V, Chapter 17 "The Statistics behind Online Controlled Experiments"
```

#### [How to Detect and Isolate Cross-Variant Interference from Network Effects?] (Append: Data Acquisition Suffix)
```text
How to detect and isolate cross-variant interference (SUTVA violation) caused by network effects?
1. Assess whether a shared medium connects Treatment and Control (e.g., social graph friendships, two-sided marketplace inventory, shared ad budgets).
2. For shared-resource competition (e.g., ad budgets), split budgets strictly across variants or apply time-based randomization (switchback designs).
3. For social spillover effects, apply network-cluster randomization—assigning tightly connected user clusters to the same variant to prevent information leakage into Control.
4. During analysis, compare Treatment-Treatment edge interactions against Control-Control edge interactions to estimate unbiased incremental lift.
---
Theoretical Foundation:
Kohavi et al. describe network interference: "Interference happens through a medium connecting the Treatment and Control groups. You can remove potential interference by identifying the medium and isolating each variant... To create isolation, you must consider other experimental designs to ensure that your Treatment and Control units are well separated."

SUTVA (Stable Unit Treatment Value Assumption) requires each unit's outcome to depend solely on its own treatment assignment. In social networks or marketplaces, Treatment behavior spills over into Control, diluting or inflating estimates.

Agent Role: Check whether the product involves social interaction or shared inventory. If so, recommend alternative randomization units (geo isolation, cluster splitting) and account for leakage bias in reporting.
---
Source:
Trustworthy Online Controlled Experiments, Ron Kohavi, Diane Tang, Ya Xu — Part V, Chapter 22 "Leakage and Interference between Variants"
```

#### [How to Apply Twyman's Law to Investigate Unexpected Extreme Experiment Results?] (Append: Data Acquisition Suffix)
```text
How to apply Twyman's Law when encountering unexpectedly extreme experiment results?
1. Adopt healthy skepticism: whether observing a massive positive lift or catastrophic drop, resist inventing a business narrative immediately—trigger instrumentation and data-pipeline checks first.
2. Break down results by platform and key dimensions (e.g., iOS, Android, Web) to check whether one anomalous slice is skewing the global mean.
3. Run reverse checks or cross-comparisons to confirm logging parity—for example, whether redirect latency causes differential data loss across variants.
4. Accept and interpret the result only after ruling out system bugs (duplicate firing, unfiltered bot traffic, invalid clicks, trigger bugs).
---
Theoretical Foundation:
Kohavi et al. emphasize Twyman's Law: "We believe in the skepticism implied by Twyman's Law: Any figure that looks interesting or different is usually wrong... Experience tells us that many extreme results are more likely to be the result of an error in instrumentation (e.g., logging), loss of data (or duplication of data), or a computational error."

For instance, a 300% button CTR jump is far more likely caused by duplicate event firing, redirect click double-counting, or bot traffic landing unevenly in Treatment.

Agent Role: Automatically scan A/B results for anomalies exceeding historical bounds (e.g., >50% single-day conversion jump). Instead of celebrating, initiate telemetry verification and multi-dimensional slicing to uncover hidden defects.
---
Source:
Trustworthy Online Controlled Experiments, Ron Kohavi, Diane Tang, Ya Xu — Part I, Chapter 3 "Twyman's Law and Experimentation Trustworthiness"
```

---

## Part II: Product Management & Demand Validation

> Source: *Escaping the Build Trap*, Melissa Perri

---

### Organizational Diagnosis

#### [How to Diagnose Whether a Team Is Stuck in the "Build Trap"?] (Append: Data Acquisition Suffix)
```text
How to diagnose whether a team is stuck in the "Build Trap"?
1. Audit success criteria: inspect current KPIs/OKRs to check whether they emphasize "features shipped", "story points completed", or "release velocity" over actual user outcomes.
2. Trace user value links: ask the team to explain the last three shipped features—what concrete user problem each solved and what data supports the impact.
3. Review incentives and communication: examine how the company defines "success"—rewarding on-time feature delivery versus rewarding measurable business outcomes.
4. Deliver a diagnostic report quantifying the imbalance between Outputs and Outcomes with concrete remediation steps.
---
Theoretical Foundation:
Melissa Perri describes the build trap in Escaping the Build Trap: "I was so focused on shipping features and developing as many cool ideas... that I didn't even think about the outcome of those features. I wasn't connecting the goals of my company or the needs of my users back to my work."

The build trap occurs when organizations equate software output with value creation. Escaping it requires realigning around the Value Exchange System: products exist to create measurable value for both users and the business.

Agent Role: Act as an organizational diagnostic advisor—elicit roadmap, KPIs, and recent shipments, pinpoint build-trap symptoms, and guide the shift toward outcome-driven product management.
---
Source:
Escaping the Build Trap, Melissa Perri — Part I, Chapter 1 "The Value Exchange System"
```

#### [How to Use the Product Kata for Lean Product Discovery?] (Append: Data Acquisition Suffix)
```text
How to use the Product Kata for lean product discovery?
1. Clarify the Goal: establish a strategic business or product goal verified as an outcome metric rather than an output metric.
2. Assess Current State: describe where the product stands relative to the goal using data or research.
3. Identify Obstacles: pinpoint the biggest user problem or business obstacle blocking the goal.
4. Design a Solution: brainstorm solutions targeting the top obstacle—never jump straight to solutions without identifying obstacles first.
5. Formulate a Hypothesis & Experiment: state the expected result and run the experiment.
6. Validate & Learn: compare actual outcomes against the hypothesis, document learnings, and decide whether to iterate or advance.
---
Theoretical Foundation:
Perri introduces the Product Kata as a structured mindset: "The Product Kata is the process by which we uncover the right solutions to build. It's a systematic way that teaches product managers to approach building products from a problem-solving standpoint."

Core principle: reduce risk under high uncertainty through learning loops. Every Kata cycle centers on: "What do we need to learn next to reach our goal?"

Agent Role: Act as an agile coach walking the user step by step through the Kata, preventing premature leaps to solutions before obstacles are clearly articulated, and designing tight learning loops.
---
Source:
Escaping the Build Trap, Melissa Perri — Part IV, Chapter 15 "The Product Kata"
```

---

### Demand Validation Experiments

#### [How to Design a "Concierge Experiment" to Validate Demand?] (Append: Data Acquisition Suffix)
```text
How to design a "Concierge Experiment" to validate demand?
1. Define the high-value hypothesis: articulate the core customer pain point or value proposition being tested.
2. Design a manual service workflow: strip away all software engineering and deliver the end result to customers completely manually.
3. Recruit early users: select a small set of willing seed customers and transparently explain that this is an early manual service.
4. Gather feedback and iterate: observe closely what users value most during hands-on delivery and refine the service model through high-touch feedback.
5. Plan automation: once manual delivery proves genuine value, distill standardized requirements for engineering.
---
Theoretical Foundation:
Perri explains the Concierge Experiment: "Concierge experiments deliver the end result to your client manually, but they do not look like the final solution at all... By taking on the work yourself, you can learn how to build the software correctly the first time."

Its key strength is gathering authentic customer feedback at minimal cost. Although it does not scale, it prevents investing heavy engineering resources before validating the value hypothesis.

Agent Role: Act as an experiment designer helping decompose complex software ideas into pure manual workflows, defining observation metrics, feedback loops, and clear success criteria.
---
Source:
Escaping the Build Trap, Melissa Perri — Part IV, Chapter 18 "Solution Exploration"
```

#### [How to Use a "Wizard of Oz" Experiment for Larger-Scale Demand Testing?] (Append: Data Acquisition Suffix)
```text
How to use a "Wizard of Oz" experiment for larger-scale demand testing?
1. Build a convincing frontend: design a realistic product interface or landing page delivering a standard user experience.
2. Operate manually behind the scenes: write no backend automation; fulfill incoming frontend requests manually.
3. Monitor conversion and retention: promote the frontend at broader scale to validate market demand via real conversion rates.
4. Set stop conditions: define clear time or volume limits to avoid sustaining costly manual backend operations indefinitely.
---
Theoretical Foundation:
Perri distinguishes Wizard of Oz from Concierge experiments: "The idea behind the Wizard of Oz is that, unlike the concierge experiment, it looks and feels like a real, finished product. Customers don't know that, on the backend, it's all manual. Someone is pulling the strings—just like the Wizard of Oz."

Wizard of Oz creates a finished frontend illusion powered by manual backend work, enabling larger-scale demand validation without premature backend engineering investment.

Agent Role: Help determine which frontend surfaces must appear realistic, which backend logic can be simulated manually, and set strict tracking metrics and stop thresholds.
---
Source:
Escaping the Build Trap, Melissa Perri — Part IV, Chapter 18 "Solution Exploration"
```

---

### Product Communication & Strategy

#### [How to Shift Product Reporting from "Output-Focused" to "Outcome-Focused"?] (Append: Data Acquisition Suffix)
```text
How to shift product reporting from "output-focused" to "outcome-focused"?
1. Audit current updates: review recent product reports and flag statements that merely list "what features were shipped".
2. Link to Strategic Intents: require tying each release to company- or product-level business goals (e.g., improving retention, lowering CAC).
3. Restructure the narrative: rewrite updates using "What we did -> What data changed -> Actual business goal contribution -> Next learning/action".
4. Tailor reporting cadence by audience: executives receive financial and strategic outcomes; teams review experiment learnings and iteration outcomes.
---
Theoretical Foundation:
Perri highlights why transformations relapse: "Many companies fall back into bad habits because they have not figured out how to consistently communicate progress across the company in the form of outcomes. When leaders do not see progress toward goals, they quickly resort to their old ways."

Align outcomes across Quarterly Business Reviews, Product Initiative Reviews, and Release Reviews—matching detail level to each stakeholder tier.

Agent Role: Act as a communication coach reviewing draft reports, flagging output-oriented phrasing, and reframing them around measurable data and business outcomes.
---
Source:
Escaping the Build Trap, Melissa Perri — Part V, Chapter 20 "Outcome-Focused Communication"
```

#### [How to Define Product Vision and Cascade Strategic Alignment?] (Append: Data Acquisition Suffix)
```text
How to define product vision and cascade strategic alignment?
1. Articulate Company Vision: define long-term value direction and purpose.
2. Set Strategic Intents: distill 1-3 top-level business challenges required to realize the vision (e.g., enter a new market, raise overall retention to X%).
3. Plan Product Initiatives: translate strategic intents into product exploration themes answering "which user problems can the product solve to meet this business challenge?"
4. Define Options & Team Goals: brainstorm concrete solution options and assign short-term measurable team goals to validate them.
---
Theoretical Foundation:
Perri outlines the four-level strategy cascade: "We need a cadence of communicating strategy that matches our strategic framework. Remember our four levels of strategy: vision, strategic intent, product initiatives, and options. Each of these is on a different time horizon..."

Cascading alignment keeps frontline experimentation synchronized with top-level vision while granting true team autonomy—aligned on direction, free to choose the path.

Agent Role: Guide top-down strategic decomposition from vision to options, validating logical linkage between Product Initiatives and Strategic Intents to produce a structured strategy tree.
---
Source:
Escaping the Build Trap, Melissa Perri — Part III, Chapters 12-14 & Part V, Chapter 20
```

---

## Part III: User Retention & Churn Analysis

> Source: *Fighting Churn with Data*, Carl S. Gold

---

### Churn Diagnosis

#### [How to Analyze Churn Rate via Single-Metric Cohort Analysis?] (Append: Data Acquisition Suffix)
```text
How to analyze churn rate using single-metric cohort analysis?
1. Extract a behavioral metric (e.g., posts created, active login days) alongside each user's churn label (yes/no).
2. Apply quantile-based discretization (e.g., deciles / 10 equal bins) to sort and group users into metric cohorts.
3. Compute the average metric value and average churn rate for each cohort.
4. Plot average metric value on the x-axis against churn rate on the y-axis, inspecting the curve for a "healthy threshold" (inflection point where churn drops sharply).
---
Theoretical Foundation:
Gold defines metric cohorts in Fighting Churn with Data: "A metric cohort is a cohort of customers defined by having similar values on a metric." True engagement metrics exhibit a strong inverse (often nonlinear) relationship with churn: "If customers who use a product less churn more, a group of relatively inactive customers should have a higher churn rate than a group of relatively active customers."

This reveals the practical impact of behavior on retention and identifies the minimum healthy usage threshold below which churn risk spikes.

Agent Role: Identify core behavioral metrics, bin users into 10 quantile cohorts, compute per-cohort churn rates, check skewness, and report the healthy inflection threshold.
---
Source:
Fighting Churn with Data, Carl S. Gold — Part II, Chapter 5 "Understanding churn and behavior with metrics"
```

#### [How to Design Ratio Metrics to Reveal True Perceived Customer Value?] (Append: Data Acquisition Suffix)
```text
How to design ratio metrics to reveal customers' true perceived value?
1. Select two related absolute metrics that individually hide unit value (e.g., Monthly Recurring Revenue [MRR] and delivered service volume such as call count).
2. Divide row-by-row to compute unit-cost ratio metrics (e.g., MRR per call).
3. Handle edge cases cleanly (exclude or explicitly flag nulls and zero denominators).
4. Evaluate churn correlation or run metric cohort analysis on the resulting ratio metric.
---
Theoretical Foundation:
Gold explains ratio metrics: "A ratio metric is a metric that is made by taking the ratio of the values of two other metrics... An effective recurring unit cost metric is created from the ratio of MRR to some outcome achieved by the customers. A recurring unit cost metric usually shows increasing churn with increasing unit cost."

Looking at MRR alone often produces the misleading conclusion that higher-paying customers churn less, whereas unit-cost ratios expose "high-pay, low-usage" customers—whose poor perceived value creates silent churn risk.

Agent Role: Scan billing and usage metrics, construct unit-cost/unit-value ratios, exclude zero-denominator anomalies, and evaluate correlation with churn.
---
Source:
Fighting Churn with Data, Carl S. Gold — Part II, Chapter 7 "Segmenting customers with advanced metrics"
```

#### [How to Use Percentage-of-Total Metrics to Assess Feature Module Health?] (Append: Data Acquisition Suffix)
```text
How to use percentage-of-total metrics to assess the health of different feature modules?
1. For multi-module products (e.g., content channels, distinct feature suites), compute per-customer usage in each sub-category.
2. Sum all sub-categories to obtain total activity (the denominator).
3. Divide each sub-category metric by total activity to obtain each module's percentage-of-total metric.
4. Evaluate whether these share metrics differentiate churn rates, revealing each module's health and true retention contribution.
---
Theoretical Foundation:
Gold notes: "Percentage of total metrics reveals the relative balance between a set of closely related, highly correlated activities."

In feature-rich products, raw activity metrics are heavily collinear. Percentage-of-total metrics control for overall volume, isolating whether skew toward or away from a specific feature predicts stronger retention or churn.

Agent Role: Identify parallel feature usage metrics, aggregate total activity, derive percentage-of-total features, and evaluate their retention signal.
---
Source:
Fighting Churn with Data, Carl S. Gold — Part II, Chapter 7 "Segmenting customers with advanced metrics"
```

#### [How to Use Behavioral Percentage-Change Metrics for Early Churn Warning?] (Append: Data Acquisition Suffix)
```text
How to use behavioral percentage-change metrics to catch early churn decline?
1. Choose a comparison start and end period (e.g., prior 4 weeks vs. most recent week).
2. Extract each customer's end-of-period value $Metric_{@end}$ and start-of-period value $Metric_{@start}$.
3. Compute relative decline or growth via percentage change:
   $$Percentage\_Change = \frac{Metric_{@end}}{Metric_{@start}} - 1.0$$
4. Analyze negative-change cohorts (activity decline), verify whether they exhibit elevated churn rates, and route them to an early-warning list.
---
Theoretical Foundation:
Gold highlights percentage change: "The percentage change is a ratio that takes the change in a metric over time and divides that change by the value of the metric at the start of the period."

Raw differences are misleading because they scale with baseline activity: a power user dropping from 100 to 90 (-10 absolute) carries far lower churn risk than a light user dropping from 5 to 0 (-5 absolute). Percentage change (-10% vs. -100%) captures this accurately.

Agent Role: Compute rolling period-over-period percentage changes for continuous behavioral metrics, spotlight sharply declining cohorts, plot churn-decline curves, and suggest interventions.
---
Source:
Fighting Churn with Data, Carl S. Gold — Part II, Chapter 7 "Segmenting customers with advanced metrics"
```

#### [How to Run Tiered High-Risk Customer Interventions Based on Cohort Analysis?] (Append: Data Acquisition Suffix)
```text
How to run tiered high-risk customer interventions based on cohort analysis?
1. From cohort analysis, identify the metric threshold where churn risk inflects upward.
2. Filter the latest active customer dataset for users falling below that healthy threshold.
3. Given operational resource limits, triage by risk tier (e.g., bottom 500 or middle-risk band) rather than intervening uniformly across all at-risk users.
---
Theoretical Foundation:
Gold emphasizes smart triage: "Define a segment of customers at risk of churn by choosing the metric level based on the result of your cohort analysis... You usually don't intervene to reduce churn with the most disengaged customers."

Completely disengaged users have high intervention cost and low save rates (they have already mentally left). Focusing retention resources on "on-the-fence" mid-risk users yields the highest ROI.

Agent Role: Extract the churn inflection threshold from cohort charts, filter active users below threshold, exclude completely dormant users, and output a prioritized intervention cohort with profiles.
---
Source:
Fighting Churn with Data, Carl S. Gold — Part II, Chapter 5 "Understanding churn and behavior with metrics"
```

---

### Churn Prediction Modeling

#### [How to Predict Customer Churn Probability Using Logistic Regression?] (Append: Data Acquisition Suffix)
```text
How to predict customer churn probability using Logistic Regression?
1. Assemble each customer's behavioral metric score vector $\bar{s}$ and historical churn labels.
2. Fit a logistic regression model on historical churn data to learn engagement weights $\bar{w}$ and an overall offset.
3. Compute each customer's latent engagement score: $E = \bar{s} \cdot \bar{w}$.
4. Map engagement through the sigmoid function to output retention/churn probability: $P = \frac{1}{1 + e^{-(E + offset)}}$.
---
Theoretical Foundation:
Gold explains: "Customer engagement cannot be measured directly, but you can estimate it from customer metrics... The logistic regression model includes an offset that allows a standard S curve to match any average retention probability."

Advantages of logistic regression: (1) outputs well-calibrated probabilities aligned with true churn rates; (2) interpretable coefficients for explaining retention drivers to stakeholders; (3) strong baseline for moderate feature sets.

Agent Role: Fit a logistic regression model (e.g., via scikit-learn), inspect feature weights to quantify behavioral impact, and output calibrated churn probabilities to guide differentiated retention spend.
---
Source:
Fighting Churn with Data, Carl S. Gold — Part III, Chapter 8 "Forecasting churn"
```

#### [How to Improve Churn Prediction Accuracy with XGBoost?] (Append: Data Acquisition Suffix)
```text
How to improve churn prediction accuracy using XGBoost?
1. Feed unscaled, ungrouped raw metric features directly into XGBoost (no standardization required).
2. Define a hyperparameter grid (tree depth, learning rate, subsample ratio, etc.) and tune via cross-validation.
3. Train the XGBoost classifier to capture nonlinear relationships and high-dimensional feature interactions.
4. Evaluate with AUC (for ranking quality) and Lift (for stakeholder communication), rather than plugging raw predicted probabilities directly into CLV formulas.
---
Theoretical Foundation:
Gold explains XGBoost's strengths and caveat: "XGBoost is a state-of-the-art machine learning model that uses an ensemble of decision trees and weights their predictions together to maximize accuracy."

Critical warning: "XGBoost doesn't necessarily give calibrated churn probability forecasts." Its raw scores are uncalibrated—ideal for ranking high-risk customers, not direct financial CLV math unless post-calibrated (Platt Scaling or Isotonic Regression).

Lift definition: "Lift is the ratio of the churn rate in the top decile (top 10% highest predicted risk customers) to the overall average churn rate in the dataset."

Agent Role: Configure grid-searched XGBoost training, evaluate AUC and Lift, produce risk-ranked lists, and explicitly warn that raw probabilities require calibration before financial modeling.
---
Source:
Fighting Churn with Data, Carl S. Gold — Part III, Chapter 9 "Forecast accuracy and machine learning"
```

#### [How to Calculate Customer Future Lifetime Value (FLV) from Churn Forecasts?] (Append: Data Acquisition Suffix)
```text
How to calculate customer Future Lifetime Value (FLV) using churn forecasts?
1. Obtain each customer's calibrated expected churn rate ($churn\_rate$).
2. Obtain each customer's recurring profit per period: $mRR = \text{gross margin} \times \text{recurring revenue}$.
3. Calculate expected remaining lifetime and Future Lifetime Value:
   - $\text{Expected Lifetime} = \frac{1}{churn\_rate}$
   - $\text{FLV} = \frac{mRR}{churn\_rate} - mRR$
4. Apply the FLV decision rule: if expected retention cost > FLV, do not intervene; if < FLV, retention investment is justified.
---
Theoretical Foundation:
Gold distinguishes FLV from traditional CLV: "FLV emphasizes the future view of CLV for retention, which ignores acquisition and past revenue and costs."

Traditional CLV includes sunk historical costs, whereas retention decisions depend strictly on future value. FLV sets the exact budget ceiling: if FLV = \$150, maximum justifiable save spend (discounts, support time) is \$150.

Agent Role: Convert calibrated churn probabilities into expected remaining lifetime, combine with customer unit margin to compute real-time FLV, and output maximum retention budget per customer.
---
Source:
Fighting Churn with Data, Carl S. Gold — Part III, Chapter 8 "Forecasting churn"
```

---

## Part IV: Growth Experimentation Framework

> Source: *Hacking Growth*, Sean Ellis & Morgan Brown

---

### PMF Validation & Metric Systems

#### [How to Validate Whether Our Product Has Achieved Product/Market Fit (PMF)?] (Append: Data Acquisition Suffix)
```text
How to validate whether our product has achieved Product/Market Fit (PMF)?
1. Target recently active core users with the "Must-Have Survey".
2. Ask the core question: "How disappointed would you be if this product no longer existed tomorrow?" with four options: Very disappointed, Somewhat disappointed, Not disappointed, No longer use.
3. Compute the share of respondents answering "Very disappointed".
4. If >= 40% answer "Very disappointed", the product has achieved PMF and is ready for aggressive growth scaling; if < 40%, focus on core value refinement or audience repositioning.
---
Theoretical Foundation:
Sean Ellis's Must-Have Survey from Hacking Growth: "The Must-Have Survey begins with the question: 'How disappointed would you be if this product no longer existed tomorrow?'" and "if 40 percent or more of responses are 'very disappointed,' then the product has achieved sufficient must-have status, which means the green light to move full speed ahead gunning for growth."

The 40% benchmark comes from Ellis's empirical work across early-stage teams. Spending on acquisition before fixing a leaky bucket only creates illusory growth.

Agent Role: Help design automated user surveys, track response distribution, and—when "Very disappointed" is below 40%—cross-analyze "Somewhat disappointed" segments to recommend product and positioning adjustments.
---
Source:
Hacking Growth, Sean Ellis & Morgan Brown — Part I, Chapter 2 "Determining If Your Product Is Must-Have"
```

#### [How to Establish a Single North Star Metric for the Growth Team?] (Append: Data Acquisition Suffix)
```text
How to establish a single North Star Metric for the growth team?
1. Decompose the business Growth Equation, mapping all key acquisition and conversion levers.
2. Identify the variable that most directly captures users receiving the product's "Must-Have" core value.
3. Eliminate vanity metrics that do not reflect real user value (e.g., cumulative signups, raw PV/UV).
4. Establish one long-term metric as the North Star Metric (e.g., Airbnb "Nights Booked", WhatsApp "Messages Sent") to align the entire growth organization.
---
Theoretical Foundation:
Ellis and Brown define the North Star criteria: "The North Star should be the metric that most accurately captures the core value you create for your customers... Which of the variables in your growth equation best represents the delivery of that must-have experience?"

Example: "For WhatsApp, the aha moment is the ability to send unlimited messages... WhatsApp's North Star was therefore the number of messages sent, rather than, say, daily active users."

The North Star keeps teams focused on sustainable value creation instead of vanity spikes.

Agent Role: Audit business logic and dashboards, strip vanity metrics, correlate candidate metrics against long-term revenue and retention, recommend a North Star Metric, and set up daily tracking.
---
Source:
Hacking Growth, Sean Ellis & Morgan Brown — Part I, Chapter 3 "Identifying Your Growth Levers"
```

---

### Experiment Prioritization & Activation

#### [How to Scientifically Prioritize a Backlog of Growth Experiment Ideas?] (Append: Data Acquisition Suffix)
```text
How to scientifically prioritize a backlog of growth experiment ideas?
1. Consolidate all team growth ideas into a single Experiment Pipeline.
2. Score each idea from 1 to 10 across three dimensions:
   - Impact: expected lift on the target metric.
   - Confidence: likelihood of success based on historical data and evidence.
   - Ease: engineering, design, and operational simplicity to implement.
3. Compute the composite ICE score: $ICE = \frac{Impact + Confidence + Ease}{3}$.
4. Rank ideas strictly by ICE score descending, executing top scorers first to maintain high testing tempo.
---
Theoretical Foundation:
Ellis and Brown introduce ICE scoring: "The ICE score system... submitter should rate each idea on a ten-point scale, across each of the following three criteria: the idea's potential impact, the submitter's level of confidence in how effective it will be, and how easy it will be to implement."

Ideas are cheap; execution and testing are expensive. ICE provides a lightweight quantitative framework that replaces subjective debate and surfaces high-ROI "low-hanging fruit".

Agent Role: Act as an experiment hub, benchmark proposals against historical outcomes, suggest reference I/C/E scores, and output a dynamically prioritized ROI queue.
---
Source:
Hacking Growth, Sean Ellis & Morgan Brown — Part I, Chapter 4 "Testing at High Tempo"
```

#### [How to Discover the Product's Aha Moment?] (Append: Data Acquisition Suffix)
```text
How to discover the Aha Moment that makes users love the product?
1. Query user logs to isolate the most frequently active, steadily retained core user cohort.
2. Trace their early post-signup behavioral paths to identify specific action combinations completed early on (e.g., adding N friends, sending N messages).
3. Run correlation analysis to confirm which early action combinations strongly predict long-term retention.
4. Set the discovered Aha Moment as the primary activation target and design A/B tests guiding new users to reach it on Day 1.
---
Theoretical Foundation:
Ellis and Brown explain: "The aha moment is the point at which users really understand the core value of the product... why that product is a 'must-have'." Facebook's classic finding: "For Facebook, once the growth team realized that the aha moment for their users was... adding at least seven friends within their first ten days... all of its efforts were directed at tweaking the site in order to motivate people to friend more people."

Other classic examples: Slack found 93% of teams sending 2,000 messages retained long-term; Twitter found users following 30 accounts in Week 1 showed dramatically higher long-term engagement.

Agent Role: Apply association rule mining to behavioral logs to uncover early action patterns most correlated with long-term retention, outputting candidate Aha Moment paths for onboarding funnels.
---
Source:
Hacking Growth, Sean Ellis & Morgan Brown — Part II, Chapter 6 "Hacking Activation"
```

#### [How to Diagnose New-User Drop-Offs and Improve Activation Conversion?] (Append: Data Acquisition Suffix)
```text
How to diagnose new-user drop-off steps and improve activation conversion?
1. Map every granular step a new user must take from first visit to experiencing the Aha Moment.
2. Segment users by acquisition channel (search, social, referral) and build channel-specific activation funnels.
3. Compute step-to-step conversion rates to locate the steepest drop-off bottlenecks.
4. Trigger micro-surveys at high-drop-off steps to uncover psychological friction, then run targeted A/B tests to remove obstacles.
---
Theoretical Foundation:
Ellis and Brown outline funnel analysis: "The first step in hacking activation is to identify each point in your customers' journey toward the aha moment... calculate the conversion rates for each of the steps... and segment users by the channel through which they arrive."

Channel-segmented funnels turn vague bounce rates into actionable UI friction points—for example, paid-ad visitors often drop off at signup when ad promises diverge from product reality.

Agent Role: Generate multi-dimensional channel funnels from telemetry, flag abnormal step drop-offs, and draft hypothesis-driven optimization experiments.
---
Source:
Hacking Growth, Sean Ellis & Morgan Brown — Part II, Chapter 6 "Hacking Activation"
```

#### [How to Use "Positive Friction" Steps to Boost New-User Activation?] (Append: Data Acquisition Suffix)
```text
How to use "Positive Friction" steps to boost new-user activation?
1. Identify complex concepts or user preferences that must be communicated or collected to unlock core product value.
2. Challenge the reflex to blindly strip every step; design engaging "positive friction" steps that build momentum and flow.
3. Use gamified onboarding (learn flows) or progressive profiling that turns dry data collection into rewarding micro-achievements.
4. A/B test whether adding these steps increases the share of users reaching the Aha Moment.
---
Theoretical Foundation:
Ellis and Brown debunk the "less friction is always better" myth: "Creating positive friction is a delicate art of putting manageable, ideally engaging steps in the path of visitors that help them understand what the value is and get to the aha moment with greater predictability." And: "Videogame developers have honed the practice... providing a psychological reward (the satisfaction of a completed profile)."

Not all friction is harmful. When steps clarify value and reward completion, they deepen investment and lift activation.

Agent Role: Analyze form abandonment dwell time and exits, design A/B tests comparing ultra-minimal signup against gamified progressive onboarding, and suggest motivating copy.
---
Source:
Hacking Growth, Sean Ellis & Morgan Brown — Part II, Chapter 6 "Hacking Activation"
```

#### [How to Measure Retention Rigorously and Identify High-Retention Behavioral Traits?] (Append: Data Acquisition Suffix)
```text
How to measure product retention rigorously and identify high-retention behavioral traits?
1. Group users by acquisition date (daily, weekly, or monthly) to build a Cohort Retention view.
2. Track each cohort's retention curve at Day 1, Day 7, Day 30, and beyond—checking whether curves flatten rather than decaying to zero.
3. Compare cohorts across time; if a specific cohort plunges, immediately audit channel quality and product regressions during that window.
4. Advanced split: segment cohorts by early core behaviors to identify which patterns produce strong flattening or "smile" retention curves.
---
Theoretical Foundation:
Ellis and Brown emphasize cohort analysis: "Cohort analysis, which is dividing your customers or users into distinctive groups by a common trait... The most basic way is by the time of acquisition, meaning the date they signed up... tracking retention by cohorts allows teams to discover the overall health of the customer base."

Aggregate retention or active user totals mask differences between early and recent cohorts. Cohort analysis is the "X-ray" of retention—stripping out new-user acquisition noise to reveal true staying power.

Agent Role: Query time- and behavior-based retention matrices via SQL, chart retention decay curves, and highlight outlier cohorts with superior retention.
---
Source:
Hacking Growth, Sean Ellis & Morgan Brown — Part II, Chapter 7 "Hacking Retention"
```

#### [How to Evaluate and Design Viral Loops and Sharing Mechanics?] (Append: Data Acquisition Suffix)
```text
How to evaluate and design viral loops and sharing mechanics?
1. Map the product's organic viral loop, listing every touchpoint where existing users invite new users.
2. Track and calculate the Viral Coefficient (K-factor): $K = i \times c$
   - $i$ = average invitations sent per user
   - $c$ = average conversion rate of invited recipients
3. If $K > 1$, the product achieves self-sustaining exponential growth; even when $0 < K < 1$, virality lowers blended CAC.
4. Optimize the three viral levers (Payload, Frequency, Conversion) via two-sided incentive experiments (e.g., Dropbox storage referrals) to lift $i$ and $c$.
---
Theoretical Foundation:
Ellis and Brown give the viral equation: "VIRAL COEFFICIENT (K) = INVITES SENT OUT BY CUSTOMERS × THE PERCENTAGE OF THOSE INVITED WHO ACCEPT THE INVITE"

And the prerequisite: "The virality of any product is controlled by three factors... If your product isn't delivering value, if it doesn't deliver the aha moment—then no viral loop strategy is going to help you."

Virality combines probability math with psychology—only effective atop a proven Aha Moment.

Agent Role: Track invite share rates and landing-page conversions, compute K-factor trends, and recommend landing-page ($c$) or share-trigger ($i$) optimizations when bottlenecks appear.
---
Source:
Hacking Growth, Sean Ellis & Morgan Brown — Part II, Chapter 5 "Hacking Acquisition" & Chapter 8 "Hacking Referral"
```

---

## Part V: Product-Led Growth (PLG) Strategy

> Source: *Product-Led Growth*, Wes Bush

---

### GTM Strategy Selection

#### [How to Choose the Right GTM Strategy (Free Trial vs. Freemium)?] (Append: Data Acquisition Suffix)
```text
How to choose the right GTM strategy (Free Trial vs. Freemium) for my product?
1. Gather market context, target audience profile, product complexity, and R&D cost structure.
2. Apply the MOAT framework:
   - Market Strategy: Dominant, Disruptive, or Differentiated?
   - Ocean Conditions: fiercely competitive Red Ocean or uncontested Blue Ocean?
   - Audience: Top-down sales motion or Bottom-up adoption?
   - Time-to-Value: how quickly can a user experience core value?
3. Recommend the optimal model—Free Trial, Freemium, or Hybrid—with clear reasoning.
---
Theoretical Foundation:
Wes Bush introduces the MOAT framework: "To make the right choice, you need a decision framework to compare the free-trial, freemium, and demo models. In this chapter, we'll walk through my MOAT framework to help you pick the right go-to-market strategy for your business."

Freemium requires a large Total Addressable Market ($TAM$): $Revenue = Conversion\_Rate \times TAM \times ARPU$—with small $TAM$, Freemium cannibalizes potential paying users. Free Trial fits feature-rich products with quick value proof; Freemium fits network-effect products or value that compounds over time.

Agent Role: Collect market, audience, and product context, score all four MOAT dimensions in a comparison matrix, and recommend a concrete GTM model with risk mitigations.
---
Source:
Product-Led Growth, Wes Bush — Part I, Chapter 2 "Choose Your Weapon—Free Trial, Freemium, or Demo?" & Chapter 6 "Choose Your Product-Led Growth Model with the MOAT Framework"
```

---

### Value Delivery & Onboarding Optimization

#### [How to Build the Core Value Foundation of Product-Led Growth (PLG)?] (Append: Data Acquisition Suffix)
```text
How to build the core value foundation of Product-Led Growth (PLG)?
1. Input positioning statements, core feature list, marketing collateral, and retention metrics.
2. Deconstruct using the UCD framework:
   - Understand your value: clarify the core Job-to-be-Done the product solves.
   - Communicate perceived value: audit website, pricing, and landing pages to ensure clear, accurate communication.
   - Deliver on what you promise: verify whether actual product experience fulfills marketing promises.
3. Identify breaks in the U-C-D chain and propose iterations aligning expectations with reality.
---
Theoretical Foundation:
Bush presents UCD as the PLG bedrock: "In this section, we'll go through the UCD framework, which shows you how to build a solid foundation for your product-led business... Each step builds on the other: Understand your value. Communicate the perceived value of your product. Deliver on what you promise."

Churn most commonly stems from a mismatch between promised value and experienced value—whether from misunderstanding needs (U break), overpromising (C break), or underdelivering (D break).

Agent Role: Compare marketing-promised expectations against actual product outcomes, quantify alignment, pinpoint breaks in U, C, or D, and prescribe corrective actions.
---
Source:
Product-Led Growth, Wes Bush — Part II, Chapter 7 "Build a Product-Led Foundation"
```

#### [How to Evaluate and Optimize New-User Time-to-Value (TTV)?] (Append: Data Acquisition Suffix)
```text
How to evaluate and optimize new-user Time-to-Value (TTV)?
1. Extract new-user retention, first-session logs, and drop-off conversion rates.
2. Map new users into a 2x2 matrix of Motivation vs. Perceived Ease of Use:
   - Mission Impossible Users: low motivation + hard to use (hardest to convert)
   - Rookie Users: high motivation + hard to use (reduce friction)
   - Veteran Users: low motivation + easy to use (boost motivation)
   - Spoiled Users: high motivation + easy to use (ideal state—shift more users here)
3. Output targeted strategies per quadrant to migrate users toward Spoiled Users and shorten TTV.
---
Theoretical Foundation:
Bush emphasizes: "To create a successful product-led business, you need a quick time-to-value. New users need to be able to experience a key outcome in your product quickly and without any assistance."

The four-quadrant model separates two distinct failure modes: insufficient motivation (fix copy and value framing) versus excessive friction (fix UX and guided onboarding).

Agent Role: Ingest onboarding funnel data and personas, construct the motivation-ease matrix, diagnose non-ideal quadrants, and deliver a prioritized TTV reduction checklist.
---
Source:
Product-Led Growth, Wes Bush — Part I, Chapter 5 "Time-to-Value: How Fast Can You Showcase Value?"
```

#### [How to Identify and Eliminate Value Gaps in Product Conversion?] (Append: Data Acquisition Suffix)
```text
How to identify and eliminate Value Gaps in product conversion?
1. Pull telemetry across the full path from marketing landing page to core feature completion.
2. Audit the funnel for three Value Gaps:
   - Ability Debt: friction preventing users from completing key outcomes independently (e.g., forced email verification, unnecessary form fields).
   - Motivation Misalignment: mismatch between marketed value and the outcome users actually want.
   - Value Communication Drift: in-product copy and guidance failing to reinforce value clearly.
3. Produce a severity-ranked Value Gap remediation backlog, prioritizing Ability Debt first.
---
Theoretical Foundation:
Bush defines Ability Debt: "Ability debt is the price you pay every time your user fails to accomplish a key outcome in your product... To chip away at your ability debt, you need to be ruthless about reducing friction."

Every failed user outcome compounds Ability Debt—driving immediate churn and hurting word-of-mouth. Start with high-impact, low-effort Ability Debt fixes.

Agent Role: Trace user journeys comparing expected outcomes against operational complexity, quantify friction cost, and output a severity-ranked Ability Debt remediation plan.
---
Source:
Product-Led Growth, Wes Bush — Part II, Chapter 11 "The Three Value Gaps You Need to Crush"
```

#### [How to Design Effective In-App Guidance for New Users?] (Append: Data Acquisition Suffix)
```text
How to design effective in-app guidance for new users?
1. Capture every step from signup to Aha Moment.
2. Redesign the flow using the Bowling Alley Framework:
   - Straight Line: map the shortest path, labeling every step Green (essential), Yellow (defer), or Red (eliminate).
   - Product Bumpers: identify drop-off points and add in-app guardrails (progress bars, checklists, helpful empty states).
   - Conversational Bumpers: configure behavior-triggered messages (lifecycle emails, in-app nudges) to pull off-track users back onto the lane.
3. Deliver a complete onboarding redesign map with per-step recommendations.
---
Theoretical Foundation:
Bush outlines the Bowling Alley Framework: "When users get sidetracked or leave the product, it's our duty to bump them back in the right direction... To master the Bowling Alley Framework, you need to do three things: Develop your straight line. Create a product bumper. Build a conversational bumper."

Users are the bowling ball, the Aha Moment is the pins, and Product/Conversational Bumpers prevent gutter balls (churn). The Straight Line minimizes time to value while dual bumpers recover drifting users.

Agent Role: Audit current onboarding steps with Red/Yellow/Green pruning, then attach targeted Product and Conversational Bumpers along the remaining Straight Line.
---
Source:
Product-Led Growth, Wes Bush — Part III, Chapter 13 "The Bowling Alley Framework"
```

#### [How to Match Sales Outreach Timing Based on LTV and CAC?] (Append: Data Acquisition Suffix)
```text
How to match sales outreach timing based on LTV and CAC?
1. Import current Customer Lifetime Value ($LTV$), Customer Acquisition Cost ($CAC$), and channel conversion data.
2. Evaluate the $LTV/CAC$ ratio:
   - $LTV/CAC \geq 3.0$: Healthy—appropriate to layer in targeted sales outreach.
   - $LTV/CAC \in [1.0, 3.0)$: Warning—improve retention or reduce CAC before expanding sales spend.
   - $LTV/CAC < 1.0$: Danger—pause paid acquisition immediately; every acquired customer loses money.
3. Match the sales motion: high LTV -> low-touch or high-touch sales; low LTV -> restrict human sales and rely on self-serve PLG.
4. Define product-qualified lead (PQL) milestone thresholds that trigger SDR outreach.
---
Theoretical Foundation:
Bush states the unit economics rule: "How you reach out depends on your average LTV. If you don't match your outreach approach with your LTV, you risk running an unprofitable business."

Healthy SaaS constraint: $CAC \leq \frac{LTV}{3}$. Spending \$300 in sales effort to close a \$200-LTV customer destroys margins.

Agent Role: Compute current LTV and CAC, identify the break-even threshold for human outreach, design tiered sales triggers, and output behavioral PQL threshold recommendations.
---
Source:
Product-Led Growth, Wes Bush — Part III (LTV/CAC Matching Strategy)
```

---

## Quick Reference Index

| Analysis Scenario | Corresponding Prompts | Source Book |
|----------|-------------|----------|
| Experiment Trustworthiness | SRM Test, Twyman's Law, Simpson's Paradox | Trustworthy Online Controlled Experiments |
| Experiment Design & Sample Size | OEC Design, MDE Calculation, Guardrail Metrics | Trustworthy Online Controlled Experiments |
| Multi-Metric Monitoring | Multiple Testing Problem, Tiered Guardrails | Trustworthy Online Controlled Experiments |
| Network-Effect Experiments | SUTVA Detection & Isolation | Trustworthy Online Controlled Experiments |
| Feature Value Assessment | Build Trap Diagnosis, Product Kata | Escaping the Build Trap |
| Zero-Code Demand Validation | Concierge Experiment, Wizard of Oz Experiment | Escaping the Build Trap |
| Product Strategy Alignment | Vision Cascade, Outcome-Focused Communication | Escaping the Build Trap |
| Granular Churn Diagnosis | Single-Metric Cohorts, Ratio Metrics, Percentage-of-Total | Fighting Churn with Data |
| Churn Early Warning & Triage | Percentage-Change Metrics, Risk-Tiered Intervention | Fighting Churn with Data |
| Churn Prediction Modeling | Logistic Regression, XGBoost, FLV Calculation | Fighting Churn with Data |
| PMF Validation | Must-Have Survey, North Star Metric | Hacking Growth |
| Experiment Prioritization | ICE Scoring | Hacking Growth |
| Activation Funnel Optimization | Aha Moment Discovery, Funnel Diagnosis, Positive Friction | Hacking Growth |
| Retention & Viral Growth | Cohort Analysis, K-Factor | Hacking Growth |
| GTM Model Selection | MOAT Framework | Product-Led Growth |
| Onboarding Optimization | UCD Framework, TTV Quadrants, Bowling Alley, Value Gap | Product-Led Growth |
| Sales Outreach Timing | LTV/CAC Matching Strategy | Product-Led Growth |
