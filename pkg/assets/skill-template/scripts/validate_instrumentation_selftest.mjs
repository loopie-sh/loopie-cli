#!/usr/bin/env node
/**
 * Self-test for validate_instrumentation.mjs --contract support.
 * Builds temporary fixtures under the OS temp directory and runs:
 *   - 1 positive case (expected PASS, exit 0)
 *   - 3 negative cases: CONTRACT_MISSING_ID, CONTRACT_INVALID_IMPORTANCE,
 *     MISSING_EXPECTED_TRACK_EVENT
 */

import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const validator = path.join(here, 'validate_instrumentation.mjs');

const SOURCE = `export function App() {
  return (
    <div>
      <button data-loopie-id="checkout-submit" onClick={submit}>
        Submit order
      </button>
      <button data-loopie-id="nav-cart" data-loopie-object-id={item.code}>
        Cart
      </button>
      <button data-loopie-id="ui-sidebar-toggle" onClick={toggleSidebar}>
        Collapse sidebar
      </button>
      <div data-loopie-field="shipping-address">
        <input name="street" />
      </div>
      <ul data-loopie-menu="row-actions">
        <li data-loopie-label="edit">Edit</li>
      </ul>
      <div data-loopie-ignore>
        <input type="password" />
      </div>
    </div>
  );
}

function submit() {
  window.loopie?.track('checkout_submitted', { plan: 'pro' });
}
`;

const BASE_CONTRACT = {
  elements: {
    'checkout-submit': {
      funnel_stage: 'checkout.submit',
      importance: 'primary',
      expected_outcome: 'emit_event:checkout_submitted',
    },
    'nav-cart': {
      funnel_stage: 'cart.view',
      importance: 'primary',
      expected_outcome: 'page_navigation',
    },
    'ui-sidebar-toggle': {
      funnel_stage: 'ui.layout',
      importance: 'chrome',
      expected_outcome: 'ui_toggle',
    },
  },
};

function clone(v) {
  return JSON.parse(JSON.stringify(v));
}

function runCase(name, contract, expected, sourceFiles = { 'src/App.tsx': SOURCE }) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'loopie-validator-selftest-'));
  try {
    for (const [relFile, content] of Object.entries(sourceFiles)) {
      const full = path.join(dir, relFile);
      fs.mkdirSync(path.dirname(full), { recursive: true });
      fs.writeFileSync(full, content, 'utf8');
    }
    let contractPath = null;
    if (contract) {
      contractPath = path.join(dir, 'contract.json');
      fs.writeFileSync(contractPath, JSON.stringify(contract, null, 2), 'utf8');
    }

    const args = [validator, dir, '--json', '--strict'];
    if (contractPath) args.push('--contract', contractPath);
    const res = spawnSync(process.execPath, args, { encoding: 'utf8' });
    let report = null;
    try {
      report = JSON.parse(res.stdout);
    } catch {
      report = null;
    }
    const codes = report ? report.problems.map((p) => p.code) : [];
    const ok =
      res.status === expected.exit && report !== null &&
      report.summary.verdict === expected.verdict &&
      report.summary.errors === expected.errors &&
      report.summary.warnings === expected.warnings &&
      expected.codes.every((c) => codes.includes(c)) &&
      (expected.absent || []).every((c) => !codes.includes(c));

    console.log(
      `${ok ? 'PASS' : 'FAIL'} ${name}: exit=${res.status} verdict=${report?.summary.verdict} ` +
      `errors=${report?.summary.errors} warnings=${report?.summary.warnings} codes=[${codes.join(', ')}]`
    );
    if (!ok) {
      console.error(`  expected: ${JSON.stringify(expected)}`);
      if (!report) console.error(`  stdout=${res.stdout}\n  stderr=${res.stderr}`);
    }
    return ok;
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

let allOk = true;

// Positive case: all contract checks pass, zero errors and zero warnings.
allOk = runCase('positive', clone(BASE_CONTRACT), {
  exit: 0,
  verdict: 'pass',
  errors: 0,
  warnings: 0,
  codes: [],
  absent: ['CONTRACT_MISSING_ID', 'CONTRACT_INVALID_IMPORTANCE', 'MISSING_EXPECTED_TRACK_EVENT', 'CONTRACT_ORPHAN_ID'],
}) && allOk;

// Negative 1: source ID missing from contract.
{
  const c = clone(BASE_CONTRACT);
  delete c.elements['nav-cart'];
  allOk = runCase('negative_missing_id', c, {
    exit: 1,
    verdict: 'fail',
    errors: 1,
    warnings: 0,
    codes: ['CONTRACT_MISSING_ID'],
  }) && allOk;
}

// Negative 2: invalid importance value.
{
  const c = clone(BASE_CONTRACT);
  c.elements['nav-cart'].importance = 'critical';
  allOk = runCase('negative_invalid_importance', c, {
    exit: 1,
    verdict: 'fail',
    errors: 1,
    warnings: 0,
    codes: ['CONTRACT_INVALID_IMPORTANCE'],
  }) && allOk;
}

// Negative 3: expected emit_event has no matching track() call (warning only, exit 0 under --strict).
{
  const c = clone(BASE_CONTRACT);
  c.elements['checkout-submit'].expected_outcome = 'emit_event:cart_item_added';
  allOk = runCase('negative_missing_track_event', c, {
    exit: 0,
    verdict: 'pass_with_warnings',
    errors: 0,
    warnings: 1,
    codes: ['MISSING_EXPECTED_TRACK_EVENT'],
  }) && allOk;
}

// Extra: orphan contract entry produces CONTRACT_ORPHAN_ID warning.
{
  const c = clone(BASE_CONTRACT);
  c.elements['deleted-legacy-action'] = {
    funnel_stage: 'checkout.legacy',
    importance: 'secondary',
    expected_outcome: 'noop',
  };
  allOk = runCase('extra_orphan_id', c, {
    exit: 0,
    verdict: 'pass_with_warnings',
    errors: 0,
    warnings: 1,
    codes: ['CONTRACT_ORPHAN_ID'],
  }) && allOk;
}

// Legacy static/API regression: ensure all original validator checks still fire.
{
  const LEGACY = 'data-' + 'shiplens';
  const legacySource = `<div>
  <button ${LEGACY}-id="old-one">Old</button>
  <button data-loopie-bad="x">Bad</button>
  <button data-loopie-id="">Empty</button>
  <button data-loopie-id={undefined}>Undef</button>
  <button data-loopie-id="user@example.com">PII</button>
  <button data-loopie-id="dup-action">A</button>
  <button data-loopie-id="dup-action">B</button>
  <button data-loopie-id="shared-action">Shared</button>
  <button data-loopie-object-id="Bad Value">Obj</button>
  <div onClick={() => window.loopie?.track()}>NoName</div>
  <div onClick={() => window.loopie?.track('')}>EmptyName</div>
</div>`;
  const otherSource = `<button data-loopie-id="shared-action">Other</button>`;
  allOk = runCase('legacy_static_and_dynamic_checks', null, {
    exit: 1,
    verdict: 'fail',
    errors: 8,
    warnings: 3,
    codes: [
      'LEGACY_PREFIX', 'INVALID_ATTR_NAME', 'EMPTY_VALUE', 'UNDEFINED_VALUE',
      'PII_IN_VALUE', 'TRACK_NO_NAME', 'TRACK_EMPTY_NAME', 'DUP_ID_SAME_FILE',
      'ID_VALUE_FORMAT', 'OBJECT_ID_FORMAT', 'DUP_ID_CROSS_FILE',
    ],
  }, { 'src/App.tsx': legacySource, 'src/Other.tsx': otherSource }) && allOk;
}

console.log(allOk ? 'SELFTEST: ALL PASS' : 'SELFTEST: FAILED');
process.exit(allOk ? 0 : 1);
