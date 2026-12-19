# Loopie CLI Reference Manual

> ⚠️ **Agent Delivery Redline**: This document is for Agent on-demand reference during **data analytics and metric drill-downs** only. During CLI **installation, initialization, and onboarding**, NEVER output any raw CLI commands, parameter tables, or prompt text from this document to non-technical users—deliver ONLY the local manual URL (`http://127.0.0.1:14188`)!

This document details all Loopie CLI commands, flags, and response schemas.

## Global Flags

| Flag | Type | Description |
|---|---|---|
| `--json` | boolean | Force standard JSON output (required for Agent interactions) |
| `--app-id <id>` | string | Explicitly specify target App ID (overrides local workspace config) |
| `--secret <token>` | string | Explicitly pass Access Secret credential |
| `--api-url <url>` | string | Custom Loopie API endpoint URL |
| `--timeout <duration>` | duration | HTTP request timeout (default `30s`; `0` disables timeout) |
| `-v, --verbose` | boolean | Enable debug and request trace logging (use `loopie --version` to check version) |
| `-h, --help` | boolean | Display help information |

> Note: `--env <env>` (`production` default / `staging`) is an analytics query command flag applicable to `summary`, `query`, `pages`, `paths`, `heatmap`, and `sql`; it is not a global flag.

---

## Core Commands & Usage

### 1. `loopie init`
Zero-config 15-second telemetry onboarding for a new app.
```bash
loopie init [--name <name>] [--description <desc>] [--genre <genre>] [--subgenre <subgenre>] [--tags <tags>] [--email <email>] [--json]
```
- Automatically detects the frontend framework (Next.js, Vite, React, Vue, Nuxt, HTML, etc.);
- Automatically configures and installs the `@loopie-sh/sdk` telemetry dependency;
- Generates `.loopie.json` in the workspace root with linked credentials and App ID;
- Provides subcommand `loopie init inject` to run code instrumentation and `.gitignore` updates independently.

### 2. `loopie summary`
Retrieve product overview and key telemetry summary.
```bash
loopie summary [--range 7d|24h|30d|YYYY-MM-DD..YYYY-MM-DD] [--from <date> --to <date>] [--tz <iana_tz>] [--env production] [--json]
```
Returned fields include:
- `pv`: Total pageviews within the selected time range
- `uv`: Unique visitors (unified UV precedence: `unique_visitors` → `uv` → `anonymous_visitor_count` → `anonymous_visitors` → `total_uv` → `total_users`, with `uv_source` indicating the actual source field)
- `avg_duration_sec`: Average session duration (seconds)
- `bounce_rate_pct`: Single-page bounce rate percentage (0.0 - 100.0)
- `window` / `applied_filters` / `value_state`: Effective time window, applied filters, and data state (`observed` / `estimated` / `unknown`)
- `top_countries`: Visitor distribution by country
- `top_devices`: Visitor distribution by device type (Desktop, Mobile, Tablet, etc.)

### 3. `loopie query`
Flexible multidimensional time-series metric aggregation and breakdown.
```bash
loopie query --metrics <name> [--range 7d|YYYY-MM-DD..YYYY-MM-DD] [--from <date> --to <date>] [--tz <iana_tz>] [--grain day|hour|none] [--group-by <dimension>] [--filter <k=v>] [--limit 30] [--env production] [--json]
```
- **Time Window Policy**: Compute concrete dates from the current date and pass `--range YYYY-MM-DD..YYYY-MM-DD` (or `--from`/`--to`) for specific historical/calendar windows; when unspecified, defaults to the last 7 days compared against the prior 7 days (days 8–14).
- Supported metrics: `pageviews`, `unique_visitors`, `sessions`, `clicks`, `custom_events`, `event_count`, `daily_retention`, `conversion_funnel`, `canvas_heatmap`, etc. (run `loopie schema --json` first to inspect the exact metric and dimension allowlist for the current app);
- Supports multiple metrics in one call: `--metrics pageviews,unique_visitors`;
- Supports `--file <path>` to load complex nested panel queries from a JSON config file;
- Response includes `window`, `applied_filters`, and tri-state metadata (`observed` / `estimated` / `unknown`), directly consuming backend weight-restored results.

### 4. `loopie pages`
Retrieve pageview and dwell-time rankings by page.
```bash
loopie pages [--range 7d|YYYY-MM-DD..YYYY-MM-DD] [--from <date> --to <date>] [--tz <iana_tz>] [--limit 10] [--json]
```
Returns PV, UV (if the backend only returns legacy `anonymous_visitors`, the CLI annotates the compatibility source), and average dwell time (`avg_duration_s`) per path/template, writing metadata status notices to stderr in non-JSON mode.

### 5. `loopie paths`
Analyze user navigation flows and entry/exit topology.
```bash
loopie paths [--range 7d|YYYY-MM-DD..YYYY-MM-DD] [--from <date> --to <date>] [--tz <iana_tz>] [--json]
```
- `paths`: Presents top entry pages, top exit pages, and high-frequency transition paths.

### 6. `loopie heatmap`
Retrieve click heatmap and skeleton rendering for a specified page template.
```bash
loopie heatmap --template <template_id> [--dom-hash <hash>] [--env production] [--json]
```
Returned fields include:
- `clicks_total`: Total clicks on this template;
- `skeleton_svg_url`: Preview URL for the grayscale block skeleton SVG of page elements;
- `elements`: List of top clicked elements (including selector, click count, click rate, and coordinate percentages `x_pct`, `y_pct`).

### 7. `loopie sql`
Analyze raw underlying events via safe read-only ClickHouse SQL queries.
```bash
loopie sql --query "SELECT event_type, count() FROM events WHERE app_id = 'xxx' GROUP BY event_type" [--query-timeout 30] [--max-rows 5000000] [--env production] [--json]
# Or via stdin
echo "SELECT count() FROM events" | loopie sql --stdin [--json]
```
- `--query-timeout <sec>`: Server-side ClickHouse SQL timeout in seconds (default `30`; set `0` for unlimited, which also lifts the client HTTP timeout).

### 8. `loopie doctor`
Comprehensive diagnostics for local environment, SDK status, network connectivity, and credentials.
```bash
loopie doctor [--json]
```
Checks include:
- `local_config`: Whether inside a valid local workspace directory containing `.loopie.json`;
- `sdk_dependency`: Whether `package.json` includes `@loopie-sh/sdk`;
- `code_injection`: Whether `initLoopie` is properly injected in entry files;
- `ingestion_connectivity`: Network reachability and latency to Loopie Cloud API;
- `auth_credential`: Access Secret credential status;
- `email_binding`: Whether an email is bound to activate quota;
- `schema_freshness`: Freshness of the local cached schema.

### 9. `loopie auth`
Authentication and access management.
```bash
loopie auth status [--json]
loopie auth bind --email <email> [--json]
loopie auth set --secret-stdin
loopie auth whoami [--json]
loopie auth logout
```

### 10. `loopie action`
Invoke scenario-based expert analytics actions and presets (43 presets / 22 ClickHouse SQL templates).
```bash
# List all analytics scenario presets
loopie action list [--json]

# Get steps and recommended commands for a specific scenario
loopie action pre_subscription_funnel [--json]
```

### 11. `loopie manual`
Launch the local user manual and onboarding web dashboard (aliases: `ui`, `guide`, `handbook`).
```bash
loopie manual [-p <port>] [--detach] [--no-open] [--json]
loopie manual stop [--json]
```
- `-p, --port <port>`: Local HTTP server port (default `14188`, auto-increments if occupied);
- `--detach`: Start in background daemon mode and return the URL immediately;
- `--no-open`: Start local server without auto-opening the default system browser;
- `stop`: Stop the background manual daemon and clean up state files;
- Integrates onboarding progress, live local managed file navigation, local analytics dashboard, and common analytics prompts.

### 11b. `loopie upgrade`
Check for updates, perform SHA-256 verified self-upgrade, or roll back to the previous version.
```bash
loopie upgrade [--check] [--rollback] [--json]
```
- `--check`: Only check the latest release version and update availability without modifying the local binary;
- `--rollback`: Verify and atomically roll back to the previous version from `~/.loopie/backups/`.

### 12. `loopie context`
Manage business context, structured evidence index, and external Agent semantic protocol interfaces.
```bash
# Static AST scan generating Markdown, UI dictionary, EvidenceIndex v3, and the Semantic v4 authoring task
# (.loopie/contexts/<app_id>.semantic-task.json with schema_version "4.0.0" and task "author_static_semantic_v4")
loopie context generate [--project <dir>] [--output-dir <dir>] [--name <name>] [--framework <framework>] [--strict-accounting=true|false] --json

# Export structured EvidenceIndex, Semantic v4, or single-file JSON event contract bundle
loopie context export [--app-id <id>] [--source evidence|semantic|bundle] [--format json|yaml|markdown] [--output <path>] [--include-runtime=true|false] [--json]
# Package external event contract bundle (fixed single JSON only; does not accept --format; rejects reusing an archived --context-version with different content)
loopie context bundle [--app-id <id>] [--output <path>] [--context-version <ver>] [--archive=true|false] [--input <bundle.json>] --json

# On-demand partial read of a single evidence item, route control list, source slice, or runtime_verify queue
loopie context read --evidence-id <evidence_id> [--json]
loopie context read --route <path> [--page 1] [--page-size 20] [--json]
loopie context read --file <relpath> [--start 1] [--end 50] [--json]
loopie context read --queue runtime_verify [--page 1] [--page-size 20] [--json]

# Validate and apply external Agent Semantic v4 output (full H1-H7 / D1 / D3 gates, conservation ledger, and version lock)
# Legacy v3 files stay permanently allowed by default (lightweight structural compatibility); explicit --allow-legacy-v3=false rejects them with exit code 2 (LEGACY_SCHEMA_MIGRATION_REQUIRED)
loopie context apply --file <semantic.json> [--app-id <id>] [--allow-legacy-v3=true|false] --json

# Inspect current business understanding tri-state progress (EvidenceReady -> SemanticApplied -> Verified) and conflicts
loopie context status [--json]

# Sync or view business context Markdown
loopie context push [--file <path>] [--json]
loopie context pull [--file <path>] [--force] [--json]
loopie context show [--cloud] [--json]
```

---

## Error Code Reference

| Error Code | Meaning | Recommended Action |
|---|---|---|
| `CLI_NOT_INSTALLED` | CLI is not installed | Run `setup.ps1` or `setup.sh` to install |
| `APP_NOT_FOUND` | Specified cloud app does not exist on the server | [Query Interruption Iron Rule (HITL)] NEVER silently run `init` to inject code or blindly create an app in the background; immediately halt automated troubleshooting, honestly inform the user that the app was not found, and guide them to verify `--app-id`. |
| `AUTH_REQUIRED` | Authenticated privileged feature required | Run `auth bind` or `auth set --secret-stdin` (`pending_activation` requires clicking the email link first or using `auth login`) |
| `NETWORK_ERROR` | Network connection failed or timed out | Check network connectivity and retry with exponential backoff |
| `RATE_LIMITED (429)` | Request rate limit exceeded | Pause high-frequency calls and retry after 1-4s backoff |
| `INVALID_ARGS` | Missing/invalid flags or missing local `.loopie.json` (without `--app-id`) | Run `loopie <command> --help` to verify usage, or explicitly pass `--app-id` |


## Local Dashboard Base Template & Agent Custom Pages

The local analytics dashboard uses the singular command `dashboard`, with default entry `http://127.0.0.1:14188/dashboard?app_id=<App ID>`. New apps read product and metric configurations and automatically apply the base template without duplicating page code.

| Command | Purpose |
|---|---|
| `loopie dashboard init --json` | Initialize product/metric definitions without querying backend |
| `loopie dashboard show --json` | Read metric definitions |
| `loopie dashboard context --json` | Product, metrics, real cache, series, view, pages, prompts, and SDK capabilities |
| `loopie dashboard view --json` | Read display view configuration |
| `loopie dashboard view --file <copy.json> --json` | Validate and save display view configuration |
| `loopie dashboard page --json` | List pages, artifact root directory, and base template URL |
| `loopie dashboard page --id <id> --title <title> --entry index.html --json` | Register a project static page |
| `loopie dashboard page --id <id> --title <title> --url http://127.0.0.1:<port>/ --json` | Register a running local dev server, same-origin proxied by Go |

All commands above accept `--project <project_dir>`; `dashboard apply --file <copy.json> --json` remains responsible for metric definition updates and deletion confirmation.

Display view file `.loopie/dashboard-view.json`:
```json
{"version":1,"cards":[{"id":"dau","hidden":false,"pinned":true,"chart":"line","display_days":1}]}
```
It must include all existing metric IDs (the example shows one card); `hidden` removes it from display; `chart` supports `line`/`area`/`bar`/`channels`/`table`; `display_days` is 1/7/30 full calendar days, distinct from `metric.window_days` used for cohort maturity. Channel charts require actual `channels` in the result. Reordering/pinning preserves cache; changing the statistical period requires a refresh.

Results contain `value`, `status`, `rating`, `label`, `explanation`, `period_start`/`end`/`days`, `comparison` (`value`/`status`/`delta`/`percent`/`unit`), and daily `series` (`date`/`value`/`status`/`numerator`/`denominator`). Ratio delta unit is `pp`; zero prior period omits `percent`; immature or insufficient coverage stays `null` (no mock fallbacks). The latest mature day on KPI cards is independent from the 7/30/90-day trend window.

Custom static artifacts go under `.loopie/dashboard-pages/<id>/` with relative asset paths (set `base: './'` in Vite). Registered static URL is `/dashboard-pages/<app_id>/<id>/<entry>`; proxied dev server URL is `/dashboard-pages/<app_id>/<id>/` (must configure matching asset base, and the Agent is responsible for starting it and delivering run instructions). Registrations are saved in `.loopie/dashboard-pages.json`; the base template remains accessible.

Custom pages read cached data via same-origin `GET /api/local-dashboard?app_id=<id>` without triggering backend queries; user-initiated refresh uses `POST /api/local-dashboard/refresh` with JSON `{app_id, days: 7|30|90}`. `POST /api/local-dashboard/view` with JSON `{app_id, view}` saves display configuration. Credentials stay managed by the CLI and are never embedded in pages; static assets cannot read the project root, hidden files, or escape via symlinks.

---

## Metric Definitions, Tiered Retention, Sticky Sampling & Diagnostic Attachments (A13)

1. **Unified UV Definition**:
   - Within the same app, environment, time window, and filter scope, the backend merges `anonymous_id` and logged-in `user_id` into a single visitor via identity aliasing before deduplication; anonymous visitors without known aliases are deduplicated by `anonymous_id`.
   - Cross-day or cross-platform UV must be deduplicated once over the full time window and target platform set (e.g., `loopie query --metrics unique_visitors --range 30d --grain none --json`); never sum daily or per-platform UVs naively.
   - SQL `coalesce(nullIf(user_id, ''), anonymous_id)` only performs row-level fallback between two columns rather than identity merging (the same visitor before and after login may split into two identities); prefer the backend `unique_visitors` metric when authoritative unified UV is needed.
   - `loopie schema --json` additionally outputs `cli_uv_definition` while preserving the original backend dictionary for traceability.
2. **Tri-State Metadata & Ingestion Header Isolation**:
   - The CLI distinguishes three states from query response JSON `estimated` (and `metadata`/`meta`/`sampling.estimated`): `observed` (`estimated: false`), `estimated` (`estimated: true`), and `unknown` (missing valid boolean flag, including responses that only provide a sample rate without an `estimated` boolean).
   - Always verify actual `window.start/end` and `applied_filters` in the response before comparing numbers. Ingestion response headers (such as `X-Loopie-Sample-Rate`) are strictly for collection negotiation and must never be used as query metadata.
3. **Raw Event Tiered Retention & Historical Visibility**:
   - Free tier retains raw event details for **31 days**; paid tiers retain **3 years**; downgrades include a **90-day grace period**, after which cleanup follows the downgraded tier rules.
   - Retained historical rollups remain viewable within their covered range; drill-downs, page rankings, path analyses, and SQL queries that depend on raw events reflect only currently retained raw events.
   - Purged raw events cannot be recovered even after upgrading; always state the visible range when historical gaps exist, and never interpret purged history as zero activity.
4. **Monthly quota and interaction sampling**
   - Free includes 100K events/month. All plans continue collecting at 100% of monthly quota and stop accepting new data at 110% (HTTP 429). Historical dashboards remain available. Sampling weights never multiply billed usage.
   - Independently of quota, confidence targets and interaction volume determine sticky per-visitor sampling for clicks, scrolling and heatmaps (rates `1.0` / `0.2` / `0.05`, weights `1` / `5` / `20`). Core events always use `weight=1`.
   - When `sampling_scope=interactions_only` and `estimated=true`, only interaction metrics are weighted estimates. UV, PV, retention and revenue remain exact for collected data. Check `exact_metrics` and `sampled_metrics` and never reapply weights.
   - The CLI directly consumes backend weight-restored query results without multiplying weights again, and faithfully labels observed/estimated/unknown state from response metadata.
5. **Feedback & Error Diagnostic Breadcrumbs (`properties.$breadcrumbs`)**:
   - Up to the last **30 steps** of interaction summaries are attached via `properties.$breadcrumbs` to a single feedback or error submission.
   - Visible only to personnel with access to that record, strictly for reproducing diagnostic context; attachments generate no extra behavior events and do not count toward PV, clicks, paths, or funnels (the primary feedback or error event is counted under its own definition).
6. **Redesign Drift Baseline Default**:
   - When no historical drift baseline exists, the CLI evaluates unresolved click ratio drift against a **default 5% (`0.05`) baseline** rather than 0, and reports it transparently in `drift_alert`.

---

## Complex UI Sub-Item Drill-Down & Web Game Instrumentation/Diagnosis Templates (A8)

> **Strict Redline**: In complex UI and Canvas / WebGL game instrumentation, querying, and diagnosis, **NEVER** recommend or use "inferring button semantics from static Canvas pixel percentage hotzones", and **NEVER** introduce or report Canvas `dead_click` metrics.

### 1. Game Scene Path Wrapper (`setVirtualPath`)

Standardize on the `/scene/<scene_name>` path prefix (e.g., `/scene/main_menu`, `/scene/select_car`, `/scene/level_1`, `/scene/result`). The backend maps `virtual_path` into the `path` field, directly reusing navigation flows and `dimension: "path"` / `conversion_funnel`.

```ts
// Generic micro-wrapper (shared across Phaser / PixiJS / Cocos Creator)
export function enterGameScene(
  client: { setVirtualPath?: (path: string, title?: string) => void } | null | undefined,
  sceneKey: string,
  title?: string
) {
  const normalized = sceneKey.startsWith("/scene/") ? sceneKey : `/scene/${sceneKey.replace(/^\/+/, "")}`;
  client?.setVirtualPath?.(normalized, title ?? sceneKey);
}

// Phaser 3 example (call inside Scene.create)
class Level1Scene extends Phaser.Scene {
  create() {
    enterGameScene(window.__loopieClient, "level_1", "Level 1");
  }
}

// PixiJS example (call inside custom SceneManager.switchTo)
function switchPixiScene(sceneName: string, title?: string) {
  enterGameScene(window.__loopieClient, sceneName, title);
}

// Cocos Creator example (call inside scene root component onLoad / start)
// onLoad() { enterGameScene(window.__loopieClient, "main_menu", "Main Menu"); }
```

### 2. Canvas Key Decision Tracking & Dynamic List Primary Key Rules

- **One-line Canvas key decision tracking**: At the real success boundary of car selection, level selection, revive, purchase, etc., add one structured `client.track(...)` carrying `sub_item_id` (stable business ID) and `sub_item_label` (display label):
  ```ts
  client?.track("select_car", { sub_item_id: "bmw", sub_item_label: "BMW" });
  client?.track("revive_used", { sub_item_id: "level_3_ad", sub_item_label: "Level 3 Ad Revive" });
  ```
- **Fixed lists vs. dynamic lists**:
  - Fixed-order DOM button groups may use `dom_ordinal` for positional disambiguation (note: `dom_ordinal` is currently not in the `analytics/query` dimension allowlist; inspect raw values in `properties` via read-only SQL sandbox if needed).
  - Dynamically sorted, paginated, or filtered lists **MUST** use stable `data-loopie-object-id` attributes or report `sub_item_id` in business events. **NEVER** use `dom_ordinal` as a business primary key.
- **Event family aggregation ban**: Group business events only via `dimension: "event_name"` (with `metric: "custom_events"`) or `dimension: "semantic_event_id"` (with `metric: "event_count"`); **NEVER** aggregate event families by unique sequence `event_id`.

### 3. CLI Query & Diagnosis Templates

- **Level transitions & retention/conversion funnel (based on `virtual_path` → `path`)**:
  - Level transitions: `loopie paths --range 7d --json` (monitor step drop-offs along `/scene/main_menu → /scene/level_1 → /scene/result`)
  - Level traffic & funnel: `loopie query --metrics conversion_funnel --group-by path --range 14d --json` or filter by scene `path`.
- **Business sub-item breakdown (`sub_item_id` / `sub_item_label`)**:
  - Use `--file` to call `/api/ai/apps/{app_id}/analytics/query`: `metric: "custom_events"`, `dimension: "sub_item_id"` (or `"sub_item_label"`), `filters: [{ field: "event_name", op: "eq", value: "select_car" }]`.
  - **Empty-state reminder**: When no data matches, the backend may return `[{"value": 0, "dimension": "unknown"}]`; filter out `value <= 0` and `unknown` placeholder rows and report a true empty state.
- **Canvas 32×32 spatial heatmap grid (`canvas_heatmap`)**:
  - Underlying event is `heatmap_grid_snapshot`; query with `metric: "canvas_heatmap"`, `chart_type: "table"` (no `dimension` needed).
  - Returns `{ path, grid_size: 32, total_clicks, cells }` (`rows: []` when empty), where `cells` is a compressed string `"index:count,index:count"` (`0 <= index < 1024`, `row = floor(index / 32)`, `col = index % 32`).
- **`rage_click` anomaly investigation**:
  - Query via `analytics/query` with `metric: "custom_events"`, `dimension: "path"`, `filters: [{ field: "event_name", op: "eq", value: "rage_click" }]` to count rage clicks per scene; combine with read-only `loopie sql` on `events` when drilling into coordinate hotspots (`canvas_x_pct` / `canvas_y_pct`).

### 4. Game Mode Instrumentation (`<script data-mode="game">`, A32)

`<script data-mode="game">` is equivalent to `initLoopie({ token, mode: "game" })`; `mode` also accepts `auto` and `web`.

```html
<script
  defer
  src="https://loopie.one/sdk/v1/tracker.js"
  data-token="<APP_PUBLIC_TOKEN>"
  data-mode="game"
  data-host="https://collect.example.com"
  data-env="production"
></script>
```

- **Scene segmentation**: Call `window.loopie.setVirtualPath("/game/level-1", "Level 1")` upon entering each menu / level-select / level / result screen. This immediately sends a pageview and injects `path`, `title`, and `properties.virtual_path` into all subsequent outbound events without changing the URL or reloading.
- **Data isolation dimension**: `app + env + virtual_path`. Do not collapse distinct levels into the same virtual path and distinguish them only via custom properties.
- **Grid flush cadence**: Every 30 seconds; flush the previous level before switching (`setVirtualPath` wrapper); `level_complete` / `level_fail` append `canvas_clicks` and `canvas_apm`.
- **Path constraints**: Must start with `/`, cannot be `//`, max length 1024; otherwise the SDK throws `invalid_loopie_virtual_path`.
- **Expected behavior**: In `game` mode, Canvas clicks do not emit standard `click` events—they feed only into the 32×32 heatmap grid and `rage_click` aggregation (`cell = row * 32 + col`, `heatmap_grid_snapshot.cells` formatted as `cell:count,…`).
- **Migration mode**: `mode="auto"` collects as a standard web page until the first `setVirtualPath`, then enables Canvas grid aggregation; new integrations should use `game` directly.

### 5. `rage_click` Query Contract (No Standalone Route, A32)

`rage_click` **has no standalone backend route**—it goes through `POST /api/ai/apps/{app_id}/analytics/query` (requires `panels`); the CLI equivalent is `loopie query`.

Trigger threshold (aligned with SDK implementation): same Canvas element, 2-second sliding window, Euclidean distance ≤ 30px from the burst origin per click, triggered on the 5th click in the window (i.e., "more than 4 clicks", not "at 4 clicks"). Event shape: `event_type = "custom"`, `event_name = "rage_click"`, `properties.canvas_x_pct` / `canvas_y_pct` (0–1 relative coordinates).

```bash
# CLI equivalent: count rage clicks by virtual path
loopie query --metrics event_count --group-by path --grain none \
  --filter "event_name=rage_click" --range 7d --env production --json
```

```json
{
  "env": "production",
  "range": "7d",
  "timezone": "UTC",
  "panels": [{
    "panel_id": "panel_rage_click_by_path",
    "title": "Rage clicks by virtual path",
    "metric": "event_count",
    "chart_type": "bar",
    "time_grain": "none",
    "limit": 30,
    "dimension": "path",
    "filters": [{ "field": "event_name", "op": "eq", "value": "rage_click" }]
  }]
}
```

- **Sub-item drill-down**: `--group-by object_id` (or `sub_item_id`) must first be confirmed against `loopie schema --json`; if the backend has not exposed that dimension, fall back to locating the level by `path` first and then aggregating `properties.object_id` via read-only `loopie sql`.
- **Cross-validation with level failures**: Query `heatmap_grid_snapshot` (`metric: "canvas_heatmap"`, `chart_type: "table"`) and `level_fail` frequency for the same `path` to distinguish "single-spot repeated tapping" from "whole-level failure spikes".
- **Prohibitions**: Never infer button semantics from Canvas pixel percentages; never compute or infer Canvas `dead_click` (removed from the SDK; neither frontend nor AI may fabricate it).

### 6. Three Precision Annotations (`data-loopie-field` / `contextmenu` / `<details>`)

- **Table column `data-loopie-field`**: Effective on the click target or any ancestor, reporting `properties.field`; omitted if unannotated (SDK never guesses from table header text). Column reordering/sorting must **actually move DOM nodes** (`insertBefore`, keyed lists) rather than visual-only CSS `order`, otherwise `field` values will misalign.
- **Context menu `data-loopie-menu` / `data-loopie-label`**: Emits `contextmenu` only when the target has `data-loopie-label` or an ancestor has `data-loopie-menu`; **normal right-clicks emit nothing**. Reports `path`, `label`, optional `properties.object_id`, and viewport/document dimensions; `event.preventDefault()` inside containers does not block reporting (SDK captures during the capture phase).
- **Native `<details>` / `<summary>`**: After clicking `<summary>`, the SDK reads `open` once default behavior completes (`setTimeout(0)`), reporting `click.properties.data_state = "open" | "closed"`; consecutive clicks alternate automatically—do not duplicate with manual `track` inside `onclick`.

---

## Advanced Semantic Instrumentation FAQ (A100 / Route A3)

- **Default zero changes**: SDK L0/L1 auto-collection already covers page views, clicks, scrolls, SPA navigation, and page snapshots. Only add advanced instrumentation when auto semantic coverage is insufficient for a key path (unresolved semantic match, repeated same-label list rows, multi-element form actions, context/dropdown menus, Canvas/game/keyboard-only actions, click-to-effect causal chains, sensitive/decorative areas).
- **Two-layer output**: Layer 1 keeps host DOM minimal - only `data-loopie-id`, `data-loopie-object-id`, `data-loopie-field`, `data-loopie-menu`, `data-loopie-label`, `data-loopie-ignore`; never store long descriptions or JSON in DOM attributes. Layer 2 is a local external semantic contract JSON (aligned with A33 cloud sync) that registers `funnel_stage`, `importance` (`primary` | `secondary` | `chrome`), and `expected_outcome` for each `data-loopie-id`.
- **Critical conversion pairing**: Core-result actions (add to cart, place order, submit score) should set `expected_outcome: "emit_event:<event_name>"` and pair with `window.loopie?.track('<event_name>', ...)` in the business success callback.
- **`chrome` controls**: Sidebar collapse, theme switch, language selector and similar shell controls are tagged uniformly with `data-loopie-id` and marked `importance: "chrome"` in the contract; analysis consumers filter them on demand, keeping 100% capture coverage without polluting main path/funnel graphs.
- **Full examples**: See `references/instrumentation-guide.md` for trigger conditions, 6 static markers + dynamic APIs, contract JSON formats, `chrome` policy, and 4 typical scenarios (standard web/dynamic lists, forms/menus, React/Vue wrapper pass-through, Canvas/games).
- **Validator**: Run `node scripts/validate_instrumentation.mjs <targetDir> --contract <contract.json> --json` (optionally `--strict`) to verify DOM markers, naming, duplicates, PII, legacy prefixes, dynamic calls, and contract consistency (`CONTRACT_MISSING_ID`, `CONTRACT_INVALID_IMPORTANCE`, `CONTRACT_ORPHAN_ID`, `MISSING_EXPECTED_TRACK_EVENT`).

---

## SDK Consent, Privacy Preflight & Collection Toggle Quick Reference (A102)

- **Full guide & copy-ready templates**: https://loopie.one/docs/sdk (13 languages, pure HTML/JS, React, Next.js, Vue, CookieYes, Cookiebot, OneTrust, plus a minimal host-owned consent banner template). This manual intentionally keeps only a concise quick reference and does not duplicate framework examples.
- **Default collection & privacy preflight**: Before persisting identifiers, the SDK calls `/v1/privacy/consent`. Standard regions collect normally with a first-party `anonymous_id` and session ID in `localStorage`. For the EU/EEA/UK 31 countries the preflight returns consent-required: the SDK runs an ephemeral, zero-browser-storage session (Daily Salt Hashing) and dispatches `loopie:consent-required` on `document`. A failed or inconclusive preflight also falls back to ephemeral; explicit denial stops collection. A suspended app returns `X-Loopie-Collection-State: disabled` from both `/v1/privacy/consent` and `/v1/collect`, so even the first pageview is not sent.
- **Visitor consent quick reference**:
  - `loopie:consent-required`: DOM event on `document`; open your own consent UI when it fires.
  - `window.loopie.setConsent(true)` / `window.loopie.setConsent(false)`: boolean only, effective immediately without a page reload. Never pass strings such as `"denied"` (truthy in JavaScript).
  - `data-tracking-consent="granted"` skips preflight and collects normally from load; `"denied"` disables collection. `data-privacy-preflight="false"` disables preflight only when the host intentionally handles consent outside Loopie.
  - Full framework (HTML/JS, React, Next.js, Vue), CMP (CookieYes, Cookiebot, OneTrust) examples and the minimal banner template: https://loopie.one/docs/sdk
- **FAQ: How do visitors turn anonymous statistics on or off with a remembered preference?**
  - Use `window.loopie.disable()` / `window.loopie.enable()`; both share the same state machine as `setConsent()`.
  - `disable()` stops collection immediately, cancels pending and retry queues, clears anonymous and session IDs, and writes only a minimal `loopie_opt_out` preference flag locally (no identity or tracking data). On the next visit or page load, the SDK reads that flag first and stays completely silent: no preflight request, no pageview, no analytics storage writes.
  - `enable()` clears the flag and resumes collection without a page refresh. `window.loopie.isDisabled()` returns the read-only status.
  - `setConsent(false)` is page-session only and does not persist a preference across visits; use `disable()` when the choice must be remembered.

---

## Headless Feedback Internal Integration & Query Guide (Internal Capability · Not Publicly Promoted) (A12)

> **Positioning Notice**: Headless feedback is currently an **internal underlying capability**. The SDK stays completely silent by default and renders no modal DOM, CSS, or copy; all feedback UI is owned by the host app. At this stage there is **no Web console feedback page and no public promotion**. Automatic feedback inside virtual game levels is scoped under `A32`.

### 1. Verified SDK Signatures & Trigger Modes (`@loopie-sh/sdk@2.1.0`)

- **Mode 1: Host-initiated submission (silent by default, zero extra listeners)**:
  ```ts
  import { initLoopie } from "@loopie-sh/sdk";

  const client = await initLoopie({
    token: "<APP_TOKEN>",
    collectorBaseUrl: "https://collector.example.com",
    env: "production",
  });

  await client?.submitFeedback({
    rating: 5,              // Integer 0..ratingScale (at least one of rating or feedback is required)
    ratingScale: 5,         // Default 5, integer 1..100 (pass 10 for NPS)
    feedback: "Checkout was smooth.", // Auto-trimmed, max 2000 Unicode code points
    triggerType: "manual",  // "manual" | "cloud_rule" | "exit_intent" | "inactivity"
    surveyId: "checkout_footer_v1",
    properties: { plan: "pro" },
  });
  ```
- **Mode 2: Host explicitly enables local rules (`exitIntent` / `inactivityMs`) and cloud rules (`cloud`)**:
  ```ts
  import { initLoopie, type SurveyTriggerContext } from "@loopie-sh/sdk";

  function openHostFeedbackModal(ctx: SurveyTriggerContext) {
    // Call ctx.markDismissed() on close/skip to write cross-session cooldown (cloud cooldown_hours or 24h default)
    // Pass through triggerType: ctx.trigger_type, ruleId: ctx.rule_id, surveyId: ctx.survey_id on submit
  }

  const client = await initLoopie({
    token: "<APP_TOKEN>",
    collectorBaseUrl: "https://collector.example.com",
    env: "production",
    survey: {
      cloud: true,           // Sends survey_opt_in: true in /v1/collect only when explicitly enabled
      exitIntent: true,      // Listens to document mouseout (clientY <= 0) only when explicitly enabled
      inactivityMs: 30_000,  // Must be a finite number >= 1000 to activate
      onSurveyTrigger: openHostFeedbackModal,
    },
  });

  // Also dispatches a browser CustomEvent (detail is SurveyTriggerContext):
  window.addEventListener("loopie:survey-trigger", (event) => {
    openHostFeedbackModal((event as CustomEvent<SurveyTriggerContext>).detail);
  });
  ```
- **Validation & Ingestion**:
  - Missing both `rating` and `feedback` throws `TypeError("loopie_feedback_requires_rating_or_text")`; out-of-range rating throws `RangeError("loopie_feedback_invalid_rating")`; payload exceeding `48 KB` throws `RangeError("loopie_feedback_payload_too_large")`.
  - Ingested via unified `POST /v1/collect` as a first-class `event_type: "feedback"` event (immediate flush, sampling-exempt weight `1`); attaches up to 30 `properties.$breadcrumbs` steps only in non-sampled sessions when the recent buffer is non-empty.
- **Default Silence & Frequency Capping Boundaries**:
  - Without `survey` or with all triggers disabled: binds no extra listeners, omits `survey_opt_in`, zero triggers.
  - `trackingConsent === "denied"` or `document.visibilityState === "hidden"`: skips triggering.
  - Once-per-session cap: after any auto-trigger or explicit `submitFeedback()`, writes `loopie:survey_session` and suppresses further triggers for the session.
  - Cross-session cooldown: calling `ctx.markDismissed(cooldownHours?)` writes `loopie:survey_cooldown` (keyed by `anonymous_id`, defaulting to cloud `cooldown_hours` or 24h); `client.reset()` rotates identity and re-enables triggers.
  - Cloud `survey_trigger` dual-side gate: requires `survey_opt_in == true`, `privacy_mode == "granted"`, `accepted > 0`, non-duplicate retry batch, current batch free of `feedback` events, and matching server-side `LOOPIE_SURVEY_RULES`.

### 2. Internal Query Guide & Privacy Redaction Boundaries

- **Actual Table & Column Boundaries**: Query the real `events` table (`WHERE event_type = 'feedback'`). The SQL sandbox allows only the `events` table—there is no separate feedback table (querying other tables returns `422 only_events_table_is_allowed`).
- **SQL Sandbox Visible Columns (`SANDBOX_EVENT_COLUMNS`)**: Allowed: `event_id`, `app_id`, `environment`, `event_type`, `anonymous_id`, `session_id`, `user_id`, `path`, `dom_hash`, `properties`, `weight`, `created_at`, `received_at`, `correlation_id`. `url`, `title`, and `auth_state` are not exposed; use `path` for page identification.
- **Property Extraction**: Ratings and metadata reside in the `properties` JSON; extract via `JSONExtractInt(properties, 'rating')`, `JSONExtractInt(properties, 'rating_scale')`, `JSONExtractString(properties, 'feedback')`, `JSONExtractString(properties, 'trigger_type')`, `JSONExtractString(properties, 'rule_id')`, and `JSONExtractString(properties, 'survey_id')`. `JSONExtractRaw(properties, '$breadcrumbs')` follows the A13 diagnostic-only rule.
- **Recommended SQL (Average Score & 10-Point NPS by Rating Scale)**:
  ```sql
  SELECT
    JSONExtractInt(properties, 'rating_scale') AS rating_scale,
    count() AS total_feedback,
    round(avg(JSONExtractFloat(properties, 'rating')), 2) AS avg_score,
    round(countIf(JSONExtractInt(properties, 'rating_scale') = 10 AND JSONExtractInt(properties, 'rating') >= 9) / nullIf(countIf(JSONExtractInt(properties, 'rating_scale') = 10), 0), 4) AS promoter_ratio,
    round(countIf(JSONExtractInt(properties, 'rating_scale') = 10 AND JSONExtractInt(properties, 'rating') <= 6) / nullIf(countIf(JSONExtractInt(properties, 'rating_scale') = 10), 0), 4) AS detractor_ratio
  FROM events
  WHERE event_type = 'feedback' AND created_at >= now() - INTERVAL 30 DAY
  GROUP BY rating_scale
  ORDER BY rating_scale
  ```
- **Permissions & Redaction**: `POST /api/ai/apps/{app_id}/sql` is restricted to the app Owner (logged-in session or registered API Key with `analytics:read` / `*`); anonymous users, non-owners, and collection `app_token` return `401`. The sandbox auto-injects `app_id` isolation and caps results at 1,000 rows per query. Always redact `user_id`, `anonymous_id`, `session_id`, and any emails/phone numbers in feedback text before exporting or reporting externally.
