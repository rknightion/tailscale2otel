// Exercise the rendered status page scripts against a minimal DOM in node:vm:
// live /api/status.json rebuild of #healthReasons links and #deliveryBody
// permanent-loss columns, plus tab activation / ARIA / roving tabindex / hash.
const assert = require('node:assert/strict');
const vm = require('node:vm');
const html = require('node:fs').readFileSync(0, 'utf8');

function makeClassList(node) {
  const set = new Set();
  return {
    add(c) { set.add(c); },
    remove(c) { set.delete(c); },
    has(c) { return set.has(c); },
    toggle(c, force) {
      if (force === undefined) {
        if (set.has(c)) { set.delete(c); return false; }
        set.add(c); return true;
      }
      if (force) set.add(c); else set.delete(c);
      return !!force;
    },
    toString() { return [...set].join(' '); },
  };
}

function makeElement(tagName, attrs) {
  const node = {
    tagName: String(tagName || 'DIV').toUpperCase(),
    attrs: Object.create(null),
    children: [],
    parentNode: null,
    style: {},
    tabIndex: -1,
    _text: '',
    listeners: Object.create(null),
    get className() { return this.classList.toString(); },
    set className(v) {
      const next = new Set(String(v || '').split(/\s+/).filter(Boolean));
      this.classList = makeClassList(this);
      for (const c of next) this.classList.add(c);
      this.attrs['class'] = this.classList.toString();
    },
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
      for (const fn of (this.listeners[name] || [])) fn(ev);
    },
  };
  node.classList = makeClassList(node);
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

async function run() {
  const byId = new Map();
  const tabBtns = [];
  const sections = [];

  for (const m of html.matchAll(/<button\s+class="tab-btn"([^>]*)>/g)) {
    const attrs = parseAttrs('class="tab-btn"' + m[1]);
    const el = makeElement('button', attrs);
    if (attrs.id) byId.set(attrs.id, el);
    tabBtns.push(el);
  }
  for (const m of html.matchAll(/<section\s+([^>]*)>/g)) {
    const attrs = parseAttrs(m[1]);
    if (!attrs['data-tab']) continue;
    const el = makeElement('section', attrs);
    if (attrs.id) byId.set(attrs.id, el);
    sections.push(el);
  }
  assert.equal(tabBtns.length, 7, 'expected 7 tab buttons in rendered HTML');
  assert.equal(sections.length, 7, 'expected 7 tab sections in rendered HTML');

  function getById(id) {
    if (!byId.has(id)) byId.set(id, makeElement('div', {id}));
    return byId.get(id);
  }

  // Seed #healthReasons with server-rendered initial state so data-sig matches if pre-rendered.
  const hrMatch = html.match(/<div class="reasons" id="healthReasons"([^>]*)>/);
  assert.ok(hrMatch, 'missing #healthReasons element');
  byId.set('healthReasons', makeElement('div', parseAttrs('class="reasons" id="healthReasons"' + hrMatch[1])));

  const requests = [];
  const document = {
    ...makeElement('document'),
    documentElement: makeElement('html'),
    getElementById: getById,
    querySelector(sel) { return this.querySelectorAll(sel)[0] || null; },
    querySelectorAll(sel) {
      if (sel === 'section[data-tab]') return sections;
      if (sel === '#tabs .tab-btn') return tabBtns;
      return [];
    },
    createElement: tag => makeElement(tag),
    createElementNS: (_ns, tag) => makeElement(tag),
    createTextNode: txt => makeElement('#text', null),
  };
  // Override createTextNode so _text is populated.
  document.createTextNode = txt => {
    const n = makeElement('#text');
    n._text = String(txt);
    return n;
  };

  function updateHashFromURL(url) {
    const idx = String(url).indexOf('#');
    browser.location.hash = idx >= 0 ? String(url).slice(idx) : '';
  }

  const browser = {
    ...makeElement('window'),
    document,
    URLSearchParams,
    AbortController,
    location: {search: '', pathname: '/', hash: ''},
    history: {
      replaceState(_s, _t, url) { updateHashFromURL(url); },
      pushState(_s, _t, url) { updateHashFromURL(url); },
    },
    getComputedStyle: () => ({flexDirection: 'column', getPropertyValue: () => '#00645c'}),
    setInterval() { return 1; },
    clearTimeout() {},
    setTimeout() { return 1; },
    fetch(url, {signal}) {
      return new Promise((resolve, reject) => {
        requests.push({url, signal, reject, reply: data => resolve({ok: true, json: () => data})});
      });
    },
  };
  browser.window = browser;

  vm.createContext(browser);
  for (const [, script] of html.matchAll(/<script>([\s\S]*?)<\/script>/g)) {
    vm.runInContext(script, browser);
  }

  // Initial tab state: overview active.
  assert.equal(browser.location.hash, '#overview');
  assert.equal(getById('tab-overview').getAttribute('aria-selected'), 'true');
  assert.equal(getById('tab-overview').tabIndex, 0);

  // Live refresh payload via /api/status.json.
  assert.equal(requests.length, 1);
  const degradedPayload = {
    service: {uptime: '12s'},
    health: 'degraded',
    health_reasons: [
      'collector "devices": 3 consecutive failures',
      'component OTLP metrics export failing: 4 consecutive failures (timeout)',
      'component admin: bind failed',
      'component flow store "acme.example": configured but not open, so flow history is unavailable: disk full',
    ],
    delivery: [
      {
        signal: 'metrics', exports: 10, failures: 1, consecutive_failures: 0, failing: false,
        last_duration_ms: 42,
        collection: {
          permanent_metrics_dropped: 5,
          permanent_log_batches_dropped: 0,
          scheduled_attempts: 20,
          collect_failures: 1,
          best_effort_discarded_full: 2,
          best_effort_evicted: 3,
          required_snapshots_acknowledged: 11,
          retained_credits: 4,
          reserved_credits: 6,
          terminal_attempts: 7,
          terminal_skipped_full: 8,
        },
      },
      {
        signal: 'logs', exports: 5, failures: 0, consecutive_failures: 0, failing: false,
        last_duration_ms: 15,
        collection: {
          permanent_metrics_dropped: 0,
          permanent_log_batches_dropped: 2,
          scheduled_attempts: 9,
          collect_failures: 0,
          best_effort_discarded_full: 0,
          best_effort_evicted: 0,
          required_snapshots_acknowledged: 9,
          retained_credits: 1,
          reserved_credits: 0,
          terminal_attempts: 0,
          terminal_skipped_full: 0,
        },
      },
      {
        signal: 'traces', exports: 0, failures: 0, consecutive_failures: 0, failing: false,
        last_duration_ms: 0,
      },
    ],
  };

  requests[0].reply(degradedPayload);
  await new Promise(setImmediate);

  // AC1 + AC5: #healthReasons rebuilt with links to exact tabs.
  const rb = getById('healthReasons');
  assert.equal(rb.style.display, '');
  const links = rb.children.filter(c => c.tagName === 'A');
  assert.deepEqual(
    links.map(a => ({href: a.getAttribute('href'), text: a.textContent})),
    [
      {href: '#collectors', text: 'collector "devices": 3 consecutive failures'},
      {href: '#config', text: 'component OTLP metrics export failing: 4 consecutive failures (timeout)'},
      {href: '#config', text: 'component admin: bind failed'},
      {href: '#inventory', text: 'component flow store "acme.example": configured but not open, so flow history is unavailable: disk full'},
    ],
  );

  // Re-applying identical health reasons must keep existing <a> node instances (no focus loss on poll).
  const firstLinkRef = links[0];
  browser.applyStatus(degradedPayload);
  assert.equal(rb.children.filter(c => c.tagName === 'A')[0], firstLinkRef);

  // AC2: following each link activates that tab and keeps ARIA, .active, roving tabindex, and URL hash in sync.
  for (const [idx, tabId] of [[0, 'collectors'], [1, 'config'], [3, 'inventory']]) {
    let prevented = false;
    rb.dispatch('click', {target: links[idx], preventDefault() { prevented = true; }});
    assert.equal(prevented, true, `click on #${tabId} link should preventDefault`);
    assert.equal(browser.location.hash, '#' + tabId);
    for (const btn of tabBtns) {
      const target = btn.getAttribute('data-target');
      const expected = target === tabId;
      assert.equal(btn.classList.has('active'), expected, `tab ${target} .active`);
      assert.equal(btn.getAttribute('aria-selected'), expected ? 'true' : 'false', `tab ${target} aria-selected`);
      assert.equal(btn.tabIndex, expected ? 0 : -1, `tab ${target} roving tabindex`);
    }
    for (const sec of sections) {
      const target = sec.getAttribute('data-tab');
      assert.equal(sec.classList.has('active'), target === tabId, `panel ${target} .active`);
    }
  }

  // AC2: hashchange (e.g. browser Back) also activates the matching tab.
  browser.location.hash = '#overview';
  browser.dispatch('hashchange', {});
  assert.equal(getById('tab-overview').getAttribute('aria-selected'), 'true');
  assert.equal(getById('tab-overview').tabIndex, 0);
  assert.equal(getById('tab-inventory').getAttribute('aria-selected'), 'false');
  assert.equal(getById('tab-inventory').tabIndex, -1);

  // AC3 + AC4 + AC5: #deliveryBody rebuilt with separate permanent loss columns and non-zero badges.
  const db = getById('deliveryBody');
  assert.equal(db.children.length, 3);
  for (const row of db.children) {
    assert.equal(row.children.length, 11, 'every delivery row must have 11 cells');
  }

  const metricsCells = db.children[0].children;
  assert.equal(metricsCells[8].textContent, '5 loss');
  assert.ok(metricsCells[8].children.some(c => c.tagName === 'SPAN' && c.classList.has('badge') && c.classList.has('err') && c.textContent === 'loss'));
  assert.equal(metricsCells[9].textContent, '0');
  assert.equal(metricsCells[9].children.filter(c => c.tagName === 'SPAN').length, 0);
  const rem = metricsCells[10].textContent;
  for (const want of [
    'scheduled 20', 'failures 1', 'discarded 2', 'evicted 3',
    'required ACKs 11', 'retained 4', 'reserved 6', 'terminal 7 / skipped-full 8',
  ]) {
    assert.ok(rem.includes(want), `collection summary missing ${want}: ${rem}`);
  }
  assert.ok(!rem.includes('permanent losses'), 'permanent losses should not be duplicated in collection summary');

  const logsCells = db.children[1].children;
  assert.equal(logsCells[8].textContent, '0');
  assert.equal(logsCells[8].children.filter(c => c.tagName === 'SPAN').length, 0);
  assert.equal(logsCells[9].textContent, '2 loss');
  assert.ok(logsCells[9].children.some(c => c.tagName === 'SPAN' && c.classList.has('badge') && c.classList.has('err') && c.textContent === 'loss'));

  const tracesCells = db.children[2].children;
  assert.equal(tracesCells[8].textContent, '—');
  assert.equal(tracesCells[9].textContent, '—');
  assert.equal(tracesCells[10].textContent, '—');

  // Healthy poll hides #healthReasons.
  browser.applyStatus({service: {uptime: '15s'}, health: 'healthy', health_reasons: []});
  assert.equal(rb.style.display, 'none');
  assert.equal(rb.children.length, 0);
}

run().catch(err => { console.error(err); process.exit(1); });
