import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const cache = new Map();

function freeze(value) {
  if (value && typeof value === 'object') {
    Object.values(value).forEach(freeze);
    Object.freeze(value);
  }
  return value;
}

export function resolveDictPath(dictPath) {
  const candidate = dictPath || process.env.LOOPIE_DICT_PATH;
  if (candidate) return resolve(candidate);
  return fileURLToPath(new URL('../semantic_dict.v1.json', import.meta.url));
}

export function loadSemanticDict(dictPath) {
  const resolved = resolveDictPath(dictPath);
  if (cache.has(resolved)) return cache.get(resolved);
  const raw = JSON.parse(readFileSync(resolved, 'utf8'));
  const dict = freeze(raw);
  const shortIdPattern = new RegExp(`^${dict.short_id.prefix}[a-f0-9]{${dict.short_id.hex_length}}$`);
  const bound = Object.freeze({
    path: resolved,
    dictionary: dict,
    dict_version: dict.dict_version,
    short_id: dict.short_id,
    actions: dict.actions,
    routes: dict.routes,
    locators: dict.locators,
    shortIdPattern,
    createShortId: (identity, salt = null) => createShortId(identity, salt, dict),
  });
  cache.set(resolved, bound);
  return bound;
}

export function createShortId(identity, salt = null, dict = null) {
  const active = dict ?? loadSemanticDict();
  const dictVersion = active.dict_version;
  const shortIdSpec = active.short_id;
  const hash = createHash('sha256')
    .update(JSON.stringify([dictVersion, identity, salt]))
    .digest('hex');
  return shortIdSpec.prefix + hash.slice(0, shortIdSpec.hex_length);
}
