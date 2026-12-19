---
name: loopie
description: >-
  Zero-instrumentation Web user behavior analytics engine and AI copilot. Used for website and web app PV/UV traffic analytics, retention, funnels, navigation paths, top pages ranking and dwell time, click heatmaps and skeleton rendering, local analytics dashboard, ClickHouse SQL queries, telemetry onboarding, and system diagnostics. Activate when user mentions PV, UV, retention, churn, funnel, navigation path, bounce rate, dwell time, click heatmap, skeleton, user analytics, frontend telemetry, zero-instrumentation, analytics dashboard, A/B testing metrics, health checks, loopie cli, @loopie-sh/cli, or loopie analytics. Prioritize invoking CLI commands silently in background with structured JSON; deliver insights and choices in natural language.
---

# Loopie Web Analytics Engine

Current Skill Version: 1.3.0
Minimum Supported CLI Version: 1.7.0  

Access real-time telemetry and intelligent product analytics through the official Loopie CLI (`loopie`). Routine tasks are executed silently by the AI in the background; **NEVER output raw CLI commands to the user**; always deliver insights and choices in plain natural language.

Use the language requested by the user for human-readable semantic descriptions, labels, and summaries. Otherwise use the conversation language. If that is unclear, use the product language, then English as a final fallback. Preserve schema keys, IDs, enum values, selectors, and verbatim source text.

## Installation Intent Routing

Preserve and read the original user request before installation. The shared GitHub installer cannot infer chat intent; installation output must not replace the task the user already authorized.

- **Basic flow (`guide-only` / `Action: install_cli`)**: The user only asks to install Loopie CLI and provide the user guide. Install the CLI, prepare the local manual, deliver its confirmed working URL, and stop. Do not scan product source, install the SDK, request an App ID, generate context, or ask for email. The user selects subsequent steps in the panel.
- **Full onboarding (`Action: install_and_onboard`)**: The user asks to find product code under project, install the analytics SDK, and explain which metrics to track and how to improve the product. Continue the full SOP even if the request also mentions a guide. CLI installation is an intermediate step; a guide-only response does not complete this request.
- **Full Dashboard & Instrumentation Loop (`Action: install_and_dashboard_loop`)**: The user requests to install Loopie CLI and prepare all tracking/analytics prerequisites for the app under current directory (or automated dashboard and instrumentation loop). Even if the prompt includes installation commands or mentions a guide, execute end-to-end: CLI install ➔ locate frontend project ➔ `init` to integrate SDK ➔ `context generate` to extract semantics ➔ `dashboard init` to draft product-specific metrics and identify event gaps ➔ auto-instrument `loopie.track(...)` at real success boundaries in project code ➔ `dashboard apply` to validate and activate the dashboard ➔ present verified local dashboard URL and metric coverage report.
- Default to the basic flow when neither SDK integration nor dashboard loop is explicitly requested. All public prompts retain the same Windows/macOS/Linux installation commands. Actions route the Agent; they are not CLI subcommands.

### Full Onboarding SOP

1. **CLI and panel**: An explicit request to install already authorizes installation; do not ask again. Reuse an available CLI, or run the user-specified GitHub installer/platform setup. Use the actual absolute binary path and run `<CLI> manual --detach --no-open --json`; verify its returned URL. If the service fails, report text status rather than a dead link.
2. **Product discovery**: Identify the frontend within the user's project/current workspace, checking child directories when the root is not the product. Ask which target to use when multiple products remain ambiguous. Do not inspect installer directories or external caches, or run init in a non-frontend parent.
3. **Integrate and verify**: Run `<CLI> init --json` in the target; reuse its existing App ID by default and do not add `--force` automatically. Check the returned App ID, dependency installation method, and actual entrypoint injection. Current init already injects code; use `init inject` only for repair. `modern_manifest_only` means the dependency was declared, not installed; resolve the warning before claiming SDK installation.
4. **Semantics**: Run `<CLI> context generate --json`, verify the Markdown, JSON, and events contract, then check panel status. On failure, report completed/pending steps and stop dependent operations. Retries must not re-register the app or duplicate injection.
5. **Metric guidance**: Show the local guide and returned project dashboard URL, distinguishing local readiness from cloud data awaiting activation. Summarize the observed product and recommend 1-3 core metrics with event definitions, reasons, concrete improvements, and how to recheck them. Without real data/authentication, give a measurement plan; do not invent values, product stages, benchmarks, or diagnoses. When queries are available, follow the three-step query workflow: app, schema, data.
6. **Email and activation checkpoint**: If there is no valid login and the user did not provide email, deliver the integration result/guidance, ask in chat, and wait for email before running `<CLI> auth bind --email <email> --app-id <app_id> --json`. Never substitute Git email or `--email auto` for the answer. Reuse an explicitly valid existing account. A sent Magic Link is not activation; ask the user to click it and apply the existing three-branch verification after they report activation. Do not resend automatically.

### Full Dashboard & Instrumentation Loop SOP (`Action: install_and_dashboard_loop`)

1. **CLI Environment**: Use the installer script or existing CLI to obtain the absolute binary path `<CLI>`, ensuring PATH and AI Skill readiness.
2. **Target Project Discovery**: If the user specified a directory, use it; otherwise inspect the workspace to locate the frontend project directory containing `package.json`.
3. **Init & SDK Integration**: Run `<CLI> init --json` in the target project, verifying dependencies and entrypoint injection.
4. **Context & Semantic Extraction**: Run `<CLI> context generate --json` to generate business profile, user tasks, and interaction events contract.
5. **Dashboard Draft Initialization**: Run `<CLI> dashboard init --json` to generate product-specific core metrics and `dashboard.json` draft, identifying planned event gaps.
6. **Precision Business Instrumentation**: Read `planned` event gaps from `dashboard.json`, locate real success boundaries (e.g. shared action handlers or resolved promises) in project code, and insert `loopie.track(...)` calls with idempotency and clean error handling.
7. **Dashboard Validation & Activation**: Run `<CLI> dashboard apply --file .loopie/dashboard.json --json` (defaults to `.loopie/dashboard.json` if `--file` is omitted) to validate configuration and converge workflow status (`needs_verification` or `configured`), start the local dashboard, and present the verified URL with metric status.

## Local Dashboard and Freeform Page Routing

- Local dashboard commands use singular `dashboard`. For local metrics, cards, chart layout or redesign, read `dashboard context --json` first; do not reinitialize or query the network by default.
- Read presentation choices with `dashboard view --json`; validate/apply an edited copy with `dashboard view --file <copy> --json`. Ordering, hiding, pinning and chart selection do not remove measurement. Only the first two cards are initially pinned.
- Metric analysis prompts include definitions, current results, comparisons and daily series. Verify sample size, coverage and maturity. Short threshold readings are not causal conclusions.
- Redesign may use any theme, framework, chart or interaction. Read the shared analytics context, create an actual working page and register it. Use relative static asset paths; start independent runtimes and register their loopback URLs, reporting runtime requirements. See the local dashboard section in `references/cli.md` for parameters and contracts.
- Preserve unknown versus real zero, traceable definitions and a return link to the base template. Apply definition changes through dashboard apply; instrumentation removal still requires human confirmation. Never mix demo data into a real dashboard.

## First-Run Health Check & Initialization

On the first activation of this Skill in any session, locate the Skill root directory and run a non-intrusive runtime probe in the background. Subsequent calls within the same session must reuse the absolute binary path `<CLI>` and `app_id` without re-probing.

Skill installation, upgrade, backup, and rollback are managed by the host environment. If the host creates backups, it must back up the entire Skill directory and store it in a non-auto-discovered location. Do NOT create backup folders with identical names, suffixes, or other identifiers in any auto-discovery directory to prevent the host from discovering multiple `loopie` Skills simultaneously.

```bash
# Windows PowerShell
powershell -ExecutionPolicy Bypass -File <skill-dir>/scripts/run.ps1 status

# macOS / Linux
bash <skill-dir>/scripts/run.sh status

# Fallback direct system command
loopie doctor --json
```

Handle the probe response based on output JSON:

1. `installed=false`: Run platform setup directly if installation was explicitly requested; otherwise ask and wait for authorization. Follow Intent Routing afterward; only the basic flow ends with the guide alone.
2. The basic flow ends once the guide is ready; missing App ID, credentials, or email must not turn it into product onboarding.
3. `local_config.status="fail"` or missing `app_id`: Continue the SOP for full onboarding. Ordinary data queries retain the missing-app stop rule and must not initialize automatically.
4. Missing credentials/email blocks real data queries, not authorized SDK integration or local context generation. Full onboarding asks for email after delivering its result and waits; other login requests follow the existing account workflow.

All calls in this session must use the absolute `binary_path` returned by the status probe or setup script. `<CLI>` below denotes this absolute binary path, not a raw command in the system PATH.

The Skill package does not bundle CLI binaries. After obtaining user consent, setup downloads only the platform-specific release from official channels, verifies integrity, and installs to the user directory without requiring sudo or modifying PATH. See [CLI Documentation](references/cli.md) for details.

## Capability Selection

| Lifecycle Stage | User Goal | Background Command (via `<CLI>`) | Delivery Principle & Boundary |
|---|---|---|---|
| **Stage 1: SDK Installation & Onboarding** | Zero-config app onboarding / Detect framework & install SDK | `init` | Automatically detects frontend framework and writes `.loopie.json`; never invent unknown frameworks or hallucinated flags |
| | Code entrypoint injection & Git credential protection | `init inject` | Idempotently injects bootstrap code and updates `.gitignore`; never disrupts existing logic or duplicates code |
| | Log in to Loopie Account & activate app | `auth bind` | (Action: auth_login) Sends Magic Link; guides user to click link and completes loop via DAU query |
| | View user guide / How to start / First-time onboarding | `manual` (alias `ui`) | Starts the local server silently and delivers its verified URL; the original installation intent determines whether onboarding continues |
| **Stage 2: Frontend Semantics & External Agent Protocol (Semantic v4 / EvidenceIndex v3)** | Scan frontend AST to build EvidenceIndex v3, conservation ledger, and semantic task sheet | `context generate` | Produces v3 evidence index (`3.0.0`) + conservation ledger + B6 triple-evidence + v4 task sheet; `silent_skipped` must be 0, else exit `10` |
| | Export EvidenceIndex v3 or applied Semantic v4 | `context export` | Supports json / yaml / markdown; includes `schema_version` / `dict_version` / `conservation_ledger` / `accounting` |
| | Read evidence, source slices, or verification queue on-demand | `context read` | By evidence ID, route page, source slice (`path_guard` isolated), or `--queue runtime_verify` |
| | Validate and apply external Agent Semantic v4 | `context apply` | Version lock (11) + conservation (10) + H1–H7 / D1–D3 hard gates (12) + write guard (13); zero disk write on failure, single-line JSON envelope |
| | Query progress, version lock, and ledger summary | `context status` | Three states + `dict_version_matched` + `runtime_verify_queue_count` + `balanced` + `legacy_v3_detected` |
| | Synchronize local business context to cloud | `context push` | Validates `app_id` parity, uploads v4 / v3 contract; skips gracefully on timeout |
| | Pull cloud business context to local workspace | `context pull` | Protects local edits (requires `--force` to overwrite); skips gracefully on timeout |
| | Inspect active app business context definition | `context show` | Prefers Semantic v4 (falls back to v3), local-first, `--cloud` forces cloud |
| **Stage 3: Basic Macro Telemetry Queries** | Traffic summary & core macro metrics (PV/UV/dwell/bounce) | `summary` | Aggregates core factual telemetry; reports insights in plain language; never dumps raw JSON |
| | Top visited pages ranking & dwell time diagnosis | `pages` | Analyzes top traffic and high-drop routes; focuses on low-dwell, high-churn bottlenecks |
| | User navigation paths & ingress/egress analysis | `paths` | Identifies primary entry pages, exit pages, and transition flows; pinpoints drop-off points |
| | Page click heatmaps & skeleton wireframe preview | `heatmap` | Requires `--template`; outputs high-click targets, dead-click zones, and skeleton preview link |
| **Stage 4: Standard Scenario Queries via Prompt Library** | Browse 43 pre-built analytics action catalogs | `action list` | Catalogs funnels, retention, A/B testing, and ICE scoring prompt recipes |
| | Retrieve step-by-step guidance for a specific action | `action <id>` | Retrieves execution steps and academic foundations; applies 3-tier graceful degradation for small samples |
| **Stage 4.5: Data Catalog & Dimension Discovery** | Inspect available metrics, dimensions, and filter operators | `schema` | Metadata-driven query SOP Step 2; probe metadata before filtering; never hallucinate dimensions |
| **Stage 5: Advanced AI Queries & Complex Analytics** | Multi-dimensional timeseries metrics & slice-and-dice | `query` | Supports metric combinations, dimension slicing, timezone alignment, and zero-fill gap handling |
| | ClickHouse raw event read-only secure SQL analytics | `sql` | Enforces read-only safety guardrails and resource quotas; blocks writes and multi-statement injections |
| **System Operations & Diagnostics** | Full environment health check & diagnostic triage | `doctor` | Static checks and network probes; audits config, SDK, code injection, and connectivity |

Only invoke the minimum command combination required to satisfy the user goal. Routine tasks are executed silently by the AI in the background, and conclusions are delivered in plain natural language.

## Invocation & Capability Specifications

When uncertain about parameters, outputs, or boundaries, run `<CLI> <command> --help` in the background first. The CLI help output is the runtime Single Source of Truth.

---

### Stage 1: SDK Installation & Onboarding

#### Standard Action Registry & Execution Specifications

| Action Identifier | Stage & Goal | Associated CLI Commands | Canonical Prompt Prototype |
|---|---|---|---|
| `Action: install_cli` | CLI installation & user guide readiness | `scripts/setup.ps1` / `scripts/setup.sh` / `manual` | `Please call Loopie CLI (Action: install_cli) to install Loopie CLI and provide the user manual.` |
| `Action: install_and_onboard` | CLI install, product discovery, SDK, semantics, metric guidance, and email checkpoint | Installer / `manual` / `init` / `context generate` / `auth bind` | `Install Loopie CLI, find the product code under project, install the analytics SDK, and tell me which metrics to track and how to improve the product using data.` |
| `Action: install_and_dashboard_loop` | CLI install, project discovery, SDK integration, semantics, dashboard draft, precision instrumentation & dashboard activation loop | Installer / `init` / `context generate` / `dashboard init` / code instrumentation / `dashboard apply` / `manual` | `Install Loopie CLI and prepare tracking prerequisites for the app under current directory. <installation_command>` |
| `Action: init_register_sdk` | Install SDK, allocate App ID, inject entrypoint & generate semantic context (3-in-1 Strict Gate) | `init` / `init inject` / `context generate` | `Please call Loopie CLI (Action: init_register_sdk) to integrate analytics and understand the project.` |
| `Action: auth_login` | Log in to Loopie account, send Magic Link & DAU verification loop | `auth bind` (`loopie auth bind --email <email>`) | `Please call Loopie CLI to log in to account and link to current app (Run command: loopie auth bind --email <email>, auto register if not exists). My email is:` |

- **Anti-Hallucination & Directory Guard**:
  1. **Coordinated Real Command Execution**: The CLI does not expose bare Action names as commands (e.g. `loopie init_register_sdk`). When receiving SDK integration prompts, follow the SOP to execute real CLI commands; when receiving login prompts, execute `<CLI> auth bind --email <email> --json` directly.
  2. **Smart Project Discovery & Workspace Guard**: If the user does not specify a target directory, **the AI must first inspect the workspace; if the workspace root lacks frontend indicators (`package.json`, `index.html`), proactively inspect subdirectories to discover the actual frontend project root (e.g. containing Next.js, Vite, React, Vue) and use it as the target execution directory**. NEVER execute blindly in a non-frontend parent directory, and NEVER browse external caches or CLI installation paths (such as `AppData/Local/Loopie`).
  3. **Email Parameter Guard**: Ask for missing email only at the full onboarding checkpoint or for an explicit login request, wait for the answer, then run `auth bind`. The basic guide flow does not ask for email.
- **3-in-1 Strict Gate Rule & Execution SOP**: `Action: init_register_sdk` encapsulates 3 mandatory deliverables:
  1. **Registration & Dependency**: Run `loopie init --json` in the target frontend project directory (allocate `app_id`, write `.loopie.json`, declare/install SDK);
  2. **Entrypoint Code Injection**: Verify the actual entrypoint reported by init; current init already injects code. Run `loopie init inject --json` only for repair;
  3. **Semantic Context Generation**: Run `loopie context generate --json` (extract routes/components into `.loopie/contexts/<app_id>.json` semantic dictionary);
  - **If ANY single sub-step is incomplete, the entire step is classified as incomplete**. Completing all three proves code integration and semantics are ready; verify account activation, app linkage, and actual panel state separately before reporting overall completion.
- **Game / level-based onboarding (game mode)**: For H5 mini games, level-based apps, or products that switch many scenes under one URL, use `<script data-mode="game">` (npm equivalent `initLoopie({ token, mode: "game" })`) and call `window.loopie.setVirtualPath("/game/level-1", "Level 1")` on every menu, level-select, level, and result transition. The path must start with `/`, must not start with `//`, and must be at most 1024 characters; otherwise the SDK throws `invalid_loopie_virtual_path`. Data is isolated by `app + env + virtual path`. In game mode canvas clicks do not produce ordinary `click` events; they only feed the 32×32 heat grid and `rage_click` aggregation, which is expected.

#### `loopie init` (Zero-Config App Onboarding & SDK Installation)

```text
<CLI> init [--name <name>] [--description <desc>] [--framework <framework>] [--genre <genre>] [--subgenre <subgenre>] [--tags <tags>] [--email <email>] [--no-install] [--force] --json
```

- **Key Output Fields**:
  - `ok`: Whether initialization succeeded (`true` / `false`)
  - `app_id`: Unique application identifier allocated by Loopie (e.g. `app_live_xxxx`)
  - `app_name`: Detected or configured application name
  - `framework`: Auto-detected frontend stack (Next.js, Vite, React, Vue, Nuxt, HTML, etc.)
  - `package_manager`: Detected package manager (npm, pnpm, yarn, etc.)
  - `injection_mode`: Code injection mode (`modern_installed`, `modern_manifest_only`, `static_cdn`)
  - `injected_file`: Relative file path of the bootstrap entrypoint where tracking was injected
- **Key Parameters**:
  - `--name <name>`: Override detected application name
  - `--framework <name>`: Explicitly specify frontend framework, skipping auto-detection
  - `--genre <id>` / `--subgenre <id>` / `--tags <tags>`: Industry and feature taxonomy tags
  - `--email <email>`: User email; pass `auto` to extract from `git config user.email`
  - `--no-install`: Write configuration and manifests without running package manager install
  - `--force`: Overwrite existing `.loopie.json` in the current directory
- **Boundaries & Anti-Hallucination**:
  - Framework adaptability: The CLI automatically detects application stack types; the AI must NEVER fabricate unknown frameworks;
  - Anti-hallucination constraint: Taxonomy tags must adhere to official categories; keep defaults if undetermined;
  - Zero-command delivery: Run silently in background; never print installation command lines in chat.

#### `loopie init inject` (Code Entrypoint Injection & Credential Protection)

```text
<CLI> init inject --json
```

- **Key Output Fields**:
  - `ok`: Execution status
  - `action`: Fixed as `"init_inject_code"`
  - `injected_file`: Entrypoint file path where tracking was injected (e.g. `src/main.tsx`, `pages/_app.js`)
  - `injected_line`: Specific code snippet injected
  - `created_files`: List of auxiliary files created
  - `gitignore_updated`: Whether credential rules were successfully appended to `.gitignore` (`true` / `false`)
- **Key Parameters**:
  - Deterministic single-action command; requires no additional flags; automatically resolves entrypoint and `.gitignore`
- **Boundaries & Anti-Hallucination**:
  - Idempotent safety: If `initLoopie` already exists in the target entrypoint, the CLI skips safely; never double-inject;
  - Credential isolation: Automatically appends `.loopie.json` to `.gitignore`; never bypass Git security;
  - Runs only in initialized workspaces: Returns an error guiding the user to run `init` if `.loopie.json` is missing.

#### `loopie auth bind` (Log in to Loopie Account & Magic Link Verification Loop)

```text
<CLI> auth bind --email <email> [--app-id <app_id>] --json
```

- **Key Output Fields**:
  - `ok`: Whether request was accepted
  - `email`: Target email address
  - `device_status` / `status`: Three-state activation status (`pending_activation` → promotes automatically to `approved` on first 2xx API call; preserves `pending_activation` on 401 with activation guidance; `approved` token marks `expired` on 401)
  - `magic_link_sent`: Whether the passwordless Magic Link was successfully dispatched
- **Key Parameters**:
  - `--email <email>`: Required, valid email address to bind
  - `--app-id <id>`: Optional, explicit target app ID (defaults to current workspace config)
- **Boundaries & Anti-Hallucination**:
  - Honest network errors: On unreachable network, honestly return `NETWORK_ERROR` (exit code `5`); never write fake offline queues into `.loopie.json`;
  - Optimistic first-try promotion: Local `pending_activation` does NOT block business API requests; after user confirms email activation, run `apps list` / `summary`, and any 2xx response automatically promotes the account to `approved`;
  - Low-friction UX: The AI asks for the user's email in chat and runs this silently; never instruct user to open terminal;
  - **Mandatory Feedback Prompt Phrase**:
    Upon successfully dispatching the Magic Link, the AI must conclude its message with:
    > **"After clicking the link in your email, tell me [Activated], and I can immediately verify whether the newly integrated App is under your account, and begin analyzing your app data."**
  - **Recommended App Verification State Machine (Upon Receiving User Reply)**:
    When the user replies that they clicked the email link or says "[Activated]", the AI automatically executes an app list query in the background (`<CLI> apps list --json`):
    1. **Branch 1 (Ready & Success)**: If the current workspace app is found under the account (`app_id` matches) and returns valid data, mark "Log in to Loopie account" as Completed and begin querying app telemetry for analytics;
    2. **Branch 2 (Account Logged In, App Unlinked)**: If account is valid but the app is not found under the account (or app list is empty), NEVER bind silently; proactively ask the user: *"Detected your account is logged in, but the current analytics app is not yet linked to your account. Would you like me to link this app to your current account?"*, and only invoke `<CLI> apps bind --app-id <app_id> --json` upon receiving an explicit confirmation;
    3. **Branch 3 (Not Yet Activated)**: If the query still reports unactivated state or error, proactively ask: *"Detected that your account activation is not yet complete. Would you like me to resend an activation email for you?"*.

#### `loopie manual` (Launch Local User Manual & Onboarding Dashboard)

```text
<CLI> manual [-p <port>] [--no-open] [--detach]
<CLI> manual stop [--json]
```

- **Key Output Fields**:
  - `ok`: Whether server is ready
  - `url`: Direct link to local manual (defaults to `http://127.0.0.1:14188`)
  - `port`: Listening HTTP port
  - `pid`: Background daemon process ID
- **Key Parameters**:
  - `-p, --port <port>`: Specify local HTTP port (defaults to 14188; auto-increments if occupied)
  - `--no-open`: Launch service without auto-opening default system browser
  - `-d, --detach`: Run server as a detached background daemon
- **Boundaries & Anti-Hallucination**:
  - **Guide Delivery Scope**: Deliver the guide card alone only for the basic flow or a standalone guide request. Full onboarding must also deliver integration status, metric guidance, and the email checkpoint; do not end at installation. Use the actual verified service URL, including any fallback port;
  - **NEVER dump steps, parameter tables, or CLI commands from the manual in chat**;
  - Port conflict resolution: If port 14188 is already running, reuse the active instance without spawning redundant processes;
  - **Graceful Degradation Rule (Fallback on Manual Failure)**: Never deliver a dead link when startup or health checks fail. For `guide-only`, report actual CLI installation status and the guide failure reason, offering only a guide retry; do not escalate into integration or ask for email. Full onboarding still delivers actual integration status, metric guidance, and the applicable email checkpoint. The following text example applies only to that flow; use the observed version and statuses:
    > 💡 **Loopie Onboarding Guide** *(Visual dashboard offline, switched to text guide)*
    > - ✅ **CLI Tools**: Ready (use the actual version)
    > - ⏳ **Telemetry SDK & Context**: Pending
    > - 🔐 **Loopie Account Login**: Pending
    > 
    > **Next Steps (You can directly tell me)**:
    > 1. **Integrate Project**: Reply with your frontend project directory path; I will handle SDK integration and AST semantic extraction silently;
    > 2. **Log In Account**: Reply with your login email; I will dispatch a passwordless Magic Link;
    > 3. **Retry Dashboard**: Reply "retry dashboard" to attempt restarting the local web server on an alternative port.

---

### Stage 2: Frontend Semantic AST & UI Dictionary (Semantic Schema v4 / EvidenceIndex v3)

> **Version Baseline (2026-12 contract)**
> - Semantic Schema: `4.0.0`; EvidenceIndex: `3.0.0`.
> - Same-source semantic dictionary version lock: `dict_version` (baseline `r5-dict-20261204-v1`). `generate` / `apply` / `status` all return it; `apply` enforces parity with the CLI-embedded dictionary. **Never hardcode a version to self-approve** — always rely on the CLI response.
> - The `loopie context` command family is **pure Go with zero Python / Node / browser runtime dependencies**. Never treat missing Node.js, Playwright, or a browser as a reason that context commands are unavailable.
> - The production binary ships only production semantic and analytics commands.
> - Legacy Semantic v3 / EvidenceIndex v2 remain **permanently** read-compatible: `apply` / `read` / `export` / `status` and the local `dashboard` accept legacy v3 by default (`--allow-legacy-v3` is permanently `true`), and `status` reports `legacy_v3_detected: true`; new outputs should still target Schema v4 (`4.0.0`). This compatibility supports upgrade-transition and historical cross-version comparisons — it is not a temporary switch slated for removal.

#### `loopie context generate` (AST Code Scanning & Business Context Extraction)

```text
<CLI> context generate [--project <dir>] [--output-dir <dir>] [--name <name>] [--framework <framework>] [--strict-accounting] --json
```

- **Key Output Fields**:
  - `ok`: Extraction status
  - `action`: Fixed as `"generate"`
  - `schema_version` / `evidence_schema_version`: EvidenceIndex version (`"3.0.0"`)
  - `dict_version`: Same-source dictionary lock (e.g. `"r5-dict-20261204-v1"`)
  - `rules_version`: Static extraction rules version
  - `source_tree_hash`: Source tree hash lock
  - `evidence_file` / `rel_evidence_file`: EvidenceIndex v3 path (e.g. `.loopie/contexts/<app_id>.evidence.json`)
  - `conservation_ledger` / `accounting` / `balanced`: Conservation denominator ledger and balance flag
  - `runtime_verify_queue_count`: Count of controls whose static triple-evidence is `unknown` and queued for runtime verification
  - `three_evidence_summary`: Counts for `confirmed_interactive` / `unknown` / `display_only` / `bubbling_container`
  - `file` / `rel_file` / `json_file` / `events_file`: Base context contract paths
  - `pages_count` / `buttons_count` / `oec_count`: Page, control, and core interaction object counts
  - `semantic_task_file` / `rel_semantic_task_file` / `semantic_task`: Agent-facing Semantic v4 authoring task sheet (`.loopie/contexts/<app_id>.semantic-task.json`) with `schema_version: "4.0.0"` and `task: "author_static_semantic_v4"`
- **Conservation ledger `conservation_ledger` / `accounting`** (7 integers + `balanced`):
  - `participating`, `expected`, `processed`, `silent_skipped` (**must be `0`**), `display_only`, `unreferenced_file`, `gated`, `balanced` (`expected == processed + silent_skipped && silent_skipped == 0`).
  - Imbalance returns exit code `10` (`ACCOUNTING_IMBALANCE`). **Never proceed to apply while imbalanced.**
- **Control B6 triple-evidence split**: each control records `click_binding` / `interactive_role` / `keyboard_focusable` (tri-state: `confirmed` / `absent` / `unknown`), `bubbling_container` (never `confirmed_interactive`), and `static_status`. Any `unknown` enters `runtime_verify_queue`; inspect via `context read --queue runtime_verify`. **Never guess statically.**
- **B1 penetration locator**: records `locator` (`loopie_id`, `call_site` / `render_site`, `locator_type`, `approximate`).
- **Key Parameters**:
  - `--project <dir>`: Project root to scan (defaults to `.`)
  - `--output-dir <dir>`: Optional output directory so read-only source trees receive zero writes
  - `--strict-accounting`: Enables conservation hard check (default `true`)
  - `--name <name>` / `--framework <framework>`: Application name / stack override
- **Boundaries & Anti-Hallucination**:
  - Read-only scan; never rewrite business code; extract strictly from source, routes, and AST without fabricating pages or controls.

#### `loopie context export` (Export EvidenceIndex v3 or Semantic v4)

```text
<CLI> context export [--app-id <id>] [--source evidence|semantic|bundle] [--format json|yaml|markdown] [--output <path>] [--context-version <ver>] [--archive=true|false] [--input <bundle.json>] [--include-runtime] --json
<CLI> context bundle [--output <path>] [--context-version <ver>] [--archive=true|false] [--input <bundle.json>] [--app-id <id>] --json
```

- **Key Output Fields**: `ok`, `action` (`"export"`), `app_id`, `source`, `format`, `schema_version`, `dict_version`, `conservation_ledger` / `accounting` / `balanced` (when present), plus `summary` / `evidence_index` (`source=evidence`) or `pages_count` / `controls_count` / `semantic` (`source=semantic`); with `source=bundle` it additionally returns `context_version`, `content_hash`, `output_file`, `archive_dir`, `archive_index`, `archive_file`, `idempotent`, `routes_count`, `bindings_count`, `raw_bytes`, `gzip_bytes`, `within_gzip_budget`, and `bundle` (Schema `loopie-semantic-bundle-v1`).
- **Key Parameters**: `--source evidence|semantic|bundle`, `--format json|yaml|markdown` (`markdown` only with `--source semantic`; applies only to `evidence` and `semantic`), `--include-runtime` (default `true`), `--output <path>`; `--source bundle` additionally supports `--context-version <ver>` (default derived from `dict_version` + first 12 chars of the content hash), `--archive` (default `true`), and `--input <bundle.json>` (read an external contract for packaging-time validation). External contracts (`--source bundle` / `context bundle`) are **fixed to a single JSON deployment file** and do **not** expose or apply `--format`. The `context bundle` subcommand is fully equivalent to `context export --source bundle`.

#### `loopie context read` (Read Evidence, Source Slice, or Verification Queue On-Demand)

```text
<CLI> context read --evidence-id <evidence_id> [--json]
<CLI> context read --route <route_path> [--page 1] [--page-size 20] [--json]
<CLI> context read --file <rel_path> [--start 1] [--end 50] [--json]
<CLI> context read --queue runtime_verify [--page 1] [--page-size 20] [--json]
```

- **Key Output Fields**: `ok`, `action` (`"read"`), `schema_version`, `dict_version`, plus the slice / evidence detail (with `three_evidence` and `locator`) / route page / `runtime_verify` queue page.
- **Path isolation**: `--file` is bounded to the project root; traversal paths are rejected (exit code `2`).

#### `loopie context apply` (Validate and Apply External Agent Semantic v4)

```text
<CLI> context apply --file <semantic.json> [--app-id <id>] [--allow-legacy-v3=true] --json
```

- **Legacy files allowed by default**: `--allow-legacy-v3` is permanently `true`, so legacy v3 semantic files can be applied and read directly through lightweight structural compatibility (no source-tree rescan); only an explicit `--allow-legacy-v3=false` rejects them with exit code `2` (`LEGACY_SCHEMA_MIGRATION_REQUIRED`).
- **Mandatory Validation Chain (any failure blocks with zero disk writes)**:
  1. **JSON syntax + base Schema**: failure returns exit code `2` (`INVALID_SCHEMA`).
  2. **Version & content lock**: `dict_version` must match the CLI-embedded dictionary, else exit code `11` (`DICT_VERSION_MISMATCH`); `source_tree_hash` drift is blocked.
  3. **Conservation denominator**: `expected == processed + silent_skipped` and `silent_skipped == 0`, else exit code `10` (`ACCOUNTING_IMBALANCE`).
  4. **Hard gates H1–H7 + D1–D3**: any hard-rule failure returns exit code `12` (`GATE_VIOLATION`), covering H1 evidence truth / fake routes / fake file paths, H2 read queue completeness, H3 page coverage quality, H4 purpose quality & anti-paraphrase, H5 verbatim title quotes, H6 high-suspicion disposal & **multi-button container merge blocking**, H7 schema & queue integrity; D1 templated fluff, D2 component symbols posing as UI labels, and D3 vague filler blocking.
  5. **Path write guard**: out-of-bounds or read-only target returns exit code `13` (`WRITE_GUARD_FAILED`).
- **Error Envelope (single-line JSON)**: in `--json` mode, failure emits one flat top-level `ErrorEnvelope` (`ok:false`, `code`, `exit_code`, `remedy`, `details`), with `details.report` and `details.degas_summary` (including D2 sub-dimension).
- **Success Fields**: `ok`, `action` (`"apply"`), `app_id`, `schema_version`, `dict_version`, `conservation_ledger`, `accounting`, `balanced`, `has_runtime_reconcile`, `semantic_file`, `md_file`, `events_file`, `pages_count`, `controls_count`, `degas_summary`, `report`.

#### `loopie context status` (Query Progress, Version Lock, and Ledger Summary)

```text
<CLI> context status --json
```

- **Three-State Lifecycle**: `evidence_ready`, `semantic_applied`, `verified`, `pending_conflicts`.
- **v4 Fields**: `action` (`"status"`), `evidence_schema_version`, `semantic_schema_version`, `dict_version`, `dict_version_matched`, `conservation_ledger`, `accounting`, `balanced`, `runtime_verify_queue_count`, `has_runtime_reconcile`, `legacy_v3_detected`.

#### `loopie context push` / `pull` / `show` (v4-Compatible Read Path)

```text
<CLI> context push [--file <path>] --json
<CLI> context pull [--file <path>] [--force] --json
<CLI> context show [--file <path>] [--cloud] --json
```

- `show` prefers applied Semantic v4 on disk (falls back to v3), local-first by default, `--cloud` forces cloud.
- `push` uploads local context plus the Semantic v4 / v3 contract after `app_id` parity verification.
- `pull` refuses to overwrite local files without `--force`, protecting manual edits.

#### Single-File Semantic Packaging, Local Archive & Version-Aware Interpretation

- **Single-file packaging**: During the packaging/export phase, `context export` merges the frozen semantic dictionary and binding contract into one **standardized single external deployment file** consumed directly by the lightweight browser SDK. Structural validation, ambiguity checks, and content-hash computation all move forward to CLI packaging time, so the SDK never re-parses or re-validates.
- **Local historical archive**: Every successful packaging run keeps a traceable local historical version archive (indexed by `dict_version` and content hash) for rollback and audit. Re-runs with identical `context_version` and content hash are idempotent and never duplicate an entry; reusing an already-archived `--context-version` with different content is rejected with `CONTEXT_VERSION_CONFLICT` so historical snapshots are never overwritten. The default single-file output is `.loopie/contexts/<app_id>.bundle.json`; the archive directory is `.loopie/contexts/archive/<app_id>/`, with index `index.json` (Schema `loopie-semantic-archive-index-v1`) and snapshots `<context_version>.bundle.json`.
- **Failures never overwrite valid versions**: Any packaging-time check failure (structure, ambiguity, hash) aborts with a structured error and **never overwrites an existing valid local or production version**; the failure returns exit code `2` (`INVALID_BUNDLE_CONTRACT`), an identical re-run returns `idempotent: true`, and fixing the input then re-running resolves it.
- **Version-aware interpretation, never time-based guessing**: Events carrying `context_version` are interpreted **strictly against that version's dictionary**. Legacy events without a version are mapped only when the historical dictionary mapping is unique and conflict-free; on conflict, state honestly that the version is undeterminable or the mapping ambiguous — **never guess a version from event timestamps**.
- **Redesign advisory**: When an app's online `unresolved` (unmatched) click share rises sharply against its baseline, the CLI proactively advises in its output and analysis metadata that "the UI may have been redesigned; re-run `loopie` to refresh the semantic dictionary". The trigger thresholds are sample size `>= 20`, current unresolved ratio `>= 0.20`, and (delta over baseline `>= 0.15` or reaching `>= 2.0x` baseline); `policy_gap` events are excluded from the unresolved-ratio denominator. When no historical baseline exists, the CLI uses a **default drift baseline of 5% (`0.05`)** rather than falling back to 0 (disclose it as "vs. default 5% baseline"). The AI must relay this advisory faithfully and never silently reinterpret it as a user-behavior change.
- **Stable `data-loopie-id` manual guide**: The default remains **zero intrusion into business source code**. When long-term redesign resilience is genuinely needed, developers may optionally add a stable `data-loopie-id` to key core buttons as a cross-version anchor, keeping that ID unchanged across iterations and adding it when buttons are created or reworked. This is an optional enhancement and does not change the default zero-intrusion stance.
- **Optional `setCorrelationId()`**: This capability is **optional and disabled by default**; developers enable it explicitly only when frontend behavior must be correlated with server-side or business flows. When disabled, no extra reporting fields are emitted.
- **Honest policy-gap disclosure (AI interpretation rules)**: When interpreting query results, always surface `semantic_event_id`, `binding_source`, `context_version`, and any cloud policy gaps, and clearly distinguish three data classes:
  1. **Bound semantic control**: `binding_source` points to a semantic binding, so clicks attribute to a specific control;
  2. **Unbound native click**: `semantic_event_id` is empty or native-fallback only, so attribution is limited to element and route;
  3. **Data disabled or dropped by policy**: deactivation, sampling, or cloud policy filtering kept it out of storage — this is "no data", not "no clicks".

  **Never misread "missing data" as "the user did not click"**, and never substitute other pages or historical data as inference.
- **`loopie query --json` semantic diagnostics fields**: Query results gain an optional `semantic_diagnostics` object containing `three_state_breakdown` (`semantic_bound_clicks` / `unbound_native_clicks` / `policy_gap_clicks` / `ambiguous_version_clicks` / `total_observed_clicks`), `has_policy_gap`, `policy_gap_notice`, `ambiguous_version_count`, `drift_alert` (`triggered` / `message` / `suggested_command` / `current_unresolved_ratio` / `baseline_unresolved_ratio` / `delta_ratio` / `unresolved_clicks` / `evaluable_clicks`), and `decoded_events[]` (`semantic_event_id` / `canonical_event_id` / `binding_source` / `context_version` / `resolved_version` / `matched_versions` / `classification` / `resolution_status` / `policy_status` / `drop_reason` / `count` / `note`).
- **Minimal deactivation and historical traceability**: To stop collection, either **delete the external deployment file and republish**, or switch that deployment to `status = "disabled"` in the console. Deactivation **retains all historical dictionaries and traceability**; historical events remain interpretable by their original `context_version`, with no extra lease state machine.
- **Temporary SDK size allowance**: Per the review record, this round **temporarily permits the SDK to exceed the 12KB ceiling** so feature completeness comes first (candidate measured gzip ≈ 11,997 B), with a unified slimming review to follow. Do not claim the size target is met or that the ceiling is permanently relaxed.

#### Legacy v3 Semantic Files: Default Allowance & Degradation Fallback

- **Permanently allowed by default**: `context apply` / `read` / `export` / `status` and the local `dashboard` **read legacy v3 semantic files by default**, with `--allow-legacy-v3` **permanently `true`** and lightweight structural validation for legacy v3 apply (no source-tree rescan). This is a **permanent compatibility capability** supporting upgrade-transition comparisons and historical cross-version comparisons (e.g. "today vs. the version from six months ago"); it is not a temporary switch slated for removal.
- **Reject only on explicit opt-out**: Only an explicit `--allow-legacy-v3=false` rejects legacy writes and returns exit code `2` (`LEGACY_SCHEMA_MIGRATION_REQUIRED`). The default path must never abort merely because "the file is an older version".
- **Partially usable**: When a legacy file lacks v4-only fields (such as `dict_version`, the conservation denominator ledger, the B6 triple-evidence split, or `DegasReport`), present the computable dimensions and dashboard views from available fields, and annotate the output metadata or message with "this analysis is based on a legacy semantic file; some new-version dimensions are unavailable — re-run with the new version for fuller results", gently suggesting a re-run as needed.
- **Fully infeasible**: When an analysis hard-depends on new-version fields that are entirely absent, **never crash, and never silently fill missing fields with `0` to fake a pass**. Return a structured degradation explanation (which information is missing, why that analysis is infeasible, no forced estimates) and suggest re-running with the new version or comparing only available dimensions.
- **AI delivery rule**: Always qualify conclusions with "based on a legacy semantic file / some dimensions unavailable / whether a re-run is recommended"; never package a degraded or zero-filled result as a complete or "passed" analysis.


---

### Stage 3: Basic Macro Telemetry Queries

#### `loopie summary` (Traffic Summary & Core Macro Telemetry)

```text
<CLI> summary [--range 24h|7d|30d] [--env production|staging] [--timezone <tz>] --json
```

- **Key Output Fields**:
  - `pv`: Total page views in period (numeric)
  - `uv`: Unified unique visitors in period (resolved in priority order `unique_visitors` → `uv` → `anonymous_visitor_count` → `anonymous_visitors` → `total_uv` → `total_users`, with `uv_source` indicating the actual field)
  - `avg_duration_sec`: Average session dwell time (seconds)
  - `bounce_rate_pct`: Single-page bounce rate percentage (0.0 - 100.0)
  - `window` / `applied_filters` / `value_state`: Actual effective time window, applied filters, and three-state status (`observed` / `estimated` / `unknown`)
  - `agent_brief`: Low-token macro business insight brief for AI
  - `context_meta`: Associated business context metadata
- **Key Parameters**:
  - `--range <range>`: Time window (e.g. `24h`, `7d`, `30d`; defaults to `7d`)
  - `--env <env>`: Target environment, `production` (default) or `staging`
  - `--timezone <tz>`: Timezone alignment (e.g. `Asia/Shanghai`; defaults to system local)
- **Boundaries & Anti-Hallucination**:
  - Macro delivery: Summarize PV, UV, dwell time, and bounce rate in clear, plain language; NEVER dump raw JSON in chat;
  - Actively leverage `agent_brief` to detect traffic surges or sharp declines.

#### `loopie pages` (Top Visited Pages & Dwell Time Diagnosis)

```text
<CLI> pages [--range 7d] [--limit 10] [--env production] --json
```

- **Key Output Fields**:
  - Array of page items in `pages`:
    - `path`: Page route or template identifier
    - `pv`: Page view count
    - `uv`: Unique visitor count
    - `avg_duration_s`: Average dwell time in seconds
- **Key Parameters**:
  - `--range <range>`: Time window (defaults to `7d`)
  - `--limit <n>`: Number of top pages to return (defaults to 10)
- **Boundaries & Anti-Hallucination**:
  - Diagnostic focus: Pay close attention to routes with high visits but extremely low dwell time or high bounce, grounding insights in business context;
  - Never fabricate behavioral analyses for zero-traffic routes.

#### `loopie paths` (User Navigation Paths & Flow Transitions)

```text
<CLI> paths [--range 7d] [--env production] --json
```

- **Key Output Fields**:
  - `top_entry_pages`: Top initial landing pages and session counts
  - `top_exit_pages`: Top final exit pages and drop-off ratios
  - `transitions` / `flows`: Transition paths and probabilities between page nodes
- **Key Parameters**:
  - `--range <range>`: Time range (defaults to `7d`)
- **Boundaries & Anti-Hallucination**:
  - Flow reconstruction: Present the primary user entry points, main funnel flows, and critical drop-off stages;
  - Propose concrete navigational or layout improvements for broken links or high-friction steps.

#### `loopie heatmap` (Page Click Heatmaps & Skeleton Visualization)

```text
<CLI> heatmap --template <template_id> [--dom-hash <hash>] [--env production|staging] --json
```

- **Key Output Fields**:
  - `total_clicks` / `clicks_total`: Total clicks recorded on the template
  - `skeleton_svg_url`: SVG preview URL showing monochrome wireframe skeleton
  - `elements`: High-frequency clicked elements (`label`, `selector`, `clicks`, `x_pct`, `y_pct` coordinates)
- **Key Parameters**:
  - `--template <template_id>`: Required, target page template or route identifier (e.g. `/us/store`, `/us/products/sweatshirt`, `/us/store#/home`; CLI URL-encodes `template_id` as a query parameter to `/api/mcp/apps/{app_id}/heatmap` so slash and hash routes never trigger 404)
  - `--env <env>`: Environment isolation (`production` default / `staging`); strictly isolated by `(app_id, environment, template_id)` with true empty state on unvisited pages
  - `--dom-hash <hash>`: Optional, DOM structure hash for historical version alignment
- **Boundaries & Anti-Hallucination**:
  - Spatial insights: Diagnose UI friction by correlating high-click hotspots and dead clicks (unresponsive elements);
  - Provide the skeleton SVG preview link directly for visual inspection.

---

### Stage 4: Standard Scenario Queries via Prompt Library

#### `loopie action list` (Catalog of 43 Pre-built Analytics Actions)

```text
<CLI> action list --json
```

- **Key Output Fields**:
  - `total`: Total number of available actions (43)
  - `actions` list:
    - `id`: Action identifier (e.g. `pre_subscription_funnel`, `create_retention_matrix`, `ab_test_comparison`)
    - `title`: Action title
    - `category`: Action domain (A/B testing, retention, growth, dashboard, etc.)
    - `commands`: Recommended CLI sequence for this recipe
- **Key Parameters**:
  - `list`: Catalog all available action definitions
- **Boundaries & Anti-Hallucination**:
  - Directory navigation: Find matching action IDs based on user goals (funnels, retention, A/B experiments, ICE scoring);
  - Never confuse pre-built official actions with ad-hoc user prompts.

#### `loopie action <id>` (Action Orchestration & Step Guidance)

```text
<CLI> action <action_id> --json
```

- **Key Output Fields**:
  - `action.id`: Action identifier
  - `action.title`: Action title
  - `action.category`: Category
  - `action.steps`: Standardized sequential execution steps
  - `action.commands`: Recommended CLI command sequence
  - `action.foundation`: Textbook statistical and methodological foundation (e.g. SRM test, Kaplan-Meier curves)
  - `action.source`: Academic literature and textbook citation
- **Key Parameters**:
  - `<action_id>`: Action ID with fuzzy matching (e.g. `funnel`, `retention`, `ab-test`, `ice`)
- **Boundaries & Anti-Hallucination**:
  - Execute steps and commands sequentially as prescribed; do NOT skip steps or invent ad-hoc logic;
  - Strictly adhere to the **3-Tier Graceful Degradation Strategy** for small sample sizes below.

---

### Stage 4.5: Data Catalog & Dimension Discovery

> ⚠️ **Three-Step Query SOP Guardrail**:
> 1. **Step 1: Discover Project**: Run `loopie apps list` to find the target `app_id`;
> 2. **Step 2: Inspect Schema & Dimensions**: Run `loopie schema [app_id] --json` to probe the 15 supported metrics, 14 dimensions, and valid filter operators;
> 3. **Step 3: Query Business Telemetry**: Construct `loopie query --filter <field>=<value>` using discovered valid fields.
> **AI Agents are strictly prohibited from hallucinating or guessing dimension names**.

#### `loopie schema` (Data Schema & Dimension Discovery)

```text
<CLI> schema [app_id] [--json]
```

- **Aliases**: `dimensions`, `meta`
- **Key Fields to Inspect**:
  - `metrics`: Array of supported metrics (`key`, `label`, `description`, `default_chart_type`)
  - `dimensions`: Array of supported dimensions (`key`, `label`, `description`, `compatible_metrics`)
  - `filter_operators`: Supported filter operators (`eq`, `in`)
  - `time_grains`: Supported time grain aggregations (`none`, `hour`, `day`)
- **Key Input Parameters**:
  - `[app_id]`: Optional target application ID, defaults to reading local `.loopie.json`
  - `--json`: Output full raw metadata JSON for programmatic agent consumption
- **Boundaries & Anti-Hallucination**:
  - Pre-query gate: Always run `schema` before executing complex queries with `--filter` or `--group-by`;
  - Zero-config auto resolution: Reads local `.loopie.json` if present; accepts explicit `app_id` argument if absent.

---

### Stage 5: Advanced AI Queries & Complex Analytics

#### `loopie query` (Multi-Dimensional Timeseries Metrics & Slicing)

```text
<CLI> query --metrics <metrics> [--range 7d] [--grain day|hour] [--group-by <dimension>] [--filter <k=v>] [--zero-fill] --json
```

- **Key Output Fields**:
  - `panels`: Metric timeseries data panels (each with points containing `timestamp` and `value`)
  - `agent_brief`: Low-token volatility summary (Peak, Trough, Spikes)
  - `timezone`: Timezone aligned for query
- **Key Parameters**:
  - `--metrics <list>` (alias `--metric`): Metric names (`pageviews`, `visitors`, `sessions`, `clicks`, etc.)
  - `--range <range>`: Time range (`7d` default = last 7d vs prior 7d days 8–14; `24h`, `30d`, or explicit `YYYY-MM-DD..YYYY-MM-DD`)
  - `--from <date>` / `--to <date>`: Explicit window bounds (`YYYY-MM-DD` or RFC3339; also supported on `summary`, `pages`, `paths`)
  - `--timezone <tz>` (alias `--tz`): IANA timezone (e.g. `Asia/Shanghai`, `UTC`)
  - `--grain <grain>`: Aggregation granularity (`day`, `hour`, or `none`)
  - `--group-by <dimension>`: Breakdown dimension (e.g. `browser`, `device`, `country`, `os`, `page_path`)
  - `--filter <expression>`: Filter conditions (`=`, `!=`, `>`, `<`, `>=`, `<=`, `in`)
  - `--zero-fill`: Automatically fills gaps in timeseries data with zeros for unbroken trendlines
  - `--file <path>`: Load complex nested panel queries from a JSON configuration file
- **Boundaries & Anti-Hallucination**:
  - **Time Window Policy**: When the user asks about a specific date or calendar period (e.g. yesterday, last week, last month, specific historical day), compute exact calendar dates from the current date and pass `--range YYYY-MM-DD..YYYY-MM-DD` (or `--from`/`--to`) with `--tz`. Do not rely on ambiguous natural-calendar shortcuts. When no time range is specified, default to the last 7 days (compared against the prior 7 days, days 8–14).
  - **Non-Additive UV**: Never sum daily or per-page `unique_visitors` buckets to estimate a whole-window total; use `--grain none` (without `--group-by`) or `summary` for deduplicated whole-window UV.
  - Precise attribution: Attribute peaks, troughs, and sudden spikes; avoid meaningless tabular number dumps;
  - **Live Schema & 8-Dimension Filter Cap**: Combine at most **8 distinct dimensions** per query using `eq` and `in` only (merge multi-value selections on the same dimension into `in`); `collection_platform` remains deferred (P2);
  - **Sampling and retention** Use the query response boolean `estimated` and metric lists. A sample rate alone leaves the state unknown. Never infer estimates from ingestion headers. Free retains raw events for 31 days and Paid for 3 years, with a 90-day downgrade grace period. Distinguish expired history from zero traffic or API failures.
  - **`rage_click` queries**: `rage_click` has no dedicated backend route; it always goes through `POST /api/ai/apps/{app_id}/analytics/query` (the `panels` field is required), and in the CLI via `<CLI> query --metrics event_count --group-by path --grain none --filter "event_name=rage_click" --range 7d --json`. Thresholds are fixed at a 2-second window / 30px Euclidean distance / more than 4 clicks (5th click fires); never write "4 or more", and never count or infer Canvas `dead_click`.

#### Authoritative Server-Side Billing & Commercial Conversion Funnel

- **Strict Boundary**: Browser SDK (HTML `data-token` / `data-host` or React/Next.js `initLoopie({ token, host })`, never legacy `data-app-id` / `appId`) handles behavioral tracking and login `identify(user_id)` only. Revenue and refunds are 100% server-side via `POST /api/v1/ingest` using `sec_xxx` (`LOOPIE_SECRET_KEY` env var) and `X-Loopie-App-Id` (never expose `sec_xxx` in frontend code; public `/v1/collect` rejects financial events).
- **Event Payload**: Emit `event_type = "revenue"` or `"refund"` with idempotent `event_id`, `user_id`, `environment`, `properties.amount`, and 3-letter ISO `currency` (1–100 events per batch; 3-line examples available for Python, Go, Node.js, and cURL).
- **CLI Query Entrypoints**:
  - Net revenue reconciliation: prefer `<CLI> query --metrics revenue_composition --range 30d --json` (grouped independently by `currency`, subtracting refunds and supporting negative net revenue);
  - End-to-end commercial funnel (First Web Visit → Login `identify` → Server-Side `revenue`): use `<CLI> query --metrics conversion_funnel --range 14d --json`;
  - Read-only SQL: all authoritative billing events live in `events` (there is no `revenue_events` table); `user_aliases` is an internal backend identity-stitching warehouse table—for standard CLI analytics, use the open `summary`, `query`, `pages`, `paths`, `heatmap`, and `sql` entrypoints.

#### `loopie sql` (ClickHouse Raw Event Read-Only Secure SQL Analytics)

```text
<CLI> sql --query "<sql>" [--query-timeout 30] [--max-rows 5000000] --json
```

- **Key Output Fields**:
  - `columns`: Column names and data types
  - `rows`: 2D result dataset
  - `total_rows`: Total rows matched
  - `elapsed_ms`: Execution time in ClickHouse (milliseconds)
- **Key Parameters**:
  - `--query "<sql>"` or command argument: Analytical read-only SQL string
  - `--stdin`: Read large, complex SQL queries from standard input
  - `--param <k=v>`: Parameter binding (use `:key` or `{key}` in SQL to prevent injection)
  - `--query-timeout <seconds>`: Server-side SQL execution timeout in seconds (defaults to `30`; distinct from the global HTTP flag `--timeout <duration>`, e.g. `30s`)
- **Boundaries & Anti-Hallucination**:
  - **Read-Only Safety Red Line**: The CLI enforces read-only operations; `INSERT`, `UPDATE`, `DELETE`, `DROP`, `ALTER`, `TRUNCATE`, and DDL statements are strictly blocked;
  - Single-statement constraint: Defends against multi-statement SQL injection; hard limit of 5,000,000 scanned rows per query.

---

### System Operations & Diagnostics

#### `loopie doctor` (Full Environment Health Check & Diagnostic Triage)

```text
<CLI> doctor --json
```

- **Key Output Fields**:
  - `local_config`: Local application configuration and App ID status
  - `sdk_dependency`: Whether `@loopie-sh/sdk` dependency exists in `package.json`
  - `code_injection`: Bootstrap code injection location and status
  - `ingestion_connectivity`: Ingestion API connectivity and latency (ms)
  - `auth_credential`: Access Secret credential status
  - `email_binding`: Account email binding and quota status
- **Key Parameters**:
  - Zero-side-effect diagnostic probe; requires no additional flags
- **Boundaries & Anti-Hallucination**:
  - Actionable remedies: When checks return `fail` or `warn`, present immediate, concrete remedies (e.g. running init, inject, or bind).

---

## Execution & Interaction Guardrails (Vibe Coder First)

1. **Zero-Command Delivery**: All CLI commands are executed silently in the background with `--json`. NEVER print raw CLI command strings, terminal parameter tables, or command cheat-sheets in chat.
2. **Web Manual Delivery**: The `guide-only` basic flow delivers this card alone, using the actual returned service URL. `install_and_onboard` continues its SOP and delivers integration results, metric/improvement guidance, and pending email/activation steps:
   ```markdown
   🎉 Loopie CLI installed successfully!
   Check the User Guide, it will guide you through the remaining steps.
   👉 [Open Loopie User Guide](http://127.0.0.1:14188)
   ```
3. **Natural Language Choices**: When user decisions are required (e.g. framework confirmation, time window selection), present **2 to 3 concise, plain-language options** for the user to choose from; never output technical flags.
4. **Secure Credential Injection**: When configuring credentials, do not echo the secret in responses; inject securely via standard input: `<CLI> auth set --secret-stdin`.

## Result Delivery Guidelines

Follow a structured, plain-language delivery format:

1. **Key Takeaway (TL;DR)**: 1-2 plain sentences highlighting the most significant metric change or anomaly;
2. **Metric Summary**: Compact summary of PV, UV, dwell time, and bounce rate;
3. **Behavioral Evidence**: Cite data from `pages`, `paths`, or `heatmap` to explain user reasons. For click data, also state `semantic_event_id`, `binding_source`, `context_version`, and any cloud policy gaps, distinguishing "bound semantic control / unbound native click / data disabled or dropped by policy"; never present "missing data" as "the user did not click";
4. **Actionable Next Steps**: Provide 1-2 concrete, realistic product or design improvement suggestions.

## Error Handling & Degradation

- **3-Tier Graceful Degradation Strategy for Small Samples**:
  1. *Standard Mode* (sufficient sample): Deliver full metrics, significance tests, and causal inference;
  2. *Directional Signal Mode* (early stage or < 7 days): Clearly declare as "directional early signal"; present absolute counts and drop-offs without claiming statistical significance;
  3. *Baseline & Diagnostic Mode* (sparse visits): Report descriptive counts and pipeline health; provide suggestions to drive early traffic; **NEVER respond with "data insufficient to analyze"**.
- **Fail Fast on Network Disruption**: When CLI returns `NETWORK_UNREACHABLE`, stop immediately and inform the user that the service is currently unreachable; **NEVER guess local ports, NEVER fake readiness, and NEVER scan untracked workspace scripts**.
- **Rate Limiting (429)**: Stop flooding requests; apply exponential backoff (1s, 2s, 4s) before retrying.

### Error Codes Quick Reference

| Error Code | Meaning | Recommended Action |
|---|---|---|
| `CLI_NOT_INSTALLED` | CLI is not installed | Ask for explicit consent, then run `setup.ps1` or `setup.sh` |
| `APP_NOT_FOUND` | No local application configuration detected or target app does not exist | [HITL Query Guardrail] STRICT: NEVER silently run init to inject code or blindly create an app in the background! Immediately halt automated triage, report to user that the app was not found or does not exist, and guide user to run <CLI> manual to view the guide or provide an explicit --app-id. |
| `AUTH_REQUIRED` | Advanced analytics require authentication | Ask user for email in chat to run `auth bind` or run `auth set --secret-stdin` |
| `NETWORK_ERROR` | Network failure or unreachable | Halt immediately and inform user; never guess local ports |
| `RATE_LIMITED` (429) | Request rate limit exceeded | Pause calls and retry with exponential backoff (1s, 2s, 4s) |
| `INVALID_ARGS` | Missing/invalid parameters or missing local `.loopie.json` (without `--app-id`) | Check parameters against official specs; never invent parameters |
| `FILE_EXISTS` | Target context file already exists | Pass `--force` if overwriting is intended |
| `APP_ID_MISMATCH` | Context application ID mismatch | Verify workspace app matches context declaration; reject sync |
| `INVALID_SCHEMA` | Semantic / Evidence JSON violates the Schema | Fix per `details.report` and Schema v4 |
| `INVALID_BUNDLE_CONTRACT` | Single-file semantic packaging contract failed validation (structure / duplicate keys / ambiguous alias or anchor / route template / state guard / content-hash mismatch; exit code `2`) | Fix the bundle input per the validation errors and re-run `context export --source bundle`; never overwrite a valid prior file |
| `LEGACY_SCHEMA_MIGRATION_REQUIRED` | A legacy Semantic v3 file was rejected because `--allow-legacy-v3=false` was passed explicitly | Legacy files are allowed by default (`--allow-legacy-v3=true`); to write a v4 contract, re-semanticize with the current CLI `context generate` and resubmit |
| `EVIDENCE_NOT_FOUND` | Referenced `evidence_id` is absent from the local evidence index | Re-run `context generate` or remove invalid reference; never invent IDs |
| `ACCOUNTING_IMBALANCE` | Conservation ledger imbalanced (`silent_skipped > 0` or unbalanced) | Fix scan configuration and re-run `context generate`; never apply while imbalanced |
| `DICT_VERSION_MISMATCH` | Artifact `dict_version` differs from the CLI-embedded dictionary | Re-run `context generate` with the current CLI to align |
| `GATE_VIOLATION` | H1–H7 or D1–D3 hard gate failed | Fix the semantic artifact per `details.report`, then re-apply |
| `WRITE_GUARD_FAILED` | Path write guard blocked an out-of-bounds or read-only target | Ensure the target path stays inside the allowed workspace directory |

### Exit Code Mapping (v4)

| Exit Code | Meaning | Agent Handling |
| :---: | :--- | :--- |
| `0` | Success; all conservation and gates passed | Continue |
| `2` | Invalid args / path / syntax or unknown subcommand (including explicit `--allow-legacy-v3=false` rejecting a legacy file, and single-file packaging validation failure `INVALID_BUNDLE_CONTRACT`) | Fix input before retrying |
| `5` | Network unreachable | Halt immediately and report truthfully |
| `7` | Environment unavailable | Production context commands need no Node/Python; verify environment |
| `10` | Conservation ledger imbalanced (`ACCOUNTING_IMBALANCE`) | Re-run `context generate` |
| `11` | Dictionary version lock mismatch (`DICT_VERSION_MISMATCH`) | Re-run `context generate` with the current CLI |
| `12` | Hard gate violation (`GATE_VIOLATION`) | Fix the semantic artifact per `details.report` |
| `13` | Path write-guard failure (`WRITE_GUARD_FAILED`) | Fix write target path; never write outside sandbox |

> Priority: `2` / `7` → `11` → `13` → `10` → `12`. When several failures occur, the first in this order is returned.

## Analytics Definitions, Sampling Weights, Breadcrumbs & Tiered Retention (A13)

- **Unified UV & SQL Boundary**: Within the same app, environment, window, and filters, the backend deduplicates anonymous IDs and signed-in `user_id`s via identity aliases. Cross-day and cross-platform UV must be deduplicated once over the full window and target platform set—never sum daily or per-platform UV. In SQL, `coalesce(nullIf(user_id, ''), anonymous_id)` is only a row-level fallback, not identity merging; use backend `unique_visitors` for authoritative unified UV. `schema --json` includes `cli_uv_definition`.
- **Three-State Metadata & Collector Header Isolation**: Queries, summaries, page rankings, paths and heatmaps explicitly distinguish `observed` (`estimated: false`), `estimated` (`estimated: true`), and `unknown` (missing valid flag, even if a rate is present). Always verify returned `window` and `applied_filters` before comparing metrics. Collector response headers (e.g., `X-Loopie-Sample-Rate`) are for ingestion negotiation only—never treat them as query metadata.
- **Tiered Raw-Event Retention**: Raw events are retained for **31 days** on Free and **3 years** on Paid plans, with a **90-day grace period** after downgrade. Previously retained historical aggregates remain viewable within their coverage, while raw-dependent breakdowns, pages, and paths reflect surviving raw data. Purged raw events cannot be recovered by upgrading; always state the visible range and never interpret purged history gaps as zero activity.
- **Monthly quota** Free includes 100K events/month. All plans continue collecting at 100% of monthly quota and stop accepting new data at 110% (HTTP 429). Historical dashboards remain available. Sampling weights never multiply billed usage.
- **Interaction sampling** Independently of quota, confidence targets and interaction volume determine sticky per-visitor sampling for clicks, scrolling and heatmaps (rates `1.0` / `0.2` / `0.05`, weights `1` / `5` / `20`). Core events always use `weight=1`. When `sampling_scope=interactions_only` and `estimated=true`, only interaction metrics are weighted estimates. UV, PV, retention and revenue remain exact for collected data. Check `exact_metrics` and `sampled_metrics` and never reapply weights.
- **Diagnostic Breadcrumbs**: Up to **30 recent steps** in `properties.$breadcrumbs` are attached to individual feedback or error reports. Access is constrained by report permissions; breadcrumbs are diagnostic attachments only and contribute zero PV, click, path, or funnel counts.

## Complex UI Sub-Item Drilldown & Web Game Instrumentation/Diagnostics (A8)

- **Virtual Scene Paths (`setVirtualPath`)**: For Phaser (`Scene.create`), PixiJS (scene manager), and Cocos Creator (`onLoad`/`start`), wrap `client.setVirtualPath("/scene/<scene_name>", "<title>")` using the `/scene/...` prefix. The backend maps `virtual_path` into `path`, directly reusing `paths` and `analytics/query` (`dimension: "path"` / `conversion_funnel`) for level progression and drop-off analysis.
- **Canvas Key Decisions & Dynamic List Primary Keys**: For key Canvas decisions (car selection, level pick, revive, purchase), add one line in the business callback: `client.track("<event_name>", { sub_item_id, sub_item_label })`. Fixed-order DOM lists may use `dom_ordinal` for positional disambiguation; dynamically sorted/filtered lists MUST use stable `data-loopie-object-id` or `sub_item_id`—**NEVER** treat `dom_ordinal` as a business primary key. Group event families only by `event_name` (`custom_events`) or `semantic_event_id` (`event_count`)—**NEVER** aggregate by unique `event_id`.
- **Query & Diagnostic Templates**:
  - Sub-item drilldown: `analytics/query` with `metric: "custom_events"`, `dimension: "sub_item_id"` (or `"sub_item_label"`), `filters: [{ field: "event_name", op: "eq", value: "<event_name>" }]`; filter out `value <= 0` and `dimension === "unknown"` empty placeholders and report genuine empty states.
  - Canvas 32×32 spatial heatmap: `metric: "canvas_heatmap"`, `chart_type: "table"` (backed by `heatmap_grid_snapshot` compressed `"index:count,..."` string, `0..1023`).
  - `rage_click` anomaly triage: `metric: "custom_events"`, `dimension: "path"`, `filters: [{ field: "event_name", op: "eq", value: "rage_click" }]`; use read-only SQL for coordinate hotspots (`canvas_x_pct` / `canvas_y_pct`).
- **Strict Red Lines**: NEVER recommend or introduce inferring Canvas button semantics from static percentage pixel zones, and NEVER recommend or report Canvas `dead_click`. See `references/cli.md` for full code snippets.
- **Game mode onboarding (A32)**: Load with `<script data-mode="game">` (npm equivalent `initLoopie({ token, mode: "game" })`). `setVirtualPath(path, title)` emits a pageview immediately and injects `path` / `title` / `properties.virtual_path`; before a level switch the SDK flushes the previous level's 32×32 grid, and `level_complete` / `level_fail` append `canvas_clicks` and `canvas_apm`. `mode="auto"` is migration-only; new integrations should use `game`.
- **Rage-click triage semantics (A32)**: `rage_click` has no dedicated route and goes through `analytics/query`; thresholds are 2s / 30px Euclidean / more than 4 clicks (5th fires). After locating a level, layer `heatmap_grid_snapshot` with `level_fail` to separate "one spot hammered" from "the whole level fails together"; drill coordinate hotspots (`canvas_x_pct` / `canvas_y_pct`) with read-only SQL.
- **Three fine-grained markers (A32)**: `data-loopie-field` on the semantic cell or any ancestor (column reordering must really move DOM nodes, not CSS `order`); `contextmenu` only when the target has `data-loopie-label` or an ancestor has `data-loopie-menu`, with plain right-clicks reporting nothing; native `<details>` / `<summary>` read `open` after the default toggle and report `properties.data_state` — never `track` the state again in `onclick`.

## SDK Consent, Privacy Preflight & Collection Toggle Quick Reference (A102)

- **Full 13-language guide**: https://loopie.one/docs/sdk — contains pure HTML/JS, React, Next.js, Vue, CookieYes, Cookiebot, OneTrust integration examples and a copy-ready minimal consent banner template. Keep answers concise and link to this page; do not paste long framework examples or banner HTML into CLI responses.
- **Default collection & privacy preflight**: Before persisting identifiers, the SDK calls `/v1/privacy/consent`. Standard regions collect normally with a first-party `anonymous_id` and session ID in `localStorage`. For the EU/EEA/UK 31 countries the preflight returns consent-required: the SDK runs an ephemeral, zero-browser-storage session (Daily Salt Hashing) and dispatches `loopie:consent-required` on `document`. A failed or inconclusive preflight also falls back to ephemeral; explicit denial stops collection. A suspended app returns `X-Loopie-Collection-State: disabled` from both `/v1/privacy/consent` and `/v1/collect`, so even the first pageview is not sent.
- **Visitor consent quick reference**:
  - `loopie:consent-required`: DOM event on `document`; open your own consent UI when it fires.
  - `window.loopie.setConsent(true)` / `window.loopie.setConsent(false)`: boolean only, effective immediately without a page reload. Never pass strings such as `"denied"` (truthy in JavaScript).
  - `data-tracking-consent="granted"` skips preflight and collects normally from load; `"denied"` disables collection. `data-privacy-preflight="false"` disables preflight only when the host intentionally handles consent outside Loopie.
  - `data-loopie-ignore` excludes a subtree from tracking.
  - Framework, CMP, and minimal banner examples: https://loopie.one/docs/sdk
- **FAQ: How do visitors turn anonymous statistics on or off with a remembered preference?**
  - Use `window.loopie.disable()` / `window.loopie.enable()`; both share the same state machine as `setConsent()`.
  - `disable()` stops collection immediately, cancels pending and retry queues, clears anonymous and session IDs, and writes only a minimal `loopie_opt_out` preference flag locally (no identity or tracking data). On the next visit or page load, the SDK reads that flag first and stays completely silent: no preflight request, no pageview, no analytics storage writes.
  - `enable()` clears the flag and resumes collection without a page refresh. `window.loopie.isDisabled()` returns the read-only status.
  - `setConsent(false)` is page-session only and does not persist a preference across visits; use `disable()` when the choice must be remembered.

## Headless Feedback Internal Integration & Query Guide (Internal Only · Not for Public Promotion) (A12)

- **Positioning & Scope**: Headless feedback is an **internal-only foundation capability**. The SDK is silent by default and renders zero UI, styles, or copy; the host app owns all feedback UI. **No Web console feedback page is exposed at this stage, and this capability is NOT for public promotion.** Virtual-scene auto-following feedback in games is tracked separately under `A32`.
- **Integration & Frequency Capping**: Supports host-initiated `client.submitFeedback({ rating?, ratingScale?, feedback?, triggerType?, ruleId?, surveyId?, properties? })` (requires at least `rating` or `feedback`, `ratingScale` 1..100 default 5, `rating` integer 0..ratingScale, payload <= 48KB, sent via `/v1/collect` as first-class `event_type: "feedback"`, immediate flush, sampling-exempt weight 1), plus explicit host opt-in for local `exitIntent`, `inactivityMs` (`>= 1000`), and cloud `survey: { cloud: true }`, delivered via `onSurveyTrigger` and `window` `loopie:survey-trigger`. Silent when `survey` is omitted, consent is denied, or page is hidden; capped once per session (`loopie:survey_session`, also set by manual `submitFeedback`); cross-session cooldown via `ctx.markDismissed(hours?)` (`loopie:survey_cooldown`, defaults to cloud `cooldown_hours` or 24h; cleared on `client.reset()`).
- **Querying & Redaction**: Query the real `events` table (`WHERE event_type = 'feedback'`) via `loopie sql`—the SQL sandbox only allows `events` and there is no separate feedback table. Respect `SANDBOX_EVENT_COLUMNS` (use `path` for page context; `url`, `title`, and `auth_state` are not exposed in the SQL sandbox) and extract `rating`, `rating_scale`, `feedback`, `trigger_type`, `rule_id`, `survey_id` via `JSONExtract*`. Treat `properties.$breadcrumbs` strictly as a diagnostic attachment per A13. SQL access is Owner-only (401 for anonymous, non-owner, or `app_token`); redact user/session IDs and PII in any outputs. See `references/cli.md` for verified SQL and SDK examples.

## Advanced Semantic Instrumentation FAQ (A100 / Route A3)

- **Default stays zero code changes**: SDK L0/L1 auto-collection already covers page views, clicks, scrolls, SPA navigation, and page-structure snapshots. Do not instrument the whole site. Enter advanced instrumentation only when auto semantic coverage is insufficient for a key user path: unresolved semantic matches, repeated same-label rows/cards, multi-element form actions, context/dropdown menus or portals, Canvas/WebGL/game/keyboard-only actions, click-to-effect causal chains, or sensitive/decorative areas that need masking.
- **Two-layer output**: Layer 1 keeps host DOM minimal with only short keys (`data-loopie-id`, `data-loopie-object-id`, `data-loopie-field`, `data-loopie-menu`, `data-loopie-label`, `data-loopie-ignore`); never put long descriptions or JSON into DOM attributes. Layer 2 synchronizes an external semantic contract JSON (aligned with A33 cloud sync) that registers `funnel_stage`, `importance` (`primary` | `secondary` | `chrome`), and `expected_outcome` for every `data-loopie-id`.
- **Critical conversion pairing**: Click actions that trigger a core business result (add to cart, place order, submit score) must pair with the business success event `window.loopie.track(...)`; express this in the contract as `expected_outcome: "emit_event:<event_name>"` so it can be cross-checked.
- **`chrome` baseline controls**: Sidebar collapse, theme switch, language selector and similar shell controls are tagged uniformly and marked `importance: "chrome"` in the external contract; analysis filters them on demand so capture stays 100% complete without polluting main funnel/path graphs.
- **Full guide and examples**: See [Instrumentation Guide](references/instrumentation-guide.md) for trigger conditions, all 6 static markers + dynamic APIs, contract format, `chrome` policy, and 4 typical scenarios (standard web/dynamic lists, forms/menus, React/Vue wrapper pass-through, Canvas/games).
- **Read-only validator loop**: Run `node scripts/validate_instrumentation.mjs <targetDir> --contract <contract.json> --json` (add `--strict` to fail on errors) to check DOM anchors, legacy prefixes, duplicate/empty/PII values, dynamic API calls, and contract consistency (`CONTRACT_MISSING_ID`, `CONTRACT_INVALID_IMPORTANCE`, `CONTRACT_ORPHAN_ID`, `MISSING_EXPECTED_TRACK_EVENT`). Fix every error and explain or fix warnings before delivery.

## Reference Documentation (On-Demand Reading)

- Complete CLI parameter reference: Read [CLI Manual](references/cli.md).
- Statistical methodology & 43 prompt presets: Read [Analytics Theory Library](references/analytics-theory.md).
- Advanced semantic instrumentation (A100 / Route A3): Read [Instrumentation Guide](references/instrumentation-guide.md).
