const nativeTags = new Set(['button', 'input', 'select', 'textarea', 'summary', 'option']);
const roles = new Set(['button', 'link', 'checkbox', 'radio', 'switch', 'tab', 'option',
  'combobox', 'slider', 'menuitem', 'menuitemcheckbox', 'menuitemradio', 'textbox', 'treeitem']);

export function inspectEvidence(ts, opening, checker, file) {
  const source = opening.getSourceFile();
  const start = source.getLineAndCharacterOfPosition(opening.getStart());
  const end = source.getLineAndCharacterOfPosition(opening.end);
  const tag = opening.tagName.getText();
  const props = opening.attributes.properties;
  const named = new Map(props.filter(ts.isJsxAttribute).map(prop => [prop.name.getText(), prop.initializer]));
  function propValue(name) {
    const value = named.get(name);
    if (!value) return named.has(name) ? true : undefined;
    if (ts.isStringLiteral(value)) return value.text;
    const expr = value.expression;
    if (!expr || !ts.isExpression(expr)) return undefined;
    return ts.isStringLiteral(expr) || ts.isNumericLiteral(expr) ? expr.text :
      expr.kind === ts.SyntaxKind.TrueKeyword ? true :
      expr.kind === ts.SyntaxKind.FalseKeyword ? false : undefined;
  }

  const onClick = named.get('onClick')?.expression ?? named.get('onClickCapture')?.expression;
  const has_onclick = named.has('onClick') || named.has('onClickCapture');
  const spread = props.some(ts.isJsxSpreadAttribute);
  const custom = !/^[a-z][\w-]*$/.test(tag) && !/^(Fragment|React\.Fragment)$/.test(tag);
  const linked = tag === 'a' || tag === 'area';
  const href = propValue('href');
  const inactive = (tag === 'input' && propValue('type') === 'hidden') || propValue('disabled') === true;
  const native_interactive = !inactive && (nativeTags.has(tag) || (linked && typeof href === 'string' && !!href) ||
    propValue('contentEditable') === true || (['audio', 'video'].includes(tag) && propValue('controls') === true));
  const role = propValue('role') ?? (linked && (native_interactive || spread || named.has('href')) ? 'link' : null);
  const rawTab = propValue('tabIndex');
  const tabindex = typeof rawTab === 'string' && /^-?\d+$/.test(rawTab) ? Number(rawTab) : null;
  const focusable = inactive ? false : tabindex !== null ? tabindex >= 0 :
    named.has('tabIndex') || (linked && role === 'link' && !native_interactive) ? null : native_interactive;

  let handler = onClick;
  if (handler && ts.isIdentifier(handler)) {
    let symbol = checker.getSymbolAtLocation(handler);
    if (symbol?.flags & ts.SymbolFlags.Alias) symbol = checker.getAliasedSymbol(symbol);
    const declaration = symbol?.valueDeclaration ?? symbol?.declarations?.[0];
    handler = declaration && ts.isVariableDeclaration(declaration) ? declaration.initializer : declaration;
  }
  const body = handler && ts.isFunctionLike(handler) ? handler.body : null;
  const statements = body && ts.isBlock(body) ? body.statements :
    body ? [body] : [];
  const expressions = statements.map(statement => ts.isExpressionStatement(statement) ? statement.expression : statement);
  const isLog = expr => ts.isCallExpression(expr) &&
    /^console\.(?:log|debug|info|warn|error|trace)$/.test(expr.expression.getText());
  const isNoop = expr => ts.isEmptyStatement(expr) || (ts.isReturnStatement(expr) && !expr.expression) ||
    ts.isIdentifier(expr) || ts.isStringLiteral(expr) || ts.isNumericLiteral(expr) ||
    [ts.SyntaxKind.NullKeyword, ts.SyntaxKind.TrueKeyword, ts.SyntaxKind.FalseKeyword].includes(expr.kind);
  let handler_kind = 'unknown';
  if (body) {
    if (expressions.every(isNoop)) handler_kind = 'noop';
    else if (expressions.every(expr => isLog(expr) || isNoop(expr))) handler_kind = 'log';
    else if (!(expressions.length === 1 && ts.isCallExpression(expressions[0]) &&
      ts.isIdentifier(expressions[0].expression))) handler_kind = 'business';
  }
  const handler_resolved = body ? 'yes' : has_onclick || spread || custom ? 'unknown' : 'no';
  const otherBinding = [...named.keys()].some(name =>
    /^on(?:DoubleClick|Change|Input|KeyDown|KeyUp|PointerDown|MouseDown|TouchStart)$/.test(name));
  const usableBinding = (has_onclick && handler_kind !== 'noop' && handler_kind !== 'log') || otherBinding;
  function hasInteractiveChild(node) {
    if (ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) {
      const name = node.tagName.getText();
      if (nativeTags.has(name) || ['a', 'area'].includes(name) ||
        node.attributes.properties.some(prop => ts.isJsxAttribute(prop) &&
          (prop.name.getText() === 'onClick' ||
            (prop.name.getText() === 'role' && roles.has(prop.initializer?.text))))) return true;
    }
    return ts.forEachChild(node, hasInteractiveChild);
  }
  const bubble_container = !native_interactive && !roles.has(role) && !custom && has_onclick &&
    ts.isJsxOpeningElement(opening) && (opening.parent.children ?? []).some(hasInteractiveChild);
  const unknown = focusable === null || handler_resolved === 'unknown' ||
    (has_onclick && handler_kind === 'unknown') || (named.has('role') && role === null);
  const noEffect = !otherBinding && (handler_kind === 'log' || handler_kind === 'noop');
  const verdict = bubble_container ? 'container' : inactive || (noEffect && !unknown) ? 'low' :
    (usableBinding && (native_interactive || (roles.has(role) && focusable === true))) ? 'high' :
      (usableBinding || unknown || native_interactive || roles.has(role) || focusable === true) ? 'medium' : 'low';
  const click_binding = { has_onclick, handler_resolved, handler_kind };
  const keyboard_focus = { focusable, reason: inactive ? 'disabled_or_hidden' : tabindex !== null ? 'tabindex' :
    focusable === null ? 'dynamic_props' : focusable ? 'native' : 'no_focus_signal' };
  return {
    loc: { file, start_line: start.line + 1, start_col: start.character + 1,
      end_line: end.line + 1, end_col: end.character + 1 },
    click_binding,
    evt_binding: click_binding,
    interactive_role: { role, native_interactive, tabindex },
    keyboard_focus,
    keyboard_focusable: keyboard_focus,
    bubble_container,
    verdict,
    container_flag: bubble_container ? 'container_with_bubbling' : verdict === 'low' ? 'layout_only' : 'leaf',
    runtime_verification: unknown || verdict === 'medium',
  };
}
