import { mkdirSync, readdirSync, renameSync, writeFileSync } from 'node:fs';
import { dirname, isAbsolute, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { randomUUID } from 'node:crypto';
import { loadSemanticDict } from './dict.mjs';
import { makePlan, sourceExtension, transformPlanned } from './plan.mjs';

const pluginName = 'LoopieL2Webpack';
const defaultLoaderPath = fileURLToPath(new URL('./webpack-loader.cjs', import.meta.url));
const SKIP_DIRS = new Set(['node_modules', 'dist', 'build', 'out']);

const pathFrom = (root, file) => relative(root, file).replaceAll('\\', '/');
const inside = (root, file) => {
  const rel = pathFrom(root, file);
  return rel === '' || (!isAbsolute(rel) && rel !== '..' && !rel.startsWith('../'));
};
const sourceFile = name => sourceExtension.test(name) && !/\.d\.[cm]?ts$/i.test(name);

export function isScannable(root, file) {
  if (!file || !inside(root, file) || !sourceFile(file)) return false;
  const rel = pathFrom(root, file);
  if (!rel) return false;
  const segments = rel.split('/');
  for (let i = 0; i < segments.length; i++) {
    const seg = segments[i];
    if (!seg) continue;
    if (seg.startsWith('.') || SKIP_DIRS.has(seg)) return false;
  }
  return true;
}

function inventory(root, directories) {
  const files = new Set();
  function walk(dir) {
    directories.add(dir);
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      if (entry.name.startsWith('.') || SKIP_DIRS.has(entry.name)) continue;
      const full = resolve(dir, entry.name);
      if (entry.isDirectory()) walk(full);
      if (entry.isFile() && isScannable(root, full)) files.add(full);
    }
  }
  walk(root);
  return [...files].sort();
}

export function summarizeCompilation(plan, modulesByFile, candidates, options = {}) {
  const dict = options.dict ?? (typeof options === 'string' ? { dict_version: options, short_id: { attribute: plan.dom_attribute ?? 'data-loopie-id' } } : loadSemanticDict(options.dictPath));
  const strictLinkIntent = options.strictLinkIntent !== false;
  const dictVersion = plan.dict_version ?? dict.dict_version;
  const domAttribute = plan.dom_attribute ?? dict.short_id.attribute;

  const scanned = new Set(candidates);
  const files = {
    participating: [...modulesByFile.keys()].sort(),
    unreferenced_file: candidates.filter(file => !modulesByFile.has(file)).sort(),
    display_only: [],
    other_source: [],
    processed: [],
    silent_skip: [],
    gated: [],
    link_intent_unresolved: [],
  };
  const positions = [];
  const static_evidence = [];
  for (const file of files.participating) {
    const source = plan.files[file];
    const receipts = modulesByFile.get(file);
    if (!source && scanned.has(file) && receipts.every(Boolean)) {
      files.other_source.push(file);
      continue;
    }
    if (source) static_evidence.push(...source.evidence);
    if (source && !source.expected && !source.error && receipts.every(Boolean)) {
      if (source.link_intent) {
        files.link_intent_unresolved.push(file);
        if (strictLinkIntent) {
          files.silent_skip.push(file);
        } else {
          files.gated.push(file);
        }
        continue;
      }
      files.display_only.push(file);
      continue;
    }
    if (!source || source.error || receipts.some(receipt => !receipt ||
      (source.edits.length > 0 && !receipt.changed) || source.ids.length !== receipt.injected)) {
      files.silent_skip.push(file);
      continue;
    }
    files.processed.push(file);
    // A planned wrapper is available only if every file on its path entered this compilation.
    for (const id of [...source.ids, ...source.approximate]) {
      const row = plan.idMap[id];
      if (modulesByFile.has(row.render.file)) positions.push(row);
    }
  }

  const participating = files.participating.length;
  const partitioned = files.processed.length + files.silent_skip.length +
    files.display_only.length + files.other_source.length + files.gated.length;
  if (participating !== partitioned) {
    throw new Error(`L2 ledger partition broken: participating=${participating} buckets=${partitioned}`);
  }

  const exact = positions.filter(row => row.counted_in_exact === true);
  const approx = positions.filter(row => row.counted_in_exact === false);
  const onContainer = positions.filter(row => row.host_kind === 'container');
  if (exact.length + approx.length !== positions.length) {
    throw new Error('L2 precision partition violated');
  }
  if (positions.some(row => row.approximate && row.counted_in_exact)) {
    throw new Error('L2 approximate row counted as exact');
  }
  if (onContainer.length > 0) {
    throw new Error(`L2 marker attached to container: ${onContainer.length}`);
  }

  return {
    dict_version: dictVersion,
    dom_attribute: domAttribute,
    conservation: {
      participating,
      expected: files.processed.length + files.silent_skip.length,
      processed: files.processed.length,
      silent_skip: files.silent_skip.length,
      display_only: files.display_only.length,
      unreferenced_file: files.unreferenced_file.length,
      other_source: files.other_source.length,
      gated: files.gated.length,
    },
    files,
    exact_positions: exact.length,
    approximate_positions: approx.length,
    attached_on_container: onContainer.length,
    precision_histogram: {
      exact: exact.length,
      approximate: approx.length,
    },
    manual_nodes: files.processed.reduce((sum, file) => sum + plan.files[file].manual, 0),
    id_collisions: plan.collisions,
    positions,
    static_evidence,
    runtime_queue: static_evidence.filter(item => item.runtime_verification),
    bubble_containers: static_evidence.filter(item => item.bubble_container),
  };
}

export class LoopieL2WebpackPlugin {
  constructor({
    typescript,
    namespace,
    manifestPath,
    root,
    dictPath,
    loaderPath,
    strictLinkIntent = true,
    enabled = true,
  } = {}) {
    Object.assign(this, {
      typescript,
      namespace,
      manifestPath,
      root,
      dictPath,
      loaderPath,
      strictLinkIntent,
      enabled,
    });
  }

  apply(compiler) {
    // Zero-load, zero-rewrite, zero-side-effect when disabled.
    if (!this.enabled) return;

    const dict = loadSemanticDict(this.dictPath);
    const { dict_version } = dict;
    const { typescript: ts, namespace } = this;
    const root = resolve(this.root ?? compiler.context);
    const manifestPath = this.manifestPath && resolve(this.manifestPath);
    const outputPath = compiler.options?.output?.path;
    if (!ts || !namespace || !manifestPath || (outputPath && inside(outputPath, manifestPath))) {
      throw new Error('Loopie L2 requires TypeScript, a stable app namespace and a manifest outside Webpack output');
    }
    const loader = this.loaderPath ? resolve(this.loaderPath) : defaultLoaderPath;
    compiler.options.module.rules.push({
      test: sourceExtension,
      include: file => isScannable(root, file),
      enforce: 'pre',
      use: [loader],
    });
    const writeManifest = report => {
      mkdirSync(dirname(manifestPath), { recursive: true });
      const temp = `${manifestPath}.${randomUUID()}.tmp`;
      writeFileSync(temp, JSON.stringify(report, null, 2) + '\n');
      renameSync(temp, manifestPath);
    };
    const reports = new WeakMap();
    function discover(compilation) {
      const directories = new Set();
      const candidates = inventory(root, directories);
      for (const dir of directories) compilation.contextDependencies.add(dir);
      return candidates;
    }
    compiler.hooks.beforeCompile.tap(pluginName, () => writeManifest({ dict_version, status: 'building' }));
    compiler.hooks.failed.tap(pluginName, error => writeManifest({ dict_version, status: 'failed', error: error.message }));
    compiler.hooks.thisCompilation.tap(pluginName, compilation => {
      const candidates = discover(compilation).map(file => pathFrom(root, file));
      const plan = makePlan(ts, root, candidates, namespace, { dict });
      compiler.webpack.NormalModule.getCompilationHooks(compilation).loader.tap(pluginName, (context, module) => {
        const file = pathFrom(root, module.nameForCondition() ?? module.resource ?? root);
        context.loopieL2 = { plan: plan.files[file], transform: transformPlanned, buildInfo: module.buildInfo };
      });
      compilation.hooks.finishModules.tap(pluginName, modules => {
        const graph = new Map();
        for (const module of modules) {
          const resource = module.nameForCondition?.();
          if (!resource || !isScannable(root, resource)) continue;
          const file = pathFrom(root, resource);
          if (!graph.has(file)) graph.set(file, []);
          graph.get(file).push(module.buildInfo?.loopieL2);
        }
        const report = summarizeCompilation(plan, graph, candidates, {
          dict,
          strictLinkIntent: this.strictLinkIntent,
        });
        reports.set(compilation, report);
        if (report.conservation.silent_skip > 0) {
          compilation.errors.push(new Error(`Loopie L2 missing transformation receipts: ${report.files.silent_skip.join(', ')}`));
        }
      });
    });
    compiler.hooks.done.tap(pluginName, stats => {
      writeManifest({ ...reports.get(stats.compilation), dict_version, status: stats.hasErrors() ? 'failed' : 'ok' });
    });
  }
}
