# Loopie L2 Webpack

Add `LoopieL2WebpackPlugin` from `webpack-plugin.mjs` to the target app's Webpack configuration. Pass the app's TypeScript module and keep the app's existing JSX loader. The plugin runs before that loader. For Next.js, register it from the Webpack callback and give each target compiler a distinct manifest path.

```js
config.plugins.push(new LoopieL2WebpackPlugin({
  typescript,
  namespace: appId,
  root: appSourceRoot,
  manifestPath: privateManifestPath,
  dictPath: optionalCustomDictJsonPath, // defaults to ../semantic_dict.v1.json or LOOPIE_DICT_PATH
  enabled: process.env.LOOPIE_TAGGING === '1',
}));
```

When `enabled` is `false`, the plugin performs zero dictionary loading, zero source rewriting, and registers zero compiler hooks.

Use a stable application ID for `namespace` and a root that contains the app's JSX and TypeScript sources. The private manifest path must be outside Webpack's output and any public static directory. Read the manifest only when `status` is `ok`. It contains `dict_version`, B1 positions, Webpack module reconciliation, conservation ledger, and the B6 evidence and runtime verification queue.

Generated DOM markers use `data-loopie-id`. Recognized hand-authored IDs retain their existing attributes and values. Expressions with opaque spreads are left for runtime verification so their authored markers and behavior are preserved. Polymorphic/props-passthrough controls (such as `pagination.tsx` with `itemAs: Item = 'a'`) are explicitly marked `approximate: true` / `precision: "approximate"` with `counted_in_exact: false` and are excluded from `exact_positions`. Pure containers are never tagged (`attached_on_container === 0`).

The single-source semantic dictionary is `../semantic_dict.v1.json` (shared with Go `pkg/assets/semantic_dict.go`), loaded lazily via `dict.mjs`. Each consumer carries the exported `dict_version`.
