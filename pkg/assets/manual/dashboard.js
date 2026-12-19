'use strict';

const pinSVG = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m16 3 5 5-4 1-2 6-3-3-6 2 2-6-3-3 6-2Z"/><path d="m9 15-6 6"/></svg>';
let dashboardView, savingView = false;
const charts = new Map();
const chartObserver = new ResizeObserver(entries => entries.forEach(entry => charts.get(entry.target)?.resize()));
const foldKey = 'loopie:dashboard:folds:' + appID;
let folds = {};
try { folds = JSON.parse(localStorage.getItem(foldKey) || '{}'); } catch (_) {}

function button(text, action, className = '') {
  const node = element('button', text, className);
  node.type = 'button'; node.onclick = action;
  return node;
}

function iconButton(label, svg, action, active = false) {
  const node = button('', action, 'icon-action' + (active ? ' active' : ''));
  node.innerHTML = svg; node.title = label; node.setAttribute('aria-label', label);
  node.setAttribute('aria-pressed', String(active));
  return node;
}

function saveFold(id, open) {
  folds[id] = open;
  try { localStorage.setItem(foldKey, JSON.stringify(folds)); } catch (_) {}
}

function initDashboardPresentation() {
  ['productDetails', 'projectInfo', 'auxiliaryDetails'].forEach(id => {
    const node = $(id);
    if (typeof folds[id] === 'boolean') node.open = folds[id];
    node.addEventListener('toggle', () => saveFold(id, node.open));
  });
  $('connectionDetails').onclick = () => { $('auxiliaryDetails').open = true; $('dataErrorDetails').open = true; $('dataErrorDetails').scrollIntoView({ behavior: 'smooth', block: 'center' }); };
  $('days').addEventListener('change', () => {
    renderCharts();
    $('windowHint').textContent = 'Trend range changed. Fetch latest data above to load this range.';
    $('windowHint').hidden = false;
  });
  $('trendWindow').querySelectorAll('button').forEach(control => {
    control.onclick = () => { if ($('days').value === control.dataset.days) return; $('days').value = control.dataset.days; $('days').dispatchEvent(new Event('change')); };
  });
  new MutationObserver(() => renderCharts()).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
}

function renderPresentation(data) {
  dashboardView = data.view || { version: 1, cards: (data.config?.metrics || []).map((m, i) => ({ id: m.id, pinned: i < 2, hidden: false, chart: 'line', display_days: 1 })) };
  $('redesignPrompt').textContent = data.prompts?.redesign || '';
  $('redesignCopy').disabled = !data.prompts?.redesign;
  $('customPages').replaceChildren();
  (data.pages || []).forEach(page => {
    const link = element('a', page.title);
    link.href = '/dashboard-pages/' + encodeURIComponent(appID) + '/' + encodeURIComponent(page.id) + '/' + (page.url ? '' : (page.entry || 'index.html'));
    $('customPages').append(link);
  });
  $('trendsTitle').textContent = 'Pinned trends';
  $('redesignTitle').textContent = 'Shape your dashboard with your Agent';
  $('redesignDescription').textContent = 'Tell your Agent what you want to change.';
  $('redesignCopy').textContent = 'Copy dashboard prompt';
  $('auxiliaryTitle').textContent = 'Data & settings';
  $('windowHint').hidden = true;
  $('projectInfo').querySelector('summary').title = 'Project details';
  $('projectInfo').querySelector('summary').setAttribute('aria-label', 'Project details');
  renderDashboardMetrics();
  renderCharts();
}

async function mutateView(mutate) {
  if (savingView || !dashboardView) return;
  savingView = true;
  const next = structuredClone(dashboardView);
  mutate(next);
  renderDashboardMetrics();
  try {
    render(await request('/api/local-dashboard/view', { app_id: appID, view: next }));
  } catch (err) { showToast(err.message); }
  finally { savingView = false; renderDashboardMetrics(); }
}

function metricPeriod(metric, result, card) {
  if (result?.period_start && result.period_start !== '0001-01-01T00:00:00Z') {
    const format = new Intl.DateTimeFormat(currentLang || 'en', { month: 'numeric', day: 'numeric', timeZone: state.config.timezone });
    const start = new Date(result.period_start), end = new Date(new Date(result.period_end).getTime() - 1);
    return format.format(start) + (result.period_days > 1 ? '–' + format.format(end) : '');
  }
  const days = card.display_days || 1;
  return days === 1 ? 'Last full day' : 'Last ' + days + ' full days';
}

function compactValue(value) {
  if (!finite(value) || Math.abs(value) < 10000) return number(value);
  return new Intl.NumberFormat(currentLang || 'en', { notation: 'compact', maximumFractionDigits: 1 }).format(value);
}

function shortReading(metric, result) {
  if (!result) return 'Waiting for data';
  if (result.rating && result.rating !== 'unrated' && result.status === 'ok') return translateDynamic(result.label) || t('rule.' + result.rating);
  const labels = { insufficient_sample: 'Small sample', pending_window: 'Still observing', needs_instrumentation: 'Tracking needed', measurement_not_ready: 'Before tracking', needs_definition: 'Define success', incomplete_data: 'Incomplete data', identity_unavailable: 'Missing identity', unsupported_platform: 'Unsupported', no_data: 'No data' };
  return labels[result.status] || 'Set a target';
}

function metricDelta(metric, result, card) {
  const comp = result?.comparison;
  const node = element('span', '—', 'metric-delta');
  node.title = 'No comparable previous period';
  if (!comp || !finite(comp.delta)) return node;
  const ratio = result.unit === '%';
  const usePercent = !ratio && finite(comp.percent);
  const delta = usePercent ? comp.percent : comp.delta;
  node.textContent = (delta > 0 ? '↑ ' : delta < 0 ? '↓ ' : '') + compactValue(Math.abs(delta)) + (ratio ? ' pp' : usePercent ? '%' : '');
  const direction = metric.interpretation?.direction;
  if (direction && delta !== 0) node.classList.add((direction === 'higher' ? delta > 0 : delta < 0) ? 'improved' : 'declined');
  const period = card.display_days || 1;
  node.title = 'Versus previous equal period: ' + number(comp.value) + ' → ' + number(result.value) + (ratio ? '; change in percentage points' : usePercent ? '; relative change percent' : '; previous value is zero, absolute change') + ' (' + period + ' days)';
  return node;
}

function metricSentence(metric, result) {
  if (!finite(result?.value)) return 'No data yet; no assessment.';
  const text = translateDynamic(result.explanation || shortReading(metric, result));
  const first = text.split(/[!?]|\.(?=\s|$)/)[0].trim();
  return first + '.';
}

function renderCompactMetric(metric, result, cardView) {
  const hasValue = finite(result?.value);
  const card = element('article', null, 'card metric' + (hasValue ? '' : ' no-data'));
  card.dataset.metricId = metric.id;
  const top = element('div', null, 'card-top'), actions = element('div', null, 'metric-actions');
  actions.append(iconButton(cardView.pinned ? 'Unpin trend' : 'Pin trend', pinSVG, () => mutateView(view => { view.cards.find(c => c.id === metric.id).pinned = !cardView.pinned; }), cardView.pinned));
  const title = element('h3', translateDynamic(metric.title)); title.title = translateDynamic(metric.title);
  top.append(title, actions);
  const numbers = element('div', null, 'metric-numbers'), main = element('div', null, 'metric-main');
  const value = element('span', hasValue ? compactValue(result.value) : 'NA', 'metric-value');
  value.title = hasValue ? number(result.value) : 'NA'; main.append(value);
  if (hasValue) main.append(element('span', result.unit === 'visitors/day' ? 'visitors' : result.unit, 'metric-unit'));
  numbers.append(main);
  card.append(top, numbers);
  if (hasValue) {
    if (finite(result.comparison?.delta)) numbers.append(metricDelta(metric, result, cardView));
    const period = element('div', null, 'metric-period');
    const comparisonLabel = (cardView.display_days || 1) === 1 ? 'vs prior day' : (cardView.display_days === 7 ? 'vs prior week' : 'vs prior 30 days');
    period.append(element('span', metricPeriod(metric, result, cardView)));
    if (finite(result.comparison?.delta)) period.append(element('span', comparisonLabel));
    const reading = element('p', shortReading(metric, result), 'metric-reading reading-text rating-' + (result.status === 'ok' ? result.rating || 'unrated' : 'unrated'));
    reading.title = metricSentence(metric, result);
    card.append(period, reading);
  } else {
    const reading = element('p', shortReading(metric, result), 'metric-reading reading-text rating-unrated');
    if (result?.explanation) reading.title = translateDynamic(result.explanation);
    card.append(reading);
  }
  const hasDefinition = metric.why || metric.definition || metric.numerator || metric.denominator || metric.caveat || metric.interpretation?.rules?.length;
  if (hasDefinition) {
    const details = element('details', null, 'metric-details');
    details.append(element('summary', t('field.details')));
    if (metric.why) details.append(field(t('field.why'), translateDynamic(metric.why)));
    if (metric.definition) details.append(field(t('field.definition'), translateDynamic(metric.definition)));
    if (metric.numerator) details.append(field(t('field.numerator'), translateDynamic(metric.numerator)));
    if (metric.denominator) details.append(field(t('field.denominator'), translateDynamic(metric.denominator)));
    if (metric.min_sample) details.append(field(t('field.min_sample'), String(metric.min_sample)));
    if (metric.caveat) details.append(field(t('field.caveat'), translateDynamic(metric.caveat)));
    const rules = metric.interpretation?.rules || [];
    if (rules.length) {
      const ruleText = rules.map(r => {
        const range = r.max != null ? `${r.min ?? 0}–${r.max}` : `≥ ${r.min ?? 0}`;
        return `${t('rule.' + r.rating, r.rating)} (${range}${metric.unit ? ' ' + metric.unit : ''}): ${translateDynamic(r.label || r.description || '')}`;
      }).join('\n');
      details.append(field(t('field.rules'), ruleText));
    } else {
      details.append(field(t('field.rules'), t('rule.no_rules')));
    }
    card.append(details);
  }
  actions.querySelector('button').disabled = savingView;
  return card;
}

function renderDashboardMetrics() {
  if (!state?.config || !dashboardView) return;
  $('metrics').replaceChildren();
  const metrics = new Map(state.config.metrics.map(m => [m.id, m])), results = new Map((state.results || []).map(r => [r.id, r]));
  dashboardView.cards.filter(c => !c.hidden && metrics.has(c.id)).forEach(card => {
    $('metrics').append(renderCompactMetric(metrics.get(card.id), results.get(card.id), card));
  });
}

async function copyText(text, control) {
  try {
    await navigator.clipboard.writeText(text); showToast(t('common.copied'));
    if (control && !control.dataset.copyPending) {
      const label = control.textContent; control.dataset.copyPending = 'true'; control.textContent = '✓ ' + t('common.copied');
      setTimeout(() => { control.textContent = label; delete control.dataset.copyPending; }, 2500);
    }
  }
  catch (_) { showToast(t('common.copy_failed')); }
}

function renderCharts() {
  chartObserver.disconnect(); charts.forEach(chart => chart.dispose()); charts.clear();
  $('charts').replaceChildren(); $('trendsSection').hidden = !state?.config;
  if (!state?.config || !dashboardView) return;
  const days = Number($('days').value);
  $('trendWindow').querySelectorAll('button').forEach(control => {
    const selected = control.dataset.days === $('days').value;
    control.classList.toggle('active', selected); control.setAttribute('aria-pressed', String(selected));
    control.textContent = control.dataset.days + ' days';
  });
  $('trendWindow').setAttribute('aria-label', 'Trend range');
  const metrics = new Map(state.config.metrics.map(m => [m.id, m])), results = new Map((state.results || []).map(r => [r.id, r]));
  const pinned = dashboardView.cards.filter(c => c.pinned && !c.hidden && metrics.has(c.id));
  $('trendsSection').hidden = !pinned.length;
  pinned.forEach(card => {
    const metric = metrics.get(card.id), result = results.get(card.id);
    const article = element('article', null, 'card chart-card'), heading = element('div', null, 'chart-heading');
    heading.append(element('h3', translateDynamic(metric.title)), iconButton('Unpin', pinSVG, () => mutateView(view => { view.cards.find(c => c.id === card.id).pinned = false; }), true));
    article.append(heading);
    let series = (result?.series || []).slice(-days);
    const channels = card.chart === 'channels' && Boolean(result?.channels?.length);
    const hasSeriesPoints = series.length > 0;
    const placeholder = !channels && !hasSeriesPoints;
    // Presentation-only zero line when no series exists at all; when series exists, preserve null gaps honestly.
    if (placeholder) {
      const end = new Date(state.range_end && !state.range_end.startsWith('0001-') ? state.range_end : Date.now());
      const endDay = new Intl.DateTimeFormat('en-CA', { timeZone: state.config.timezone || 'UTC', year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(end);
      const localEnd = Object.fromEntries(endDay.map(part => [part.type, part.value]));
      const anchor = Date.UTC(Number(localEnd.year), Number(localEnd.month) - 1, Number(localEnd.day));
      series = Array.from({ length: days }, (_, i) => ({ date: new Date(anchor - (days - i) * 86400000).toISOString().slice(0, 10), value: 0 }));
    }
    if (card.chart === 'table' && !placeholder) {
      article.append(table(['Date', 'Value'], series.map(point => [point.date, finite(point.value) ? number(point.value) : 'NA'])));
    } else if (window.echarts) {
      const surface = element('div', null, 'chart-surface'); surface.setAttribute('role', 'img');
      surface.setAttribute('aria-label', translateDynamic(metric.title) + (placeholder ? ': no data, zero-line placeholder' : ' trend chart'));
      surface.dataset.placeholder = String(placeholder);
      article.append(surface); $('charts').append(article);
      const chart = echarts.init(surface, null, { renderer: 'svg' }); charts.set(surface, chart); chartObserver.observe(surface);
      const style = getComputedStyle(document.documentElement), color = style.getPropertyValue('--primary').trim(), muted = style.getPropertyValue('--muted').trim(), border = style.getPropertyValue('--border').trim();
      const labels = channels ? result.channels.map(c => c.channel) : series.map(point => point.date);
      const values = channels ? result.channels.map(c => c.value) : series.map(point => finite(point.value) ? point.value : null);
      const unit = result?.unit || '';
      const type = !placeholder && (channels || card.chart === 'bar') ? 'bar' : 'line';
      const category = { type: 'category', data: labels, boundaryGap: type === 'bar', axisLine: { show: false }, axisTick: { show: false }, axisLabel: { color: muted, fontSize: 11, formatter: value => channels ? value : value.slice(5) } };
      const valueAxis = { type: 'value', min: placeholder || unit === '%' ? 0 : undefined, max: unit === '%' ? 100 : placeholder ? 10 : undefined, axisLabel: { color: muted, fontSize: 11 }, splitLine: { lineStyle: { color: border, type: 'dashed' } } };
      chart.setOption({ animation: false, color: [color], grid: { top: 20, left: channels ? 100 : 40, right: 12, bottom: 28 }, tooltip: { trigger: 'axis', confine: true, valueFormatter: value => placeholder ? 'NA' : finite(value) ? number(value) + (channels ? '%' : unit) : 'NA' }, xAxis: channels ? valueAxis : category, yAxis: channels ? category : valueAxis, series: [{ type, data: values, connectNulls: false, spanGaps: false, smooth: false, symbolSize: 4, showSymbol: !placeholder, barMaxWidth: 24, ...(card.chart === 'area' ? { areaStyle: { opacity: .07 } } : {}) }] });
    }
    article.append(element('p', metricSentence(metric, result), 'chart-reading'));
    if (!article.isConnected) $('charts').append(article);
  });
}

initDashboardPresentation();
initTheme();
applyLanguage();
initBackendVisibility();
load();
