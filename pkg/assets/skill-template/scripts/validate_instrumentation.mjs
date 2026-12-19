#!/usr/bin/env node
/**
 * validate_instrumentation.mjs - Loopie instrumentation read-only validator (Route A3)
 *
 * Usage:
 *   node scripts/validate_instrumentation.mjs <targetDir>
 *   node scripts/validate_instrumentation.mjs <targetDir> --json
 *   node scripts/validate_instrumentation.mjs <targetDir> --out report.json
 *   node scripts/validate_instrumentation.mjs <targetDir> --strict
 *   node scripts/validate_instrumentation.mjs <targetDir> --contract contract.json
 *
 * Properties:
 *   - Read-only: never writes into the target directory
 *   - Zero external dependencies: Node.js >= 18
 *   - Checks: attribute syntax / valid names / empty values / duplicate IDs /
 *     legacy prefix / dynamic API calls / PII / optional external contract consistency
 */

import fs from 'node:fs';
import path from 'node:path';

const TOOL = 'loopie-validate-instrumentation';
const TOOL_VERSION = '1.1.0';
const SCHEMA_VERSION = 'loopie-instrumentation-report-v1';

const SCAN_EXTS = new Set(['.tsx', '.jsx', '.vue', '.ts', '.js', '.html', '.htm']);
const SKIP_DIRS = new Set([
  'node_modules', '.git', 'dist', 'build', 'out', 'coverage', '.next', '.nuxt',
  '.output', '.turbo', '.cache', '.vitest', '.loopie-l3-backups', '.loopie-l3-work',
]);
const SKIP_FILE_RE = [/\.min\.(js|css)$/i, /\.d\.ts$/i, /\.map$/i];

const VALID_ATTRS = new Set(['id', 'object-id', 'field', 'menu', 'label', 'ignore']);
const LEGACY_PREFIX = 'data-' + 'shiplens';
const LEGACY_ATTR = LEGACY_PREFIX + '-id';
const LOOPIE_API = ['track', 'setVirtualPath', 'getInteractionId', 'recordCausalEffect', 'refreshSnapshot', 'flush', 'identify', 'reset', 'setConsent', 'submitFeedback'];
const ID_VALUE_RE = /^[a-z0-9][a-z0-9._:-]*$/;
const PII_RE = [/[\w.+-]+@[\w-]+\.[\w.]+/, /(?:\+?\d[\d\s-]{7,}\d)/];
const MAX_ISSUES_PER_FILE = 50;

// Route A3 two-layer contract rules
const VALID_IMPORTANCE = new Set(['primary', 'secondary', 'chrome']);
const CONTRACT_META_KEYS = new Set([
  'schema', 'version', 'tool', 'toolVersion', 'generatedAt', 'updatedAt',
  'description', 'name', 'appId', 'elements', 'items', 'contracts', 'ids', 'records',
]);
const EMIT_EVENT_RE = /^emit_event:([A-Za-z0-9_.:-]+)$/;

// ---------------------------------------------------------------- utilities

function parseArgs(argv) {
  const opts = { targetDir: null, json: false, out: null, strict: false, quiet: false, contract: null, maxExamples: 5 };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === '--json') opts.json = true;
    else if (a === '--json-only') { opts.json = true; opts.quiet = true; }
    else if (a === '--strict') opts.strict = true;
    else if (a === '--quiet') opts.quiet = true;
    else if (a === '--out') opts.out = argv[++i] ?? null;
    else if (a.startsWith('--out=')) opts.out = a.slice(6);
    else if (a === '--contract') {
      opts.contract = argv[++i] ?? null;
      if (!opts.contract) throw new Error('--contract requires a file path');
    }
    else if (a.startsWith('--contract=')) opts.contract = a.slice('--contract='.length);
    else if (a.startsWith('-')) throw new Error(`Unknown option: ${a}`);
    else if (!opts.targetDir) opts.targetDir = a;
    else throw new Error(`Unexpected argument: ${a}`);
  }
  return opts;
}

function* walk(dir) {
  let entries;
  try {
    entries = fs.readdirSync(dir, { withFileTypes: true });
  } catch {
    return;
  }
  for (const e of entries) {
    const full = path.join(dir, e.name);
    if (e.isDirectory()) {
      if (SKIP_DIRS.has(e.name)) continue;
      if (e.name.startsWith('.')) continue;
      yield* walk(full);
    } else if (e.isFile()) {
      yield full;
    }
  }
}

const rel = (root, p) => path.relative(root, p).split(path.sep).join('/');
const lineOf = (text, index) => text.slice(0, index).split('\n').length;

// ---------------------------------------------------------------- scanning

/** Find every data-loopie-* / legacy-prefix attribute occurrence (with value). */
function scanAttributes(text) {
  const hits = [];
  const re = new RegExp(`\\b(data-loopie[A-Za-z0-9_-]*|${LEGACY_PREFIX}[A-Za-z0-9_-]*)\\b`, 'g');
  let m;
  while ((m = re.exec(text))) {
    const name = m[1];
    let value = null;
    let valueKind = 'bare';
    const rest = text.slice(m.index + name.length);
    const vm = /^\s*=\s*("([^"\n]*)"|'([^'\n]*)'|\{([^}\n]*)\}|([^\s>/]+))/.exec(rest);
    if (vm) {
      if (vm[2] !== undefined) { value = vm[2]; valueKind = 'double'; }
      else if (vm[3] !== undefined) { value = vm[3]; valueKind = 'single'; }
      else if (vm[4] !== undefined) { value = vm[4]; valueKind = 'expr'; }
      else if (vm[5] !== undefined) { value = vm[5]; valueKind = 'bareword'; }
    }
    hits.push({
      name,
      value,
      valueKind,
      index: m.index,
      line: lineOf(text, m.index),
      attrSuffix: name.startsWith('data-loopie') ? name.slice('data-loopie'.length).replace(/^-/, '') : null,
      legacy: name.startsWith(LEGACY_PREFIX),
    });
  }
  return hits;
}

function scanDynamicCalls(text) {
  const calls = [];
  for (const api of LOOPIE_API) {
    const re = new RegExp(`(?:window\\.)?loopie\\s*\\??\\.\\s*${api}\\s*\\(`, 'g');
    let m;
    while ((m = re.exec(text))) {
      const tail = text.slice(m.index, m.index + 200);
      calls.push({
        api,
        index: m.index,
        line: lineOf(text, m.index),
        firstArg: (/\(\s*([^,)\n]{0,80})/.exec(tail) || [])[1]?.trim() ?? '',
        optional: text[m.index + 'loopie'.length + 1] === '?' || /\?\s*\.$/.test(text.slice(m.index, m.index + 'loopie'.length + 2)),
      });
    }
  }
  return calls;
}

/** Collect literal track('event_name') names from a source text. */
function scanTrackedEventNames(text) {
  const names = new Set();
  const re = /\btrack\s*\(\s*(['"`])([^'"`\n]+)\1/g;
  let m;
  while ((m = re.exec(text))) names.add(m[2]);
  return names;
}

function scanFiles(root) {
  const files = [];
  for (const full of walk(root)) {
    const ext = path.extname(full);
    if (!SCAN_EXTS.has(ext)) continue;
    if (SKIP_FILE_RE.some((r) => r.test(path.basename(full)))) continue;
    let text;
    try {
      text = fs.readFileSync(full, 'utf8');
    } catch {
      continue;
    }
    files.push({ full, relPath: rel(root, full), ext, text });
  }
  files.sort((a, b) => a.relPath.localeCompare(b.relPath));
  return files;
}

// ---------------------------------------------------------------- contract parsing

/**
 * Load contract entries from JSON. Supported shapes:
 *  1) { "elements": { "<id>": { funnel_stage, importance, expected_outcome } } }
 *  2) { "elements": [ { "id": "<id>", ... } ] }
 *  3) [ { "id" | "test_id" | "data-loopie-id": "<id>", ... } ]
 *  4) { "<id>": { funnel_stage, importance, expected_outcome } }  (plain map)
 */
function loadContractEntries(raw, contractFile) {
  const entries = [];
  const problems = [];

  const idFromRecord = (rec, fallback) => {
    if (!rec || typeof rec !== 'object' || Array.isArray(rec)) return fallback ?? null;
    const candidates = [rec.id, rec.test_id, rec['data-loopie-id'], rec.data_loopie_id, rec.element_id, fallback];
    for (const c of candidates) {
      if (typeof c === 'string' && c.trim() !== '') return c.trim();
    }
    return fallback ?? null;
  };

  const parseArray = (arr, sourceLabel) => {
    for (const item of arr) {
      if (!item || typeof item !== 'object' || Array.isArray(item)) {
        problems.push({ severity: 'error', code: 'CONTRACT_INVALID_ENTRY', message: `Contract ${sourceLabel} contains a non-object entry`, file: contractFile, line: null });
        continue;
      }
      const id = idFromRecord(item, null);
      if (!id) {
        problems.push({ severity: 'error', code: 'CONTRACT_INVALID_ENTRY', message: `Contract ${sourceLabel} contains an entry without an id`, file: contractFile, line: null });
        continue;
      }
      entries.push({ id, record: item, sourceLabel });
    }
  };

  const parseMap = (map, sourceLabel) => {
    for (const [key, val] of Object.entries(map)) {
      if (!val || typeof val !== 'object' || Array.isArray(val)) {
        problems.push({ severity: 'error', code: 'CONTRACT_INVALID_ENTRY', message: `Contract ${sourceLabel} entry "${key}" must be an object with funnel_stage / importance / expected_outcome`, file: contractFile, line: null });
        continue;
      }
      const id = idFromRecord(val, key);
      entries.push({ id, record: val, sourceLabel });
    }
  };

  if (Array.isArray(raw)) {
    parseArray(raw, 'array');
  } else if (raw && typeof raw === 'object') {
    if (Array.isArray(raw.elements)) parseArray(raw.elements, 'elements[]');
    else if (raw.elements && typeof raw.elements === 'object') parseMap(raw.elements, 'elements');
    else if (Array.isArray(raw.items)) parseArray(raw.items, 'items[]');
    else if (raw.items && typeof raw.items === 'object') parseMap(raw.items, 'items');
    else {
      const plain = {};
      let sawMapEntry = false;
      for (const [key, val] of Object.entries(raw)) {
        if (CONTRACT_META_KEYS.has(key) && (val === null || typeof val !== 'object')) continue;
        plain[key] = val;
        sawMapEntry = true;
      }
      if (!sawMapEntry) {
        problems.push({ severity: 'error', code: 'CONTRACT_INVALID_ENTRY', message: 'Contract JSON contains no element entries (expected "elements" map/array or top-level id map)', file: contractFile, line: null });
      } else {
        parseMap(plain, 'top-level map');
      }
    }
  } else {
    problems.push({ severity: 'error', code: 'CONTRACT_INVALID_ENTRY', message: 'Contract JSON root must be an object or array', file: contractFile, line: null });
  }

  return { entries, problems };
}

function validateContract(contractData, contractFile, idIndex, trackedEvents) {
  const problems = [];
  const { entries, problems: parseProblems } = loadContractEntries(contractData, contractFile);
  problems.push(...parseProblems);

  const contractMap = new Map();
  let duplicates = 0;
  for (const e of entries) {
    if (contractMap.has(e.id)) {
      duplicates++;
      problems.push({
        severity: 'warn',
        code: 'CONTRACT_DUP_ID',
        message: `Contract declares id "${e.id}" more than once; the last entry wins`,
        file: contractFile,
        line: null,
      });
    }
    contractMap.set(e.id, e.record);
  }

  let invalidImportance = 0;
  const emitChecks = [];
  for (const [id, rec] of contractMap) {
    const stage = rec.funnel_stage;
    if (typeof stage !== 'string' || stage.trim() === '') {
      problems.push({
        severity: 'error',
        code: 'CONTRACT_EMPTY_FUNNEL_STAGE',
        message: `Contract entry "${id}" must declare a non-empty funnel_stage (for example "checkout.add_to_cart")`,
        file: contractFile,
        line: null,
      });
    }

    const imp = rec.importance;
    if (typeof imp !== 'string' || !VALID_IMPORTANCE.has(imp.trim())) {
      invalidImportance++;
      problems.push({
        severity: 'error',
        code: 'CONTRACT_INVALID_IMPORTANCE',
        message: `Contract entry "${id}" has invalid importance ${JSON.stringify(imp)}; allowed values: primary | secondary | chrome`,
        file: contractFile,
        line: null,
      });
    }

    const outcome = rec.expected_outcome;
    if (typeof outcome !== 'string' || outcome.trim() === '') {
      problems.push({
        severity: 'error',
        code: 'CONTRACT_EMPTY_EXPECTED_OUTCOME',
        message: `Contract entry "${id}" must declare a non-empty expected_outcome (for example "open_modal", "emit_event:cart_item_added")`,
        file: contractFile,
        line: null,
      });
    } else {
      const m = EMIT_EVENT_RE.exec(outcome.trim());
      if (m) emitChecks.push({ id, eventName: m[1] });
    }
  }

  // Every static data-loopie-id in source must have a contract entry.
  let missingIds = 0;
  for (const [id, locs] of idIndex) {
    if (!contractMap.has(id)) {
      missingIds++;
      problems.push({
        severity: 'error',
        code: 'CONTRACT_MISSING_ID',
        message: `Source uses data-loopie-id="${id}" but the external contract has no matching entry`,
        file: locs[0].file,
        line: locs[0].line,
        contractFile,
      });
    }
  }

  // Contract IDs not present in source are orphaned.
  let orphanIds = 0;
  for (const id of contractMap.keys()) {
    if (!idIndex.has(id)) {
      orphanIds++;
      problems.push({
        severity: 'warn',
        code: 'CONTRACT_ORPHAN_ID',
        message: `Contract entry "${id}" is not referenced by any static data-loopie-id in the scanned source`,
        file: contractFile,
        line: null,
      });
    }
  }

  // expected_outcome emit_event:<name> must be paired with a track('<name>') call.
  let missingTrackEvents = 0;
  for (const { id, eventName } of emitChecks) {
    if (!trackedEvents.has(eventName)) {
      missingTrackEvents++;
      problems.push({
        severity: 'warn',
        code: 'MISSING_EXPECTED_TRACK_EVENT',
        message: `Contract entry "${id}" expects emit_event:${eventName}, but no track('${eventName}') call was found in source`,
        file: contractFile,
        line: null,
        contractId: id,
        expectedEvent: eventName,
      });
    }
  }

  return {
    problems,
    summary: {
      path: contractFile,
      entries: contractMap.size,
      parsedEntries: entries.length,
      sourceIds: idIndex.size,
      matchedIds: idIndex.size - missingIds,
      missingIds,
      orphanIds,
      invalidImportance,
      duplicates,
      expectedTrackChecks: emitChecks.length,
      missingTrackEvents,
    },
  };
}

// ---------------------------------------------------------------- analysis

function analyze(root, contractData, contractFile) {
  const files = scanFiles(root);
  const problems = [];
  const byFile = [];
  const counts = { id: 0, 'object-id': 0, field: 0, menu: 0, label: 0, ignore: 0, legacy: 0 };
  const dynamic = { track: 0, setVirtualPath: 0, getInteractionId: 0, recordCausalEffect: 0, other: 0 };
  const idIndex = new Map(); // id value -> [{file,line}]
  const filesWithLoopie = [];
  const trackedEvents = new Set();

  for (const f of files) {
    const attrs = scanAttributes(f.text);
    const calls = scanDynamicCalls(f.text);
    for (const name of scanTrackedEventNames(f.text)) {
      trackedEvents.add(name);
    }
    const fileProblems = [];
    const fileCounts = { id: 0, 'object-id': 0, field: 0, menu: 0, label: 0, ignore: 0, legacy: 0 };

    for (const a of attrs) {
      if (a.legacy) {
        fileCounts.legacy++;
        fileProblems.push({
          severity: 'error',
          code: 'LEGACY_PREFIX',
          message: `Legacy prefix attribute "${a.name}" found; current SDK only recognizes data-loopie-*`,
          line: a.line,
        });
        continue;
      }
      const suffix = a.attrSuffix;
      if (!VALID_ATTRS.has(suffix)) {
        fileProblems.push({
          severity: 'error',
          code: 'INVALID_ATTR_NAME',
          message: `Unknown Loopie attribute "${a.name}"; valid names: ${[...VALID_ATTRS].map((s) => 'data-loopie-' + s).join(', ')}`,
          line: a.line,
        });
        continue;
      }
      fileCounts[suffix] = (fileCounts[suffix] || 0) + 1;

      // Empty values
      if (a.valueKind === 'bare' || (a.value !== null && a.value.trim() === '') || (a.valueKind === 'expr' && /^\s*['"`]\s*['"`]\s*$/.test(a.value))) {
        if (suffix !== 'ignore') {
          fileProblems.push({
            severity: 'error',
            code: 'EMPTY_VALUE',
            message: `"${a.name}" has no valid value${a.valueKind === 'bare' ? ' (attribute has no assignment)' : ''}`,
            line: a.line,
          });
        }
        if (suffix === 'id') fileCounts.id--; // Empty values do not count as valid markers
        continue;
      }
      if (suffix === 'ignore') continue;

      const v = a.value.trim();
      // Expression placeholders / unbound values
      if (a.valueKind === 'expr' && /^\{?\s*(undefined|null)\s*\}?$/.test(v)) {
        fileProblems.push({ severity: 'error', code: 'UNDEFINED_VALUE', message: `"${a.name}" resolves to ${v}; it will be removed at runtime`, line: a.line });
        continue;
      }
      if (/^\{.*\}$/.test(v) && /\.(id|code|key|sku|slug|name)\b/.test(v)) {
        // Dynamic binding is allowed
      } else if (suffix === 'id' && !ID_VALUE_RE.test(v)) {
        fileProblems.push({
          severity: 'warn',
          code: 'ID_VALUE_FORMAT',
          message: `"${a.name}" value "${v}" does not match recommended charset ^[a-z0-9][a-z0-9._:-]*$ (use lowercase hyphenated semantic names)`,
          line: a.line,
        });
      } else if (suffix === 'object-id' && !ID_VALUE_RE.test(v)) {
        fileProblems.push({
          severity: 'warn',
          code: 'OBJECT_ID_FORMAT',
          message: `"${a.name}" value "${v}" does not match recommended charset (use a stable business identifier such as sku / order code)`,
          line: a.line,
        });
      }

      // PII
      if (PII_RE.some((r) => r.test(v)) && !/^\s*\{/.test(v)) {
        fileProblems.push({
          severity: 'error',
          code: 'PII_IN_VALUE',
          message: `"${a.name}" value appears to contain personal data (email/phone); the SDK drops such values`,
          line: a.line,
        });
      }

      // Duplicate IDs
      if (suffix === 'id') {
        if (/^\{/.test(v)) {
          fileProblems.push({
            severity: 'warn',
            code: 'DYNAMIC_ID_EXPR',
            message: `"${a.name}" uses a dynamic expression; static uniqueness cannot be verified, confirm the value is stable and not a business object ID`,
            line: a.line,
          });
        } else {
          if (!idIndex.has(v)) idIndex.set(v, []);
          idIndex.get(v).push({ file: f.relPath, line: a.line });
        }
      }
    }

    for (const c of calls) {
      if (c.api in dynamic) dynamic[c.api]++;
      else dynamic.other++;
      if (c.api === 'track') {
        const arg = (c.firstArg || '').trim();
        if (arg === '') {
          fileProblems.push({ severity: 'error', code: 'TRACK_NO_NAME', message: 'track() is missing an event name', line: c.line });
        } else if (/^(['"`])\s*\1$/.test(arg)) {
          fileProblems.push({ severity: 'error', code: 'TRACK_EMPTY_NAME', message: 'track() event name is an empty string', line: c.line });
        }
      }
    }

    for (const k of Object.keys(fileCounts)) {
      counts[k] += fileCounts[k];
      if (!VALID_ATTRS.has(k) && k !== 'legacy') counts[k] = counts[k] || 0;
    }

    const hasLoopie = attrs.length > 0 || calls.length > 0;
    if (hasLoopie) filesWithLoopie.push(f.relPath);

    if (fileProblems.length > 0) {
      problems.push(...fileProblems.slice(0, MAX_ISSUES_PER_FILE).map((p) => ({ ...p, file: f.relPath })));
    }

    byFile.push({
      file: f.relPath,
      bytes: Buffer.byteLength(f.text, 'utf8'),
      counts: fileCounts,
      dynamicCalls: calls.length,
      problems: fileProblems.length,
    });
  }

  // Cross-file duplicate IDs (component reuse is common; downgrade to warn)
  for (const [id, locs] of idIndex) {
    if (locs.length <= 1) continue;
    const distinctFiles = new Set(locs.map((l) => l.file));
    problems.push({
      severity: distinctFiles.size > 1 ? 'warn' : 'error',
      code: distinctFiles.size > 1 ? 'DUP_ID_CROSS_FILE' : 'DUP_ID_SAME_FILE',
      message: `data-loopie-id="${id}" appears ${locs.length} times` +
        (distinctFiles.size > 1 ? ` (across ${distinctFiles.size} files)` : ' (duplicated in the same file, causing ambiguous contract anchor matching)'),
      file: locs[0].file,
      line: locs[0].line,
      occurrences: locs,
    });
  }

  let contractSummary = null;
  if (contractData !== undefined) {
    const result = validateContract(contractData, contractFile, idIndex, trackedEvents);
    problems.push(...result.problems);
    contractSummary = result.summary;
  }

  const errors = problems.filter((p) => p.severity === 'error').length;
  const warnings = problems.filter((p) => p.severity === 'warn').length;

  return {
    schema: SCHEMA_VERSION,
    tool: TOOL,
    toolVersion: TOOL_VERSION,
    targetDir: path.resolve(root),
    scannedAt: new Date().toISOString(),
    summary: {
      filesScanned: files.length,
      filesWithLoopie: filesWithLoopie.length,
      totalMarkerAttributes: counts.id + counts['object-id'] + counts.field + counts.menu + counts.label + counts.ignore,
      attributeCounts: {
        'data-loopie-id': counts.id,
        'data-loopie-object-id': counts['object-id'],
        'data-loopie-field': counts.field,
        'data-loopie-menu': counts.menu,
        'data-loopie-label': counts.label,
        'data-loopie-ignore': counts.ignore,
      },
      legacyPrefixHits: counts.legacy,
      dynamicCalls: {
        track: dynamic.track,
        setVirtualPath: dynamic.setVirtualPath,
        getInteractionId: dynamic.getInteractionId,
        recordCausalEffect: dynamic.recordCausalEffect,
        other: dynamic.other,
        total: dynamic.track + dynamic.setVirtualPath + dynamic.getInteractionId + dynamic.recordCausalEffect + dynamic.other,
      },
      uniqueLoopieIds: idIndex.size,
      contract: contractSummary,
      errors,
      warnings,
      verdict: errors > 0 ? 'fail' : warnings > 0 ? 'pass_with_warnings' : 'pass',
    },
    problems,
    files: byFile,
    suggestions: buildSuggestions(counts, dynamic, errors, warnings, files.length, filesWithLoopie.length, contractSummary),
  };
}

function buildSuggestions(counts, dynamic, errors, warnings, files, withLoopie, contract) {
  const s = [];
  if (counts.legacy > 0) s.push('Replace legacy-prefix attributes with data-loopie-id and rerun the validator.');
  if (errors > 0) s.push(`${errors} error-level issue(s) exist and must be fixed (empty values / invalid names / PII / legacy prefix / contract errors) before release.`);
  if (counts.id === 0 && dynamic.track === 0 && files > 0) {
    s.push('No Loopie instrumentation detected. If this is a key page, add data-loopie-id per the trigger conditions; if not, keeping zero changes is correct.');
  }
  if (counts['object-id'] === 0 && dynamic.track === 0 && withLoopie > 0) {
    s.push('Static markers exist without data-loopie-object-id: if there are repeated list/card elements, add object-id to distinguish which row was acted on.');
  }
  if (counts['object-id'] > 0 && dynamic.track === 0) {
    s.push('data-loopie-object-id is used but there are no track() calls: confirm whether non-DOM outcomes (modal opened, submit succeeded) were missed.');
  }
  if (counts.field === 0) s.push('No data-loopie-field detected: for forms, add it once on the field-group container to cover inner controls.');
  if (counts.menu === 0 && counts.label === 0) s.push('No menu markers detected: for context/dropdown menus add data-loopie-menu (container) and data-loopie-label (menu item).');
  if (counts.ignore === 0) s.push('No data-loopie-ignore detected: mask payment password / OTP keypads or purely decorative animated areas.');
  if (contract) {
    if (contract.missingIds > 0) s.push(`Contract is missing ${contract.missingIds} source data-loopie-id entr${contract.missingIds === 1 ? 'y' : 'ies'}; add funnel_stage, importance, and expected_outcome for each.`);
    if (contract.orphanIds > 0) s.push(`Contract has ${contract.orphanIds} orphan ID(s) not present in source; remove stale entries or restore the markers.`);
    if (contract.invalidImportance > 0) s.push(`Contract has ${contract.invalidImportance} entry/entries with invalid importance; use primary | secondary | chrome.`);
    if (contract.missingTrackEvents > 0) s.push(`Contract expects ${contract.missingTrackEvents} emit_event:<name> outcome(s) with no matching track('<name>') call in source; pair critical conversion actions with track().`);
  }
  if (warnings > 0) s.push(`${warnings} warning-level hint(s) found; review each (usually value format, cross-file ID reuse, orphan contract IDs, or missing expected track events).`);
  return s;
}

// ---------------------------------------------------------------- reporting

function renderHuman(report, maxExamples) {
  const L = [];
  const sum = report.summary;
  L.push('');
  L.push(`Loopie Instrumentation Validation  ${report.targetDir}`);
  L.push('-'.repeat(72));
  L.push(`Files scanned        ${sum.filesScanned} (${sum.filesWithLoopie} contain Loopie instrumentation)`);
  L.push(`Static markers       ${sum.totalMarkerAttributes}`);
  for (const [k, v] of Object.entries(sum.attributeCounts)) {
    if (k === 'data-loopie-id') continue;
    L.push(`  ${k.padEnd(26)} ${v}`);
  }
  L.push(`  ${'data-loopie-id'.padEnd(26)} ${sum.attributeCounts['data-loopie-id']}  (unique values ${sum.uniqueLoopieIds})`);
  L.push(`Dynamic calls        ${sum.dynamicCalls.total}  (track ${sum.dynamicCalls.track} / setVirtualPath ${sum.dynamicCalls.setVirtualPath} / getInteractionId ${sum.dynamicCalls.getInteractionId} / recordCausalEffect ${sum.dynamicCalls.recordCausalEffect})`);
  if (sum.legacyPrefixHits) L.push(`Legacy prefix hits   ${sum.legacyPrefixHits}  <- must replace`);
  if (sum.contract) {
    const c = sum.contract;
    L.push(`Contract             ${c.path}`);
    L.push(`  entries ${c.entries} / source IDs ${c.sourceIds} / matched ${c.matchedIds} / missing ${c.missingIds} / orphan ${c.orphanIds}`);
    L.push(`  importance invalid ${c.invalidImportance} / emit_event checks ${c.expectedTrackChecks} / missing track ${c.missingTrackEvents}`);
  }
  L.push(`Verdict              ${sum.verdict.toUpperCase()}   (errors ${sum.errors} / warnings ${sum.warnings})`);
  if (report.problems.length) {
    L.push('');
    L.push('Problems');
    for (const p of report.problems.slice(0, maxExamples * 6)) {
      L.push(`  [${p.severity === 'error' ? 'ERR ' : 'WARN'}] ${p.file}:${p.line ?? '-'}  ${p.code}  ${p.message}`);
    }
    if (report.problems.length > maxExamples * 6) L.push(`  ... ${report.problems.length - maxExamples * 6} more in JSON`);
  }
  if (report.suggestions.length) {
    L.push('');
    L.push('Suggestions');
    for (const s of report.suggestions) L.push(`  - ${s}`);
  }
  L.push('');
  return L.join('\n');
}

// ---------------------------------------------------------------- main

const USAGE = 'Usage: node validate_instrumentation.mjs <targetDir> [--json] [--out file] [--strict] [--contract contract.json]';

function main() {
  let opts;
  try {
    opts = parseArgs(process.argv.slice(2));
  } catch (e) {
    console.error(String(e.message));
    console.error(USAGE);
    process.exit(2);
  }
  if (!opts.targetDir) {
    console.error(USAGE);
    process.exit(2);
  }
  const target = path.resolve(opts.targetDir);
  if (!fs.existsSync(target) || !fs.statSync(target).isDirectory()) {
    console.error(`Target directory does not exist or is not a directory: ${target}`);
    process.exit(2);
  }

  let contractData;
  let contractFile = null;
  if (opts.contract) {
    contractFile = path.resolve(opts.contract);
    if (!fs.existsSync(contractFile) || !fs.statSync(contractFile).isFile()) {
      console.error(`Contract file does not exist: ${contractFile}`);
      process.exit(2);
    }
    try {
      contractData = JSON.parse(fs.readFileSync(contractFile, 'utf8'));
    } catch (e) {
      console.error(`Failed to parse contract JSON: ${String(e.message)}`);
      process.exit(2);
    }
  }

  const report = analyze(target, contractData, contractFile);

  if (opts.out) {
    fs.mkdirSync(path.dirname(path.resolve(opts.out)), { recursive: true });
    fs.writeFileSync(path.resolve(opts.out), JSON.stringify(report, null, 2), 'utf8');
  }

  if (opts.json) {
    process.stdout.write(JSON.stringify(report, null, 2) + '\n');
  } else {
    process.stdout.write(renderHuman(report, opts.maxExamples) + '\n');
    process.stdout.write('```json\n' + JSON.stringify(report, null, 2) + '\n```\n');
  }

  if (opts.strict && report.summary.errors > 0) process.exit(1);
  process.exit(0);
}

main();
