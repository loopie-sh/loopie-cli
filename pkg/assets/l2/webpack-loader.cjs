module.exports = function loopieL2Loader(source, map, meta) {
  this.cacheable(false);
  const { plan, transform, buildInfo } = this.loopieL2;
  const result = plan && transform(source, plan);
  const code = result?.code ?? source;
  buildInfo.loopieL2 = {
    changed: code !== source,
    ...(result && { injected: result.injectedCount }),
  };
  this.callback(null, code, code === source ? map : undefined, meta);
};
