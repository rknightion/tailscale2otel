// Exercise the rendered status page scripts in node:vm to verify that active
// table filters on #devTable and #cardTable stay applied across
// rebuildDevices(), rebuildCardinality(), applyStatus(), periodic poll ticks,
// Refresh now clicks, and tailnet switches.
const assert = require('node:assert/strict');
const vm = require('node:vm');
const html = require('node:fs').readFileSync(0, 'utf8');

function makeElement(tagName, attrs) {
  const node = {
    tagName: String(tagName || 'DIV').toUpperCase(),
    attrs: Object.create(null),
    children: [],
    parentNode: null,
    style: {},
    value: '',
    tabIndex: -1,
    _text: '',
    className: '',
    classList: {
      add() {},
      remove() {},
      has() { return false; },
      toggle() { return false; },
    },
    listeners: Object.create(null),
    get textContent() {
      if (this.children.length === 0) return this._text;
      return this.children.map(c => c.textContent).join('');
    },
    set textContent(v) {
      this.children = [];
      this._text = v == null ? '' : String(v);
    },
    appendChild(child) {
      child.parentNode = this;
      this.children.push(child);
      return child;
    },
    removeChild(child) {
      const i = this.children.indexOf(child);
      if (i >= 0) { this.children.splice(i, 1); child.parentNode = null; }
      return child;
    },
    get firstChild() { return this.children[0] || null; },
    setAttribute(k, v) {
      const val = String(v);
      this.attrs[k] = val;
      if (k === 'class') this.className = val;
      if (k === 'tabindex') this.tabIndex = Number(val);
    },
    getAttribute(k) {
      return Object.prototype.hasOwnProperty.call(this.attrs, k) ? this.attrs[k] : null;
    },
    getBoundingClientRect() { return {width: 400, height: 150, left: 0, top: 0, bottom: 20}; },
    addEventListener(name, fn) {
      if (!this.listeners[name]) this.listeners[name] = [];
      this.listeners[name].push(fn);
    },
    dispatch(name, ev) {
      for (const fn of (this.listeners[name] || [])) fn.call(this, ev);
    },
  };
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
  }
  return node;
}

function parseAttrs(raw) {
  const out = Object.create(null);
  for (const m of raw.matchAll(/([a-zA-Z0-9_-]+)="([^"]*)"/g)) {
    out[m[1]] = m[2];
  }
  return out;
}

function makePayload(devNames, metricNames, tailnetOverrides) {
  const buildSlice = (dNames, mNames) => ({
    devices: dNames.map(name => ({
      name,
      hostname: name,
      os: 'linux',
      user: 'ops@example.test',
      addrs: ['100.64.0.1'],
      tags: ['tag:server'],
      external: false,
    })),
    cardinality: {
      available: true,
      total: mNames.length * 10,
      series: mNames.map((metric, idx) => ({
        metric,
        prom_name: metric.replace(/\./g, '_'),
        count: (idx + 1) * 10,
      })),
    },
  });
  const top = buildSlice(devNames, metricNames);
  return {
    service: {uptime: '30s'},
    health: 'healthy',
    health_reasons: [],
    ...top,
    tailnets: (tailnetOverrides || []).map(tn => ({
      name: tn.name,
      ...buildSlice(tn.devices, tn.metrics),
    })),
  };
}

async function run() {
  const byId = new Map();
  function getById(id) {
    if (!byId.has(id)) byId.set(id, makeElement('div', {id}));
    return byId.get(id);
  }

  const inputsByTable = new Map();
  for (const m of html.matchAll(/<input\b([^>]*\bclass="filter"[^>]*)>/g)) {
    const attrs = parseAttrs(m[1]);
    let tableId = attrs['data-filter-table'];
    if (!tableId && attrs.oninput) {
      const match = attrs.oninput.match(/filterTable\(this,'([^']+)'\)/);
      if (match) tableId = match[1];
    }
    if (tableId) {
      inputsByTable.set(tableId, makeElement('input', attrs));
    }
  }
  assert.ok(inputsByTable.has('devTable'), 'expected filter input for #devTable in rendered HTML');
  assert.ok(inputsByTable.has('cardTable'), 'expected filter input for #cardTable in rendered HTML');

  const tnSelMatch = html.match(/<select\b([^>]*\bid="tnSel"[^>]*)>/);
  assert.ok(tnSelMatch, 'expected #tnSel tailnet selector in rendered HTML');
  byId.set('tnSel', makeElement('select', parseAttrs(tnSelMatch[1])));

  const rnMatch = html.match(/<button\b([^>]*\bid="refreshNow"[^>]*)>/);
  assert.ok(rnMatch, 'expected #refreshNow button in rendered HTML');
  byId.set('refreshNow', makeElement('button', parseAttrs(rnMatch[1])));

  const document = {
    ...makeElement('document'),
    documentElement: makeElement('html'),
    getElementById: getById,
    querySelector(sel) {
      const filterAttr = sel.match(/^input\[data-filter-table="([^"]+)"\]$/);
      if (filterAttr) {
        const el = inputsByTable.get(filterAttr[1]);
        return el && el.getAttribute('data-filter-table') === filterAttr[1] ? el : null;
      }
      return null;
    },
    querySelectorAll(sel) {
      const tableRows = sel.match(/^#(\w+) tbody tr$/);
      if (tableRows) {
        const tableId = tableRows[1];
        if (tableId === 'devTable') return getById('devBody').children;
        if (tableId === 'cardTable') return getById('cardSeriesBody').children;
      }
      return [];
    },
    createElement: tag => makeElement(tag),
    createElementNS: (_ns, tag) => makeElement(tag),
    createTextNode(txt) {
      const n = makeElement('#text');
      n._text = String(txt);
      return n;
    },
  };

  let nextTimerId = 1;
  const timers = new Map();
  const requests = [];

  function updateURL(url) {
    const s = String(url);
    const qIdx = s.indexOf('?');
    const hIdx = s.indexOf('#');
    if (qIdx >= 0) {
      browser.location.search = hIdx >= 0 ? s.slice(qIdx, hIdx) : s.slice(qIdx);
    } else {
      browser.location.search = '';
    }
    browser.location.hash = hIdx >= 0 ? s.slice(hIdx) : '';
  }

  const browser = {
    ...makeElement('window'),
    document,
    URLSearchParams,
    AbortController,
    location: {search: '', pathname: '/', hash: ''},
    history: {
      replaceState(_s, _t, url) { updateURL(url); },
      pushState(_s, _t, url) { updateURL(url); },
    },
    getComputedStyle: () => ({flexDirection: 'row', getPropertyValue: () => '#00645c'}),
    setInterval() { return 1; },
    clearTimeout(id) { timers.delete(id); },
    setTimeout(fn, ms) {
      const id = nextTimerId++;
      timers.set(id, {fn, ms});
      return id;
    },
    confirm: () => true,
    fetch(url, opts) {
      const signal = opts && opts.signal;
      return new Promise((resolve, reject) => {
        requests.push({
          url,
          opts,
          signal,
          reject,
          reply: data => resolve({ok: true, json: () => data}),
        });
      });
    },
  };
  browser.window = browser;

  vm.createContext(browser);
  for (const [, script] of html.matchAll(/<script>([\s\S]*?)<\/script>/g)) {
    vm.runInContext(script, browser);
  }

  function typeFilter(tableId, value) {
    const input = inputsByTable.get(tableId);
    input.value = value;
    const handler = input.getAttribute('oninput');
    if (handler) {
      vm.runInContext('(function(el){ (function(){ ' + handler + ' }).call(el); })', browser)(input);
    }
    input.dispatch('input', {target: input});
  }

  function visibleNames(tableId) {
    const bodyId = tableId === 'devTable' ? 'devBody' : 'cardSeriesBody';
    return getById(bodyId).children
      .filter(tr => tr.style.display !== 'none')
      .map(tr => tr.children[0].textContent);
  }

  // 1. Initial load from statusPoller.kick() in init().
  assert.equal(requests.length, 1);
  requests.shift().reply(makePayload(
    ['indigo-init', 'amber-init'],
    ['tailscale.indigo.init', 'tailscale.amber.init'],
  ));
  await new Promise(setImmediate);
  assert.deepEqual(visibleNames('devTable'), ['indigo-init', 'amber-init']);
  assert.deepEqual(visibleNames('cardTable'), ['tailscale.indigo.init', 'tailscale.amber.init']);

  // 2. Apply mixed-case active filter text to both #devTable and #cardTable.
  typeFilter('devTable', 'AmBeR');
  typeFilter('cardTable', 'AmBeR');
  assert.deepEqual(visibleNames('devTable'), ['amber-init']);
  assert.deepEqual(visibleNames('cardTable'), ['tailscale.amber.init']);

  // 3. Direct rebuildDevices() and rebuildCardinality() keep active filters applied.
  browser.rebuildDevices([
    {name: 'indigo-direct', hostname: 'indigo-direct', os: 'linux', user: 'ops@example.test'},
    {name: 'amber-direct', hostname: 'amber-direct', os: 'linux', user: 'ops@example.test'},
  ]);
  assert.equal(inputsByTable.get('devTable').value, 'AmBeR');
  assert.deepEqual(visibleNames('devTable'), ['amber-direct'], 'rebuildDevices exposed non-matching rows');

  browser.rebuildCardinality({
    available: true,
    total: 20,
    series: [
      {metric: 'tailscale.indigo.direct', prom_name: 'tailscale_indigo_direct', count: 10},
      {metric: 'tailscale.amber.direct', prom_name: 'tailscale_amber_direct', count: 10},
    ],
  });
  assert.equal(inputsByTable.get('cardTable').value, 'AmBeR');
  assert.deepEqual(visibleNames('cardTable'), ['tailscale.amber.direct'], 'rebuildCardinality exposed non-matching rows');

  // 4. Direct applyStatus() keeps active filters applied.
  browser.applyStatus(makePayload(
    ['indigo-apply', 'amber-apply'],
    ['tailscale.indigo.apply', 'tailscale.amber.apply'],
  ));
  assert.deepEqual(visibleNames('devTable'), ['amber-apply'], 'applyStatus exposed non-matching devices');
  assert.deepEqual(visibleNames('cardTable'), ['tailscale.amber.apply'], 'applyStatus exposed non-matching metrics');

  // 5. Periodic poll tick (1234ms timer) keeps active filters applied.
  const pollEntry = [...timers.entries()].find(([, t]) => t.ms === 1234);
  assert.ok(pollEntry, 'expected scheduled poll timer for 1234ms');
  timers.delete(pollEntry[0]);
  pollEntry[1].fn();
  assert.equal(requests.length, 1);
  requests.shift().reply(makePayload(
    ['indigo-poll', 'amber-poll'],
    ['tailscale.indigo.poll', 'tailscale.amber.poll'],
  ));
  await new Promise(setImmediate);
  assert.deepEqual(visibleNames('devTable'), ['amber-poll'], 'poll tick exposed non-matching devices');
  assert.deepEqual(visibleNames('cardTable'), ['tailscale.amber.poll'], 'poll tick exposed non-matching metrics');

  // 6. Manual "Refresh now" click keeps active filters applied.
  getById('refreshNow').dispatch('click', {});
  assert.equal(requests.length, 1);
  requests.shift().reply(makePayload(
    ['indigo-refresh', 'amber-refresh'],
    ['tailscale.indigo.refresh', 'tailscale.amber.refresh'],
  ));
  await new Promise(setImmediate);
  assert.deepEqual(visibleNames('devTable'), ['amber-refresh'], 'Refresh now exposed non-matching devices');
  assert.deepEqual(visibleNames('cardTable'), ['tailscale.amber.refresh'], 'Refresh now exposed non-matching metrics');

  // 7. Tailnet switch keeps active filters applied on the selected tailnet and when returning to All.
  const tnSel = getById('tnSel');
  tnSel.value = 'beta.example.test';
  tnSel.dispatch('change', {});
  assert.match(browser.location.search, /tailnet=beta\.example\.test/);
  assert.equal(requests.length, 1);
  requests.shift().reply(makePayload(
    ['all-indigo', 'all-amber'],
    ['tailscale.all.indigo', 'tailscale.all.amber'],
    [
      {
        name: 'alpha.example.test',
        devices: ['alpha-indigo', 'alpha-amber'],
        metrics: ['tailscale.alpha.indigo', 'tailscale.alpha.amber'],
      },
      {
        name: 'beta.example.test',
        devices: ['beta-indigo', 'beta-amber'],
        metrics: ['tailscale.beta.indigo', 'tailscale.beta.amber'],
      },
    ],
  ));
  await new Promise(setImmediate);
  assert.deepEqual(visibleNames('devTable'), ['beta-amber'], 'tailnet switch exposed non-matching devices');
  assert.deepEqual(visibleNames('cardTable'), ['tailscale.beta.amber'], 'tailnet switch exposed non-matching metrics');

  tnSel.value = '';
  tnSel.dispatch('change', {});
  assert.equal(browser.location.search, '');
  assert.equal(requests.length, 1);
  requests.shift().reply(makePayload(
    ['all-indigo-2', 'all-amber-2'],
    ['tailscale.all.indigo.2', 'tailscale.all.amber.2'],
  ));
  await new Promise(setImmediate);
  assert.deepEqual(visibleNames('devTable'), ['all-amber-2']);
  assert.deepEqual(visibleNames('cardTable'), ['tailscale.all.amber.2']);

  // 8. Clearing the filter restores all rows across subsequent polls.
  typeFilter('devTable', '');
  typeFilter('cardTable', '');
  assert.deepEqual(visibleNames('devTable'), ['all-indigo-2', 'all-amber-2']);
  assert.deepEqual(visibleNames('cardTable'), ['tailscale.all.indigo.2', 'tailscale.all.amber.2']);

  const pollAfterClear = [...timers.entries()].find(([, t]) => t.ms === 1234);
  assert.ok(pollAfterClear, 'expected rescheduled poll timer after tailnet switch');
  timers.delete(pollAfterClear[0]);
  pollAfterClear[1].fn();
  assert.equal(requests.length, 1);
  requests.shift().reply(makePayload(
    ['all-indigo-3', 'all-amber-3'],
    ['tailscale.all.indigo.3', 'tailscale.all.amber.3'],
  ));
  await new Promise(setImmediate);
  assert.deepEqual(visibleNames('devTable'), ['all-indigo-3', 'all-amber-3']);
  assert.deepEqual(visibleNames('cardTable'), ['tailscale.all.indigo.3', 'tailscale.all.amber.3']);
}

run().catch(err => {
  console.error(err);
  process.exit(1);
});
