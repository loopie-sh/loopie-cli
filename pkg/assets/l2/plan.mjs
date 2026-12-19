import { createHash } from 'node:crypto';
import { resolve } from 'node:path';

import { loadSemanticDict } from './dict.mjs';
import { inspectEvidence } from './static-evidence.mjs';

export const attribute = 'data-loopie-id';
const carrier = '__loopieL2';
export const sourceExtension = /\.(?:[cm]?[jt]s|[jt]sx)$/i;
const intrinsic = new Set(['button', 'input', 'select', 'textarea', 'summary', 'option']);
const handler = /^on(?:Click|DoubleClick|Change|Input|KeyDown|KeyUp|PointerDown|MouseDown|TouchStart)$/;
const CONTAINER_TAGS = new Set([
  'nav', 'ul', 'ol', 'li', 'table', 'tbody', 'thead', 'tr', 'td',
  'div', 'section', 'article', 'main', 'header', 'footer', 'aside', 'form', 'fieldset', 'dialog',
]);
const LINK_INTENT = /^(?:href|to|asChild|as|itemAs|component|renderLink|renderPage|pageHref|onSelect)$/;
const LINK_COMPONENT_NAME = /^(?:Link|NavLink|Pagination|PaginationLink|PageLink)$/;
const radixControls = {
  accordion: ['Trigger'],
  'alert-dialog': ['Trigger', 'Action', 'Cancel'],
  checkbox: ['Root'],
  'context-menu': ['Item', 'CheckboxItem', 'RadioItem', 'SubTrigger'],
  dialog: ['Trigger', 'Close'],
  'dropdown-menu': ['Trigger', 'Item', 'CheckboxItem', 'RadioItem', 'SubTrigger'],
  'navigation-menu': ['Trigger', 'Link'],
  popover: ['Trigger', 'Close'],
  'radio-group': ['Item'],
  select: ['Trigger', 'Item'],
  slider: ['Thumb'],
  switch: ['Root'],
  tabs: ['Trigger'],
  toggle: ['Root'],
};

export function digest(source) {
  return createHash('sha256').update(source).digest('hex');
}

export function makePlan(ts, root, filenames, namespace, options = {}) {
  if (!namespace) throw new Error('A stable application namespace is required for L2 IDs');
  const dict = options.dict ?? loadSemanticDict(options.dictPath);
  const { dict_version, short_id, createShortId } = dict;
  const domAttribute = short_id.attribute;
  const manualAttributes = [domAttribute, ...short_id.legacy_attributes];

  const modules = new Set(filenames.map(file => resolve(root, file)));
  const configPath = ts.findConfigFile(root, ts.sys.fileExists);
  const config = configPath ? ts.readConfigFile(configPath, ts.sys.readFile) : { config: {} };
  if (config.error) throw new Error(ts.flattenDiagnosticMessageText(config.error.messageText, '\n'));
  const { options: compilerOptions } = ts.parseJsonConfigFileContent(config.config, ts.sys, root);
  Object.assign(compilerOptions, { allowJs: true, jsx: ts.JsxEmit.Preserve, noLib: true, types: [], noEmit: true });
  const host = ts.createCompilerHost(compilerOptions);
  const resolution = ts.createModuleResolutionCache(root, host.getCanonicalFileName, compilerOptions);
  host.resolveModuleNames = (names, from) => names.map(name => {
    if (!name.startsWith('.') && !Object.keys(compilerOptions.paths ?? {}).some(alias =>
      alias.includes('*') ? name.startsWith(alias.split('*')[0]) : name === alias)) return undefined;
    const result = ts.resolveModuleName(name, from, compilerOptions, host, resolution).resolvedModule;
    return result && modules.has(resolve(result.resolvedFileName)) ? result : undefined;
  });
  const program = ts.createProgram([...modules], compilerOptions, host);
  const checker = program.getTypeChecker();
  const inventory = [];
  const files = {};
  const idMap = {};
  const components = new Map();
  const sources = new Map();
  const landingMemo = new Map();
  const evidence = new Map();
  const collisions = [];
  const allocations = [];
  const reserved = new Set();

  function unwrap(node) {
    while (node && (ts.isParenthesizedExpression(node) || ts.isAsExpression(node) ||
      ts.isNonNullExpression(node) || ts.isSatisfiesExpression(node))) node = node.expression;
    return node;
  }

  function component(node, seen = new Set()) {
    node = unwrap(node);
    while (node && ts.isCallExpression(node) && /^(?:React\.)?(?:memo|forwardRef)$/.test(node.expression.getText())) {
      node = unwrap(node.arguments[0]);
    }
    if (node && ts.isIdentifier(node)) {
      const decl = checker.getSymbolAtLocation(node)?.valueDeclaration;
      if (!decl || seen.has(decl)) return;
      return component(ts.isVariableDeclaration(decl) ? decl.initializer : decl, new Set([...seen, decl]));
    }
    return node && (ts.isArrowFunction(node) || ts.isFunctionExpression(node) ||
      ts.isFunctionDeclaration(node)) && node.body ? node : undefined;
  }

  function inspect(source) {
    const openings = [];
    let fragments = 0;
    function visit(node) {
      if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) openings.push(node);
      if (ts.isJsxFragment(node)) fragments++;
      const declaration = ts.isVariableDeclaration(node) || ts.isExportAssignment(node);
      const name = node.name && ts.isIdentifier(node.name) ? node.name.text : '';
      if (ts.isExportAssignment(node) || /^_*[A-Z]/.test(name) ||
        (ts.isFunctionDeclaration(node) && node.modifiers?.some(modifier => modifier.kind === ts.SyntaxKind.DefaultKeyword))) {
        const callable = component(declaration ? (node.initializer ?? node.expression) : node);
        if (callable) components.set(callable, null);
      }
      ts.forEachChild(node, visit);
    }
    visit(source);
    return { openings, fragments };
  }

  function hasManual(opening) {
    return opening.attributes.properties.some(prop => ts.isJsxAttribute(prop) &&
      manualAttributes.includes(prop.name.getText()));
  }

  for (const file of filenames) {
    const source = program.getSourceFile(resolve(root, file));
    if (!source) throw new Error(`Missing scan input: ${file}`);
    const { openings, fragments } = inspect(source);
    const diagnostics = program.getSyntacticDiagnostics(source);
    const uncertainJsx = diagnostics.length && (/\.[jt]sx$/i.test(file) || /<\/?[a-zA-Z]|<>/.test(source.text));
    if (!openings.length && !fragments && !uncertainJsx) continue;
    const error = diagnostics.map(item => ts.flattenDiagnosticMessageText(item.messageText, ' ')).join(' | ');
    const row = { file, jsxNodes: openings.length + fragments };
    if (error) Object.assign(row, { reason: 'syntax_error', error });
    inventory.push(row);
    const link_intent = openings.some(o =>
      o.attributes.properties.some(p => ts.isJsxAttribute(p) && LINK_INTENT.test(p.name.getText())) ||
      LINK_COMPONENT_NAME.test(o.tagName.getText()));
    const plan = {
      hash: digest(source.text.replace(/^\uFEFF/, '')),
      edits: [],
      ids: [],
      approximate: [],
      approximateCount: 0,
      reason: row.reason,
      error,
      evidence: [],
      manual: 0,
      link_intent,
      expected: false,
    };
    files[file] = plan;
    sources.set(source, { file, row, openings, plan });
    for (const opening of openings) {
      const item = inspectEvidence(ts, opening, checker, file);
      plan.evidence.push(item);
      evidence.set(opening, item);
      if (hasManual(opening)) plan.manual++;
      for (const prop of opening.attributes.properties) {
        if (ts.isJsxAttribute(prop) && manualAttributes.includes(prop.name.getText())) {
          const literal = prop.initializer?.expression ?? prop.initializer;
          if (literal && ts.isStringLiteral(literal)) reserved.add(literal.text);
        }
      }
    }
  }

  function external(declaration, member) {
    let current = declaration;
    while (current && !ts.isImportDeclaration(current)) current = current.parent;
    const module = current?.moduleSpecifier.text;
    const name = member ?? declaration?.propertyName?.text ?? declaration?.name?.text;
    if (module === 'next/link' && !member) return { external: true };
    const radix = module?.match(/^@radix-ui\/react-(.+)$/)?.[1];
    if ((radix === 'slot' && name === 'Slot') || radixControls[radix]?.includes(name)) {
      return { external: true, slot: true, requiresChild: radix === 'slot' };
    }
    if (radix && ['Root', 'Header', 'Track'].includes(name)) return { container: true };
  }

  function isClickableJsxChild(child) {
    const el = ts.isJsxElement(child) ? child.openingElement : ts.isJsxSelfClosingElement(child) ? child : null;
    if (!el) return false;
    const tag = el.tagName.getText();
    if (intrinsic.has(tag) || tag === 'a' || tag === 'area') return true;
    return el.attributes.properties.some(p => ts.isJsxAttribute(p) &&
      (handler.test(p.name.getText()) || p.name.getText() === 'href'));
  }

  function resolveAnchor(opening, { requireContainer = false } = {}) {
    let depth = 0;
    const selfNode = ts.isJsxOpeningElement(opening) ? opening.parent : opening;
    let ordinal = 0;
    if (selfNode.parent && ts.isJsxElement(selfNode.parent)) {
      const siblingElements = selfNode.parent.children.filter(c => ts.isJsxElement(c) || ts.isJsxSelfClosingElement(c));
      const idx = siblingElements.indexOf(selfNode);
      if (idx >= 0) ordinal = idx;
    }
    for (let node = selfNode.parent; node; node = node.parent) {
      if (!ts.isJsxElement(node)) continue;
      const el = node.openingElement;
      const tag = el.tagName.getText();
      // Do not break on PascalCase wrapper components; continue walking to the nearest HTML host.
      if (!/^[a-z][\w-]*$/.test(tag)) continue;
      depth++;
      // Pure container guard: skip ancestors containing >= 2 direct clickable children.
      const kids = node.children.filter(isClickableJsxChild);
      if (kids.length >= 2) continue;
      const idAttr = el.attributes.properties.find(p => ts.isJsxAttribute(p) &&
        p.name.getText() === 'id' && /^[A-Za-z][\w-]*$/.test(p.initializer?.text ?? ''));
      if (idAttr) {
        return {
          selector: `#${idAttr.initializer.text}`,
          depth,
          ordinal,
          sibling_count: kids.length,
          kind: requireContainer ? 'anchor_container' : 'anchor_id',
          ancestor: el,
        };
      }
      if (requireContainer && CONTAINER_TAGS.has(tag)) {
        const classAttr = el.attributes.properties.find(p => ts.isJsxAttribute(p) &&
          p.name.getText() === 'className' && ts.isStringLiteral(p.initializer));
        const firstClass = classAttr?.initializer?.text?.trim()?.split(/\s+/)?.[0];
        const selector = firstClass && /^[A-Za-z_-][\w-]*$/.test(firstClass) ? `${tag}.${firstClass}` : tag;
        return {
          selector,
          depth,
          ordinal,
          sibling_count: kids.length,
          kind: 'anchor_container',
          ancestor: el,
        };
      }
    }
    return null;
  }

  function lookup(tag, visiting) {
    tag = unwrap(tag);
    if (ts.isStringLiteral(tag)) return intrinsic.has(tag.text) ? { external: true } : undefined;
    if (ts.isConditionalExpression(tag)) {
      return; // The runtime tag can select different render positions.
    }
    if (!ts.isIdentifier(tag) && !ts.isPropertyAccessExpression(tag)) return;
    let symbol = checker.getSymbolAtLocation(tag);
    if (ts.isPropertyAccessExpression(tag)) {
      const receiver = checker.getSymbolAtLocation(tag.expression);
      const result = external(receiver?.declarations?.[0], tag.name.text);
      if (result) return result;
      symbol ??= checker.getSymbolAtLocation(tag.name);
    }
    if (symbol?.flags & ts.SymbolFlags.Alias) {
      const result = external(symbol.declarations?.[0]);
      if (result) return result;
      symbol = checker.getAliasedSymbol(symbol);
    }
    const decl = symbol?.valueDeclaration ?? symbol?.declarations?.[0];
    if (!decl || visiting.has(decl)) return;
    // Polymorphic prop destructuring default: { itemAs: Item = 'a' } or passthrough prop { itemAs: Item }
    if (ts.isBindingElement(decl)) {
      if (decl.initializer) {
        const init = unwrap(decl.initializer);
        if (ts.isStringLiteral(init) && /^[a-z][\w-]*$/.test(init.text)) {
          return { polymorphic: init.text };
        }
      }
      return { passthroughProp: true };
    }
    if (ts.isVariableDeclaration(decl) && decl.initializer) {
      const init = unwrap(decl.initializer);
      if (ts.isBinaryExpression(init) &&
        (init.operatorToken.kind === ts.SyntaxKind.QuestionQuestionToken ||
         init.operatorToken.kind === ts.SyntaxKind.BarBarToken)) {
        const rhs = unwrap(init.right);
        if (ts.isStringLiteral(rhs) && /^[a-z][\w-]*$/.test(rhs.text)) {
          return { polymorphic: rhs.text };
        }
      }
    }
    const next = new Set([...visiting, decl]);
    const callable = component(ts.isVariableDeclaration(decl) ? decl.initializer :
      ts.isExportAssignment(decl) ? decl.expression : decl);
    if (callable && components.has(callable) && componentLanding(callable, visiting)?.length) return { fn: callable };
    if (ts.isVariableDeclaration(decl) && decl.initializer && (decl.parent.flags & ts.NodeFlags.Const)) {
      return lookup(decl.initializer, next);
    }
  }

  function stripInternalAnchor(anchor) {
    if (!anchor) return null;
    const { ancestor: _ancestor, ...clean } = anchor;
    return clean;
  }

  function landing(opening, visiting) {
    if (hasManual(opening)) return;
    const tag = opening.tagName.getText();
    const props = opening.attributes.properties;
    const named = new Map(props.filter(ts.isJsxAttribute).map(prop => [prop.name.getText(), prop.initializer]));
    if (!/^[a-z][\w-]*$/.test(tag)) {
      const target = lookup(opening.tagName, visiting);
      if (!target || target.container) return;
      if (target.polymorphic) {
        // Polymorphic default tags (e.g. itemAs: Item = 'a') can be overridden by callers,
        // so they are always downgraded to approximate and excluded from exact_positions.
        const hinted = (['a', 'area', 'button'].includes(target.polymorphic) || intrinsic.has(target.polymorphic)) &&
          (named.has('href') || [...named.keys()].some(name => handler.test(name)) ||
            target.polymorphic === 'button' || props.some(ts.isJsxSpreadAttribute));
        if (!hinted) return;
        const resolved = resolveAnchor(opening, { requireContainer: true });
        const anchor = resolved
          ? { ...stripInternalAnchor(resolved), dom_injected: true }
          : {
              selector: `polymorphic:${target.polymorphic}`,
              depth: 0,
              ordinal: 0,
              sibling_count: 0,
              kind: 'polymorphic_default',
              dom_injected: true,
            };
        return { native: true, polymorphic: true, anchor };
      }
      if (target.passthroughProp) {
        // Props-passed component without a static default tag: never mutate unknown component props,
        // record explicitly as approximate with dom_injected=false so it is never counted in exact_positions.
        const hinted = named.has('href') || [...named.keys()].some(name => handler.test(name));
        if (!hinted) return;
        const resolved = resolveAnchor(opening, { requireContainer: true });
        const anchor = resolved
          ? { ...stripInternalAnchor(resolved), dom_injected: false }
          : {
              selector: `props_passthrough:${tag}`,
              depth: 0,
              ordinal: 0,
              sibling_count: 0,
              kind: 'props_passthrough',
              dom_injected: false,
            };
        return { passthroughOnly: true, anchor };
      }
      if (target.slot && (target.requiresChild || named.has('asChild'))) {
        const value = named.get('asChild');
        if (value?.expression?.kind === ts.SyntaxKind.FalseKeyword && !target.requiresChild) return target;
        if (value && value.expression?.kind !== ts.SyntaxKind.TrueKeyword) return;
        const children = opening.parent.children?.filter(child =>
          !(ts.isJsxText(child) && !child.getText().trim()) && !(ts.isJsxExpression(child) && !child.expression));
        if (children?.length !== 1) return;
        const node = children[0];
        const child = ts.isJsxElement(node) ? node.openingElement : ts.isJsxSelfClosingElement(node) ? node : null;
        // Put the marker on the actual slotted child and leave the Slot's props alone.
        if (child && landing(child, visiting)) return { slotChild: child };
        return;
      }
      if (target.fn) return target;
      return props.some(prop => ts.isJsxSpreadAttribute(prop) && !ts.isIdentifier(prop.expression)) ? undefined : target;
    }
    const item = evidence.get(opening);
    if (!item || item.bubble_container || item.keyboard_focus.reason === 'disabled_or_hidden' ||
      props.some(prop => ts.isJsxSpreadAttribute(prop) && !ts.isIdentifier(prop.expression))) return;
    if (item.verdict === 'low' && ['log', 'noop'].includes(item.click_binding.handler_kind)) return;
    const candidateLink = ['a', 'area'].includes(tag) && (named.has('href') || props.some(ts.isJsxSpreadAttribute));
    if (item.interactive_role.native_interactive || candidateLink ||
      [...named.keys()].some(name => handler.test(name)) ||
      (item.interactive_role.role && item.verdict !== 'low')) return { native: true };
  }

  function targets(expression, visiting) {
    const node = unwrap(expression);
    if (!node) return [];
    if (ts.isJsxElement(node) || ts.isJsxSelfClosingElement(node) || ts.isJsxFragment(node)) {
      const opening = ts.isJsxElement(node) ? node.openingElement : ts.isJsxSelfClosingElement(node) ? node : null;
      const target = opening && landing(opening, visiting);
      if (target && !target.passthroughOnly) {
        return [{
          opening: target.slotChild ?? opening,
          target: target.slotChild ? landing(target.slotChild, visiting) : target,
        }];
      }
      if (opening && (hasManual(opening) ||
        (!/^(?:[a-z][\w-]*|Fragment|React\.Fragment)$/.test(opening.tagName.getText()) &&
          !lookup(opening.tagName, visiting)?.container))) return [];
      return (node.children ?? []).flatMap(child => targets(child, visiting));
    }
    if (ts.isJsxExpression(node)) return targets(node.expression, visiting);
    if (ts.isConditionalExpression(node)) {
      return [...targets(node.whenTrue, visiting), ...targets(node.whenFalse, visiting)];
    }
    if (ts.isBinaryExpression(node) && node.operatorToken.kind === ts.SyntaxKind.AmpersandAmpersandToken) {
      return targets(node.right, visiting);
    }
    if (ts.isIdentifier(node)) {
      const decl = checker.getSymbolAtLocation(node)?.valueDeclaration;
      if (decl && ts.isVariableDeclaration(decl) && (decl.parent.flags & ts.NodeFlags.Const) && !visiting.has(decl)) {
        return targets(decl.initializer, new Set([...visiting, decl]));
      }
    }
    return [];
  }

  function receiving(fn) {
    const source = fn.getSourceFile();
    const param = fn.parameters[0];
    let name = '__slTargets';
    while (source.text.includes(name)) name += '_';
    if (!param) {
      const at = fn.parameters.pos;
      const bareArrow = ts.isArrowFunction(fn) && source.text.slice(at, fn.equalsGreaterThanToken.pos).trim() === '';
      if (bareArrow) return;
      return { name, edit: { at, text: `{ ${carrier}: ${name} } = {}` } };
    }
    if (param.dotDotDotToken) return;
    if (ts.isIdentifier(param.name)) {
      const bareArrow = ts.isArrowFunction(fn) && source.text.slice(fn.getStart(), param.name.getStart()).trim() === '';
      const binding = `{ ${carrier}: ${name}, ...${param.name.text} }`;
      return { name, edit: { at: param.name.getStart(), end: param.name.end,
        text: bareArrow ? `(${binding})` : binding } };
    }
    if (ts.isObjectBindingPattern(param.name)) {
      return { name, edit: { at: param.name.getStart() + 1, text: `${carrier}: ${name}, ` } };
    }
  }

  function componentLanding(fn, visiting = new Set()) {
    if (visiting.has(fn)) return;
    if (landingMemo.has(fn)) return landingMemo.get(fn);
    const info = sources.get(fn.getSourceFile());
    if (!info || info.plan.error || !receiving(fn)) return;
    const next = new Set([...visiting, fn]);
    const returns = [];
    if (ts.isBlock(fn.body)) {
      function walk(node) {
        if (ts.isReturnStatement(node)) returns.push(node.expression);
        else if (!ts.isFunctionLike(node)) ts.forEachChild(node, walk);
      }
      ts.forEachChild(fn.body, walk);
    } else returns.push(fn.body);
    const found = new Map(returns.flatMap(expression => targets(expression, next)).map(item => [item.opening, item]));
    const local = [...found.values()].filter(({ opening }) => opening.pos >= fn.body.pos && opening.end <= fn.body.end);
    components.set(fn, local);
    landingMemo.set(fn, local);
    return local;
  }

  function point(opening) {
    const { file, start_line, start_col } = evidence.get(opening).loc;
    return { file, line: start_line, col: start_col };
  }

  function ownerName(opening) {
    for (let node = opening.parent; node; node = node.parent) {
      if (ts.isFunctionLike(node) && node.name && ts.isIdentifier(node.name)) return node.name.text;
      if (ts.isVariableDeclaration(node) && ts.isIdentifier(node.name)) return node.name.text;
    }
    return 'default';
  }

  function propSignature(opening) {
    return opening.attributes.properties
      .filter(prop => !ts.isJsxAttribute(prop) || prop.name.getText() !== 'key')
      .map(prop => prop.getText().replace(/\s+/g, ' ')).sort();
  }

  const idInputs = new Map();
  for (const { openings } of sources.values()) {
    const ordinals = new Map();
    for (const opening of openings) {
      const scope = [ownerName(opening), opening.tagName.getText(), propSignature(opening)];
      const key = JSON.stringify(scope);
      const ordinal = ordinals.get(key) ?? 0;
      ordinals.set(key, ordinal + 1);
      idInputs.set(opening, [point(opening).file, ...scope, ordinal]);
    }
  }

  function register(call, path, plan, fallback_ancestor = null, leaf = path.at(-1)) {
    const callsite = point(call);
    const render = { ...point(leaf), component: ownerName(leaf) };
    const identity = [namespace, ...path.map(opening => idInputs.get(opening))];
    const token = `__LOOPIE_L2_ID_${allocations.length}__`;
    const approximate = Boolean(fallback_ancestor);
    if (approximate) plan.approximateCount++;
    const row = {
      callsite,
      render,
      dict_version,
      component_chain: path.map(opening => opening.tagName.getText()),
      match_quality: approximate ? 'approximate' : 'exact',
      precision: approximate ? 'approximate' : 'exact',
      approximate,
      counted_in_exact: !approximate,
      dom_injected: !approximate || fallback_ancestor?.dom_injected === true,
      host_kind: approximate ? 'anchor' : 'leaf',
      fallback_ancestor,
    };
    allocations.push({ identity, token, row, plan });
    return token;
  }

  for (const fn of components.keys()) componentLanding(fn);
  const dynamic = new Map();
  for (const [fn, openings] of components) {
    openings?.forEach(({ opening }, index) => dynamic.set(opening, { fn, key: index }));
  }
  const receivingEdits = new Set();

  function payload(call, target, path, plan) {
    if (path.length > 8 || !target) return null;
    if (!target.fn) return JSON.stringify(register(call, path, plan, target.anchor ?? null));
    const entries = components.get(target.fn).flatMap(({ opening: child, target: next }, index) => {
      const value = payload(call, next, [...path, child], plan);
      return value === null ? [] : [`${index}:${value}`];
    });
    return entries.length ? `{${entries.join(',')}}` : null;
  }

  for (const { row, openings, plan } of sources.values()) {
    if (plan.error) continue;
    plan.approximate = [];
    for (const opening of openings) {
      const target = landing(opening, new Set());
      if (target?.slotChild) continue;
      if (target?.passthroughOnly) {
        register(opening, [opening], plan, target.anchor, opening);
        continue;
      }
      if (!target) {
        // Existing ancestor ID gives a real, verifiable fallback selector.
        const item = evidence.get(opening);
        if (!item.runtime_verification || hasManual(opening)) continue;
        const resolved = resolveAnchor(opening, { requireContainer: false });
        if (resolved) {
          const cleanAnchor = { ...stripInternalAnchor(resolved), dom_injected: false };
          register(opening, [opening], plan, cleanAnchor, resolved.ancestor);
        }
        continue;
      }
      const fallback = payload(opening, target, [opening], plan);
      if (!fallback) continue;
      const input = dynamic.get(opening);
      const receiver = input && receiving(input.fn);
      if (receiver?.edit && !receivingEdits.has(input.fn)) {
        plan.edits.push(receiver.edit);
        receivingEdits.add(input.fn);
      }
      const value = receiver ? `${receiver.name}?.[${input.key}] ?? ${fallback}` : fallback;
      const field = target.fn ? carrier : domAttribute;
      const spreads = opening.attributes.properties.filter(ts.isJsxSpreadAttribute).map(prop => prop.expression.getText());
      let guard = value;
      if (!target.fn && spreads.length) {
        const has = (expr, attr) => `({}).hasOwnProperty.call(${expr} ?? {}, ${JSON.stringify(attr)})`;
        const legacy = spreads.flatMap(expr => short_id.legacy_attributes.map(attr => has(expr, attr)));
        guard = `${legacy.join(' || ')} ? undefined : (${value})`;
        for (const expr of spreads) {
          guard = `${has(expr, domAttribute)} ? ${expr}[${JSON.stringify(domAttribute)}] : (${guard})`;
        }
      }
      const at = opening.end - (ts.isJsxSelfClosingElement(opening) ? 2 : 1);
      plan.edits.push({ at, text: ` ${field}={${guard}} ` });
    }
    plan.expected = plan.edits.length > 0 || plan.approximateCount > 0 || plan.manual > 0 ||
      plan.evidence.some(item => item.runtime_verification);
    if (!plan.expected && !plan.link_intent) row.reason = plan.reason = 'display_only';
  }

  const groups = new Map();
  const ids = new Map();
  for (const allocation of allocations) {
    const raw = createShortId(allocation.identity);
    if (!groups.has(raw)) groups.set(raw, []);
    groups.get(raw).push(allocation);
  }
  const occupied = new Set([...reserved, ...groups.keys()]);
  for (const [raw, group] of [...groups].sort(([a], [b]) => a.localeCompare(b))) {
    const collision = reserved.has(raw) || group.length > 1;
    group.sort((a, b) => JSON.stringify(a.identity).localeCompare(JSON.stringify(b.identity)));
    for (const { identity, token, row, plan } of group) {
      let id = raw;
      if (collision) {
        let salt = 0;
        do {
          id = createShortId(identity, [row.callsite, row.render, ++salt]);
        } while (occupied.has(id));
        occupied.add(id);
        collisions.push({ event: 'id_collision', id: raw, replacement: id, callsite: row.callsite });
      }
      ids.set(token, id);
      idMap[id] = { id, ...row };
      (row.approximate ? plan.approximate : plan.ids).push(id);
    }
  }
  for (const { plan } of sources.values()) {
    for (const edit of plan.edits) {
      edit.text = edit.text.replace(/"(__LOOPIE_L2_ID_\d+__)"/g, (match, token) =>
        ids.has(token) ? JSON.stringify(ids.get(token)) : match);
    }
  }
  return { dict_version, dom_attribute: domAttribute, inventory, files, idMap, collisions };
}

export function transformPlanned(source, plan) {
  if (plan.error) throw Object.assign(new Error(plan.error), { code: plan.reason });
  // Webpack strips a leading BOM before handing the text to loaders.
  const original = source.replace(/^\uFEFF/, '');
  if (digest(original) !== plan.hash) {
    throw Object.assign(new Error('Source changed after JSX inventory'), { code: 'source_changed' });
  }
  let code = original;
  for (const { at, end = at, text } of [...plan.edits].sort((a, b) => b.at - a.at)) {
    code = code.slice(0, at) + text + code.slice(end);
  }
  return { code, injectedCount: plan.ids.length, reason: plan.reason };
}
