# Loopie Advanced Semantic Instrumentation Guide (A100 / Route A3)

> Audience: coding agents and developers instrumenting a Loopie CLI user's app.
> Route A3 = **specification + typical examples + read-only validator loop**.
> Product default stays **zero code changes**: SDK L0/L1 auto-collection already covers page views, clicks, scrolls, SPA navigation, and page-structure snapshots. Only enter this guide when auto semantic coverage is insufficient for a key user path.

---

## 1. Trigger Conditions

Enter advanced instrumentation only when at least one condition below applies. Otherwise keep the default zero-change integration.

| ID | Symptom | Why auto-collection is insufficient | Primary tool |
|---|---|---|---|
| T1 | Click lands in `$semantic_match_review` (unresolved semantics) | Built-in dictionary did not match this control | `data-loopie-id` |
| T2 | Many repeated same-label buttons (table rows, cards, list items) | Auto collection only yields `dom_ordinal`; cannot tell row 3 from row 5 | `data-loopie-id` + `data-loopie-object-id` |
| T3 | One business action spans multiple elements (inputs + submit + hints) | Need to know which field group the user acted on | `data-loopie-field` + `data-loopie-id` |
| T4 | Key action lives in a context/dropdown menu or portal overlay | DOM path is unstable across portals | `data-loopie-menu` + `data-loopie-label` |
| T5 | Key action is not on DOM (Canvas, WebGL, 3D scene, game level, keyboard-only) | No clickable DOM node exists | `window.loopie.setVirtualPath()` + `window.loopie.track()` |
| T6 | Need a click -> downstream effect causal link (modal, request, state change) | A click alone cannot explain what it caused | `getInteractionId()` / `recordCausalEffect()` |
| T7 | Sensitive area (payment password keypad, identity form) or purely decorative area | Must not be collected or used as a navigation parent | `data-loopie-ignore` |

Rules of restraint: one page usually needs only **3-15 markers**; never blanket-tag every clickable element; never add markers purely to "make metrics look fuller".

---

## 2. Layer 1 - Minimal DOM Markers (Host DOM Stays Minimal)

All six markers are plain `data-*` attributes accepted by browsers and passed through by React/Vue to real DOM elements. Keep the DOM layer minimal: **only short keys/structure hints belong in DOM attributes; never store long descriptions or JSON blobs in DOM attributes**.

| Attribute | Purpose | Reported field | Key constraints |
|---|---|---|---|
| `data-loopie-id` | Stable element action ID | `properties.target_id` (contract anchor) | Unique per page; charset `[a-z0-9._:-]`; module-action naming (`cart-remove`); no dynamic values/PII |
| `data-loopie-object-id` | Business object ID for repeated template rows/cards | `properties.object_id` | Stable business identifier (SKU, order code, internal ID); never phone/email/ID-card; keep on the action element |
| `data-loopie-field` | Form field-group ownership | `properties.field` | Write once on a group container; logical field name (`shipping-address`), not input value |
| `data-loopie-menu` | Menu container logical name | Context-menu events + optional `object_id` | Write on the menu container; survives portal/teleport to `body` |
| `data-loopie-label` | Menu item label | Context-menu `label` | Write on the menu item; use stable action keys (`duplicate`), not display copy |
| `data-loopie-ignore` | Mask a whole subtree | - | Subtree root; clicks degrade to sanitized native click, no semantic match, not a navigation parent |

Priority when attributes collide:

```
data-loopie-ignore > data-loopie-object-id > data-loopie-id > data-loopie-field / menu / label
```

Do not put both `data-loopie-ignore` and `data-loopie-id` on the same element (ignore wins; remove the redundant marker).

### Static examples

```html
<button data-loopie-id="checkout-submit">Submit order</button>

<button
  data-loopie-id="order-cancel"
  data-loopie-object-id={order.code}
  onClick={() => cancel(order)}
>Cancel</button>

<div data-loopie-field="shipping-address">
  <input name="street" />
  <input name="city" />
</div>

<ul data-loopie-menu="row-actions">
  <li data-loopie-object-id={row.id}>
    <button data-loopie-label="duplicate">Duplicate</button>
  </li>
</ul>

<div data-loopie-ignore>
  <!-- payment password keypad / OTP input -->
</div>
```

---

## 3. Dynamic APIs (Write in Business Code)

Always guard with optional chaining (`window.loopie?.`) and SSR-safe checks; `window.loopie` only exists after SDK initialization.

| API | When to use | Key rules |
|---|---|---|
| `window.loopie.track(eventName, properties?, options?)` | Business nodes **outside the click itself** (submit success, scene entered, decision made) | `snake_case` event names (`checkout_submitted`, `race_started`); business dimensions only, no PII; `{ priority: 'immediate' }` for critical terminal events |
| `window.loopie.setVirtualPath(path, title?)` | Scene/step changes that do **not** change the URL (game scenes, SPA wizards) | Path starts with `/`, no query string, no PII; call once at scene entry, not per frame |
| `window.loopie.getInteractionId(nativeEvent)` | Link a click to a downstream effect | Pass the native event (`e.nativeEvent` in React); valid 5 minutes within the tracker instance |
| `window.loopie.recordCausalEffect({ child_type, child_id, interaction_id })` | Record an observed effect of a click | `child_type` in `modal \| request \| state_change \| navigation \| toast`; only when causality is confirmed |
| `refreshSnapshot()` / `flush()` / `identify()` / `reset()` | Optional utilities | Do not add unless a concrete need exists |

Division of labor:

- **The click itself** -> static `data-loopie-*` marker.
- **Changes beyond the click** (modal opened, submit succeeded, scene switched) -> `track()`.
- Never describe the same action with both a static marker and `track()` inside the same `onClick` (double counting).

---

## 4. Layer 2 - External Semantic Contract Metadata (Synced)

Layer 1 keeps the host DOM minimal. All semantic meaning lives in a **local external contract JSON** (aligned with A33 cloud sync). For every `data-loopie-id` in source, register one structured entry with exactly these three fields:

| Field | Meaning | Rules / examples |
|---|---|---|
| `funnel_stage` | Business domain and flow stage | Non-empty string, `domain.stage` convention: `checkout.add_to_cart`, `checkout.submit_order`, `race.start`, `ui.layout` |
| `importance` | Action importance level | Strict enum: `primary` \| `secondary` \| `chrome` |
| `expected_outcome` | Expected follow-up result | Non-empty string: `open_modal`, `page_navigation`, `emit_event:cart_item_added`, `ui_toggle`, `state_change` |

Recommended contract format:

```json
{
  "elements": {
    "checkout-submit": {
      "funnel_stage": "checkout.submit_order",
      "importance": "primary",
      "expected_outcome": "emit_event:checkout_submitted"
    },
    "nav-cart": {
      "funnel_stage": "cart.view",
      "importance": "primary",
      "expected_outcome": "page_navigation"
    },
    "ui-sidebar-toggle": {
      "funnel_stage": "ui.layout",
      "importance": "chrome",
      "expected_outcome": "ui_toggle"
    }
  }
}
```

Array form is also accepted by the validator:

```json
[
  {
    "id": "checkout-submit",
    "funnel_stage": "checkout.submit_order",
    "importance": "primary",
    "expected_outcome": "emit_event:checkout_submitted"
  }
]
```

### 4.1 Critical Conversion Action Pairing Check

Actions whose click triggers a core business result (add to cart, place order, submit score, purchase) must be checked for pairing with the business success event `window.loopie.track(...)`:

- Put the static marker on the click target (Layer 1) and register the contract entry with `expected_outcome: "emit_event:<event_name>"`.
- Ensure the business callback actually calls `window.loopie?.track('<event_name>', ...)` after the result succeeds (for example `cart_item_added`, `checkout_submitted`, `score_submitted`).
- The validator cross-checks every `emit_event:<name>` contract entry against literal `track('<name>')` calls in source and reports `MISSING_EXPECTED_TRACK_EVENT` when the pairing is absent.
- Do not duplicate the same click as both static marker and `track()` for the same action; pair the click marker with the **downstream success event** instead.

### 4.2 `chrome` Baseline Control Policy

Chrome-class baseline controls - **sidebar collapse**, **theme switch**, **language selector**, and similar layout/shell controls - follow one unified policy:

1. Tag them with static `data-loopie-id` just like business actions (for example `ui-sidebar-toggle`, `ui-theme-toggle`, `ui-lang-select`).
2. Register them in the external contract with `importance: "chrome"`.
3. Analysis filters them out on demand (`importance !== "chrome"`) when building main funnel/path charts.

Result: **100% capture coverage** (no blind spots in raw click data) while **business path graphs stay clean** and unpolluted by shell controls.

---

## 5. Four Typical Scenario Examples

### 5.1 Standard Web: Key Buttons and Dynamic Lists (T1, T2)

Before:

```tsx
<button className="btn-primary" onClick={submitOrder}>Submit order</button>

{orders.map((order) => (
  <tr key={order.id}>
    <td>{order.code}</td>
    <td>
      <button onClick={() => cancel(order)}>Cancel</button>
    </td>
  </tr>
))}
```

After (minimal DOM):

```tsx
<button className="btn-primary" data-loopie-id="checkout-submit" onClick={submitOrder}>
  Submit order
</button>

{orders.map((order) => (
  <tr key={order.id}>
    <td>{order.code}</td>
    <td>
      <button
        data-loopie-id="order-cancel"
        data-loopie-object-id={order.code}
        onClick={() => cancel(order)}
      >
        Cancel
      </button>
    </td>
  </tr>
))}
```

External contract:

```json
{
  "elements": {
    "checkout-submit": {
      "funnel_stage": "checkout.submit_order",
      "importance": "primary",
      "expected_outcome": "emit_event:checkout_submitted"
    },
    "order-cancel": {
      "funnel_stage": "order.cancel",
      "importance": "secondary",
      "expected_outcome": "open_modal"
    }
  }
}
```

Pairing in business code:

```ts
async function submitOrder() {
  const ok = await api.submitOrder();
  if (ok) {
    await window.loopie?.track('checkout_submitted', { plan: 'pro' });
  }
}
```

Notes: `data-loopie-id` is the same value across loop iterations (it means "what action"); instance identity comes from `data-loopie-object-id` (never from index or ID concatenation). Vue uses `:data-loopie-object-id="order.code"` for dynamic bindings.

### 5.2 Forms and Context/Dropdown Menus (T3, T4, T7)

After (DOM markers):

```tsx
<form onSubmit={handleSubmit}>
  <div data-loopie-field="shipping-address">
    <label>Shipping address</label>
    <input name="street" value={street} onChange={...} />
    <input name="city" value={city} onChange={...} />
  </div>

  <div data-loopie-field="payment-method">
    <select name="pay" value={pay} onChange={...}>
      <option value="alipay" data-loopie-id="pay-alipay">Alipay</option>
      <option value="card" data-loopie-id="pay-card">Bank card</option>
    </select>
  </div>

  <button type="submit" data-loopie-id="checkout-submit">Submit</button>
</form>

<div data-loopie-ignore>
  <label>Payment password</label>
  <input type="password" inputMode="numeric" maxLength={6} />
</div>

<ul className="context-menu" data-loopie-menu="row-actions" data-loopie-object-id={row.id}>
  {actions.map((a) => (
    <li key={a.key} data-loopie-label={a.key} data-loopie-object-id={row.id} onClick={() => run(a.key)}>
      {a.label}
    </li>
  ))}
</ul>
```

Dropdown selector:

```tsx
<button data-loopie-id="ui-lang-select" data-loopie-menu="lang-menu">English</button>
<ul data-loopie-menu="lang-menu">
  {langs.map((l) => (
    <li key={l.code} data-loopie-label={`lang-${l.code}`} onClick={() => pick(l.code)}>
      {l.label}
    </li>
  ))}
</ul>
```

Contract adds `checkout-submit` (`primary`, `emit_event:checkout_submitted`), `pay-alipay` / `pay-card` (`secondary`, `state_change`), and `ui-lang-select` (`chrome`, `emit_event:language_selected` if a selection event is tracked).

Notes: `data-loopie-field` goes on the field-group container once; menu labels use stable action keys, not translated visible text; sensitive fields use `data-loopie-ignore` from the source rather than relying on SDK key filtering.

### 5.3 React / Vue Wrapped Components Pass-Through (T1 + attribute forwarding)

Confirm the wrapper forwards attributes before tagging it:

| Framework | Default behavior | How to verify |
|---|---|---|
| React function component | Does **not** forward unless implemented | Check for `...rest` spread onto the root element |
| React `forwardRef` | Not guaranteed | Same, check `...rest` |
| Vue 3 | Forwards by default (`inheritAttrs: true`) | Check for `inheritAttrs: false` |
| Vue 2 | Forwards by default | Check `inheritAttrs: false` |

React wrapper that already forwards (usable directly):

```tsx
export function Button({ className, variant = 'default', ...props }: ButtonProps) {
  return <button className={cn(buttonVariants({ variant }), className)} {...props} />;
}

// Usage:
<Button data-loopie-id="dialog-confirm" onClick={handleConfirm}>Confirm</Button>
```

React wrapper that does **not** forward (minimal fix: add rest spread only):

```tsx
// Before
export function PrimaryButton({ label, onClick }: { label: string; onClick: () => void }) {
  return <button className="primary" onClick={onClick}>{label}</button>;
}

// After: only type + ...rest spread, nothing else changes
export function PrimaryButton({
  label,
  onClick,
  ...rest
}: { label: string; onClick: () => void } & React.ButtonHTMLAttributes<HTMLButtonElement>) {
  return (
    <button className="primary" onClick={onClick} {...rest}>
      {label}
    </button>
  );
}
```

Vue 3 wrapper with `inheritAttrs: false` (only add `v-bind="$attrs"` before `@click`):

```vue
<template>
  <button class="primary" v-bind="$attrs" @click="emit('click')">{{ label }}</button>
</template>
```

Fallback when modifying a widely used component is too risky: wrap it in a taggable native container, or report via `track()` at the usage site (do not do both for the same action):

```tsx
<DeepButton
  label="Export report"
  onClick={() => {
    window.loopie?.track('report_export_clicked', { report: 'monthly' });
    doExport();
  }}
/>
```

Container-level `object-id` inheritance: put `data-loopie-object-id={product.id}` on the outermost forwarded container (such as `Card`); child action buttons inherit it from the nearest marked ancestor. If the container does not forward attributes, put `object-id` on each action button.

### 5.4 Canvas / Mini-Games (T5, T6)

Canvas has no clickable DOM nodes, so static markers do not apply. Use game mode + virtual paths + discrete decision `track()` calls.

```ts
// Startup: game mode enables 32x32 canvas click aggregation and rage_click detection
await initLoopie({ token: 'app_public_xxx', mode: 'game' });

// On scene/level entry (not per frame)
await window.loopie?.setVirtualPath('/scene/race', 'Race');

// Discrete decision point inside game logic
function startRace() {
  window.loopie?.track('race_started', { scene: 'race' });
}

function useBoost() {
  window.loopie?.track('boost_used', { scene: 'race' });
}

// Terminal events: use immediate priority so they are not lost on page close
window.loopie?.track('race_finished', { level: 3, time_ms: 48210, rank: 2 }, { priority: 'immediate' });
```

Causal link from a DOM link click to a game panel:

```ts
function onStartClick(e: React.MouseEvent<HTMLAnchorElement>) {
  const interactionId = window.loopie?.getInteractionId(e.nativeEvent);
  startRace();
  if (interactionId) {
    window.loopie?.recordCausalEffect({
      child_type: 'modal',
      child_id: 'prep-panel',
      interaction_id: interactionId,
    });
  }
}
```

HUD and menus that are real DOM still use static markers plus contract entries:

```tsx
<div className="hud">
  <button data-loopie-id="hud-pause" onClick={pause}>Pause</button>
  <button data-loopie-id="hud-restart" onClick={restart}>Restart</button>
  <div data-loopie-ignore>{/* decorative minimap */}</div>
</div>
```

Contract for Canvas DOM HUD controls uses the same three fields; non-DOM decision events are documented in the contract via the static control or conversion action that triggers them, for example `race-start-button` -> `expected_outcome: "emit_event:race_started"`. Note that pure `track()` calls have no DOM `data-loopie-id`; do not invent contract entries for IDs that do not exist in source (they would be reported as `CONTRACT_ORPHAN_ID`).

---

## 6. Validation Loop (Read-Only Validator)

Command:

```bash
node scripts/validate_instrumentation.mjs <targetDir>
node scripts/validate_instrumentation.mjs <targetDir> --json
node scripts/validate_instrumentation.mjs <targetDir> --strict
node scripts/validate_instrumentation.mjs <targetDir> --contract contract.json
node scripts/validate_instrumentation.mjs <targetDir> --contract contract.json --json --strict
```

Options:

| Option | Description |
|---|---|
| `<targetDir>` | Required project root to scan (read-only; nothing is written into it) |
| `--contract <path>` | Optional external semantic contract JSON for two-layer consistency checks |
| `--json` / `--json-only` | Machine-readable JSON output |
| `--out <file>` | Write JSON report to a path outside the target directory |
| `--strict` | Exit code 1 when any `error` exists (warnings never fail strict mode) |

Scanned extensions: `.tsx .jsx .vue .ts .js .html .htm`. Skipped directories/files: `node_modules`, `dist`, `build`, `out`, `coverage`, `.git`, `.next`, `.nuxt`, `.turbo`, `.cache`, dot-prefixed directories, `*.min.js`, `*.d.ts`, `*.map`.

Exit codes: `0` normal (including warnings); `1` only with `--strict` and at least one error; `2` argument/directory/contract-load error.

### 6.1 Validation codes

DOM/API static checks (errors): `LEGACY_PREFIX`, `INVALID_ATTR_NAME`, `EMPTY_VALUE`, `UNDEFINED_VALUE`, `PII_IN_VALUE`, `TRACK_NO_NAME`, `TRACK_EMPTY_NAME`, `DUP_ID_SAME_FILE`.

DOM/API static checks (warnings): `ID_VALUE_FORMAT`, `OBJECT_ID_FORMAT`, `DUP_ID_CROSS_FILE`, `DYNAMIC_ID_EXPR`.

Contract checks (`--contract`):

| Code | Severity | Trigger |
|---|---|---|
| `CONTRACT_MISSING_ID` | error | A source `data-loopie-id` has no entry in the external contract |
| `CONTRACT_INVALID_IMPORTANCE` | error | `importance` is not one of `primary \| secondary \| chrome` |
| `CONTRACT_EMPTY_FUNNEL_STAGE` | error | `funnel_stage` missing or empty |
| `CONTRACT_EMPTY_EXPECTED_OUTCOME` | error | `expected_outcome` missing or empty |
| `CONTRACT_INVALID_ENTRY` | error | Malformed contract JSON shape/entry without an ID |
| `CONTRACT_ORPHAN_ID` | warning | Contract ID no longer exists in source |
| `MISSING_EXPECTED_TRACK_EVENT` | warning | `expected_outcome: "emit_event:<name>"` has no matching `track('<name>')` call in source |
| `CONTRACT_DUP_ID` | warning | Contract declares the same ID more than once |

### 6.2 Agent workflow

1. Read the trigger conditions and list a small instrumentation plan (element, action, Layer 1 marker, Layer 2 contract entry).
2. Apply minimal DOM markers and dynamic calls; update the external contract JSON in sync.
3. Run `node scripts/validate_instrumentation.mjs <targetDir> --contract <contract.json> --json`.
4. Fix every `error` using `problems[].file` / `line`; rerun until `errors == 0`.
5. Review each warning (cross-file ID reuse can be acceptable; missing contract IDs, orphan entries, and missing `emit_event` pairings usually need action).
6. Deliver with the final `summary.attributeCounts`, `summary.dynamicCalls`, and `summary.contract` counts.

Never delete markers just to make the validator green - fix the value/name/contract instead.

### 6.3 Self-test

```bash
node --check scripts/validate_instrumentation.mjs
node scripts/validate_instrumentation_selftest.mjs
```

The self-test verifies one positive contract fixture and the negative cases `CONTRACT_MISSING_ID`, `CONTRACT_INVALID_IMPORTANCE`, `MISSING_EXPECTED_TRACK_EVENT` (plus `CONTRACT_ORPHAN_ID`) with expected codes and exit codes.

---

## 7. Anti-Patterns and Acceptance Checklist

Anti-patterns (revert immediately):

- Blanket-tagging every clickable element.
- Putting random values, timestamps, indices, or business object IDs inside `data-loopie-id`.
- Putting descriptions or JSON strings into DOM `data-loopie-*` attributes instead of the external contract.
- Both a static marker and `track()` describing the same click.
- PII (phone, email, ID-card, password) in `data-loopie-object-id` or `track()` properties.
- Tagging a custom component without confirming attribute forwarding.
- Changing build config, adding dependencies, reordering imports, or reformatting files for instrumentation.
- Fabricating `interaction_id` or abusing `recordCausalEffect`.
- Creating contract entries for IDs that do not exist in source.

Acceptance checklist:

| Item | Pass criteria |
|---|---|
| Naming | Only `data-loopie-*`; no legacy prefix or spelling variants |
| Uniqueness | No duplicate `data-loopie-id` within the same page (same ID reused in a repeated list is expected) |
| Values | No empty values, no Chinese/whitespace, no PII, no random dynamic values |
| DOM layer | Only minimal keys/structure hints; no long descriptions or JSON in DOM |
| Contract layer | Every source `data-loopie-id` has `funnel_stage`, `importance`, and `expected_outcome` |
| Pairing | Critical conversion actions with `emit_event:<name>` have a matching `track('<name>')` call |
| Chrome policy | Sidebar toggle, theme switch, language selector tagged and marked `importance: "chrome"` |
| Coverage | Every planned key action has a marker or `track()`; marker count is in the same order as key action count |
| Build/run | `tsc --noEmit` / build passes; interactions unchanged |
| Diff | Only attributes/calls and contract entries added; no unrelated refactor |
| Validator | 0 errors; remaining warnings explained or fixed |
