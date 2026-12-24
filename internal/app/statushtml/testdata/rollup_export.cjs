// Execute the rendered status page scripts in node:vm to verify live
// /api/status.json refresh updates for the "last export" rollup tile.
const assert = require('node:assert/strict');
const vm = require('node:vm');
const html = require('node:fs').readFileSync(0, 'utf8');
const mode = process.argv[2];

function element() {
  return {
    style: {}, value: '', className: '', classList: {add(){}, remove(){}, toggle(){}},
    appendChild(child){ return child; }, setAttribute(){}, getAttribute(){ return null; },
    getBoundingClientRect(){ return {width: 0, height: 0}; },
    addEventListener(name, fn) { this[name] = fn; },
  };
}

function visibleTextOf(el) {
  if (!el || el.style.display === 'none') return '';
  return el.textContent || '';
}

function seedFromHTML(nodes) {
  const rollupMatch = html.match(/<div class="rollup" id="rollup">[\s\S]*?<div class="cards">/);
  assert.ok(rollupMatch, 'rendered HTML missing #rollup');
  const rollup = rollupMatch[0];

  const exMatch = rollup.match(/<span[^>]*id="ruExport"([^>]*)>([\s\S]*?)<\/span>/);
  assert.ok(exMatch, 'rendered HTML missing #ruExport');
  const ruExport = element();
  ruExport.textContent = exMatch[2];
  if (/color\s*:\s*var\(--err\)/.test(exMatch[1])) ruExport.style.color = 'var(--err)';
  nodes.set('ruExport', ruExport);

  const failMatch = rollup.match(/<span[^>]*id="ruExportFail"([^>]*)>([\s\S]*?)<\/span>/);
  const ruExportFail = element();
  if (failMatch) {
    ruExportFail.textContent = failMatch[2];
    ruExportFail.style.display = /display\s*:\s*none/.test(failMatch[1]) ? 'none' : '';
  } else {
    ruExportFail.textContent = '';
    ruExportFail.style.display = 'none';
  }
  nodes.set('ruExportFail', ruExportFail);

  return {ruExport, ruExportFail};
}

async function run() {
  const nodes = new Map(), timers = new Set(), requests = [];
  const {ruExport, ruExportFail} = seedFromHTML(nodes);

  const initialTileText = `${visibleTextOf(ruExport)} ${visibleTextOf(ruExportFail)}`;
  if (mode === 'initial-failing') {
    assert.match(initialTileText, /\bfailing\b/, 'initial failing render must show failing text in last export tile');
  } else {
    assert.doesNotMatch(initialTileText, /\bfailing\b/, 'initial healthy render must not show failing text in last export tile');
  }

  function get(id) {
    if (!nodes.has(id)) nodes.set(id, element());
    return nodes.get(id);
  }
  const document = {
    ...element(), documentElement: element(), getElementById: get, querySelector: () => null, querySelectorAll: () => [],
    createElement: element, createElementNS: element, createDocumentFragment: element, createTextNode: element,
  };
  const browser = {
    ...element(), document, URLSearchParams, AbortController,
    location: {search: '', pathname: '/'}, history: {replaceState(){}, pushState(){}},
    getComputedStyle: () => ({getPropertyValue: () => ''}),
    setInterval(){}, clearTimeout: timer => timers.delete(timer),
    setTimeout(fn, ms) { const timer = {fn, ms}; timers.add(timer); return timer; },
    fetch(url, {signal}) {
      return new Promise((resolve, reject) => {
        requests.push({url, signal, reject, reply: data => resolve({ok: true, json: () => data})});
      });
    },
  };
  browser.window = browser;
  vm.createContext(browser);
  for (const [, script] of html.matchAll(/<script>([\s\S]*?)<\/script>/g)) vm.runInContext(script, browser);

  async function pushStatus(delivery) {
    const idx = requests.length - 1;
    assert.ok(idx >= 0, 'expected pending status request');
    requests[idx].reply({service: {uptime: '10s'}, delivery});
    await new Promise(setImmediate);
  }

  // 1. Failing with prior success -> relative timestamp + visible failing text.
  await pushStatus([
    {signal: 'metrics', failing: false, last_success_at: new Date(Date.now() - 120000).toISOString()},
    {signal: 'logs', failing: true},
  ]);
  assert.match(ruExport.textContent, /m ago$/);
  assert.equal(ruExport.style.color, 'var(--err)');
  assert.match(`${visibleTextOf(ruExport)} ${visibleTextOf(ruExportFail)}`, /\bfailing\b/);

  // 2. Recovery -> failing text disappears.
  get('refreshNow').click({preventDefault(){}});
  await pushStatus([
    {signal: 'metrics', failing: false, last_success_at: new Date(Date.now() - 5000).toISOString()},
    {signal: 'logs', failing: false, last_success_at: new Date(Date.now() - 5000).toISOString()},
  ]);
  assert.match(ruExport.textContent, /s ago$/);
  assert.equal(ruExport.style.color, '');
  assert.doesNotMatch(`${visibleTextOf(ruExport)} ${visibleTextOf(ruExportFail)}`, /\bfailing\b/);

  // 3. Failing with no prior success -> '—' + visible failing text.
  get('refreshNow').click({preventDefault(){}});
  await pushStatus([{signal: 'metrics', failing: true}]);
  assert.equal(ruExport.textContent, '—');
  assert.equal(ruExport.style.color, 'var(--err)');
  assert.match(`${visibleTextOf(ruExport)} ${visibleTextOf(ruExportFail)}`, /\bfailing\b/);

  // 4. Recovery when still no prior success -> '—' + failing text gone.
  get('refreshNow').click({preventDefault(){}});
  await pushStatus([{signal: 'metrics', failing: false}]);
  assert.equal(ruExport.textContent, '—');
  assert.equal(ruExport.style.color, '');
  assert.doesNotMatch(`${visibleTextOf(ruExport)} ${visibleTextOf(ruExportFail)}`, /\bfailing\b/);
}

run();
