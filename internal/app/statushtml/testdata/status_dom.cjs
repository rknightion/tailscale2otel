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
    offsetWidth: 80,
    tabIndex: -1,
    _text: '',
    _writes: [],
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
      this._writes.push(this._text);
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

  // Seed #healthReasons, .skip-link, #main, #tabs, #refreshNow, #rdnsPurgeMsg from rendered HTML.
  const hrMatch = html.match(/<div class="reasons" id="healthReasons"([^>]*)>/);
  assert.ok(hrMatch, 'missing #healthReasons element');
  byId.set('healthReasons', makeElement('div', parseAttrs('class="reasons" id="healthReasons"' + hrMatch[1])));

  const skipMatch = html.match(/<a class="skip-link"([^>]*)>/);
  assert.ok(skipMatch, 'missing .skip-link element');
  const skipLinkEl = makeElement('a', parseAttrs('class="skip-link"' + skipMatch[1]));

  const mainMatch = html.match(/<main\s+([^>]*)>/);
  assert.ok(mainMatch, 'missing <main> element');
  const mainEl = makeElement('main', parseAttrs(mainMatch[1]));
  byId.set('main', mainEl);

  const navMatch = html.match(/<nav\s+([^>]*)>/);
  assert.ok(navMatch, 'missing <nav> landmark');
  const navAttrs = parseAttrs(navMatch[1]);
  assert.ok(navAttrs['aria-label'], '<nav> must have aria-label');
  assert.notEqual(navAttrs['role'], 'tablist', '<nav> must not have role="tablist"');

  const tabsMatch = html.match(/<div class="tabs" id="tabs"([^>]*)>/);
  assert.ok(tabsMatch, 'missing #tabs tablist inside <nav>');
  byId.set('tabs', makeElement('div', parseAttrs('class="tabs" id="tabs"' + tabsMatch[1])));

  const rnMatch = html.match(/<button\b([^>]*\bid="refreshNow"[^>]*)>/);
  assert.ok(rnMatch, 'missing <button id="refreshNow">');
  byId.set('refreshNow', makeElement('button', parseAttrs(rnMatch[1])));

  const rdnsMatch = html.match(/<span\b([^>]*\bid="rdnsPurgeMsg"[^>]*)>/);
  assert.ok(rdnsMatch, 'missing #rdnsPurgeMsg');
  byId.set('rdnsPurgeMsg', makeElement('span', parseAttrs(rdnsMatch[1])));

  const chartMarkup = html.match(/<svg\b([^>]*\bid="chGoroutines"[^>]*)><\/svg><div class="chart-tip"><\/div>/);
  assert.ok(chartMarkup, 'missing goroutine chart and readout');
  const chart = makeElement('svg', parseAttrs(chartMarkup[1]));
  const chartWrap = makeElement('div');
  const tip = makeElement('div', {class: 'chart-tip'});
  chartWrap.appendChild(chart);
  chartWrap.appendChild(tip);
  chartWrap.querySelector = sel => sel === '.chart-tip' ? tip : null;
  byId.set('chGoroutines', chart);

  const requests = [];
  const document = {
    ...makeElement('document'),
    activeElement: null,
    documentElement: makeElement('html'),
    getElementById: getById,
    querySelector(sel) {
      if (sel === '.skip-link') return skipLinkEl;
      return this.querySelectorAll(sel)[0] || null;
    },
    querySelectorAll(sel) {
      if (sel === 'section[data-tab]') return sections;
      if (sel === '#tabs .tab-btn') return tabBtns;
      return [];
    },
    createElement: tag => makeElement(tag),
    createElementNS: (_ns, tag) => makeElement(tag),
    createTextNode: txt => makeElement('#text', null),
  };
  const focusableAttach = el => {
    el.focus = function() { document.activeElement = this; };
    el.scrollIntoView = function() {};
  };
  focusableAttach(mainEl);
  for (const btn of tabBtns) focusableAttach(btn);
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
    confirm: () => true,
    fetch(url, opts) {
      const signal = opts && opts.signal;
      return new Promise((resolve, reject) => {
        requests.push({url, opts, signal, reject, reply: data => resolve({ok: true, json: () => data})});
      });
    },
  };
  browser.window = browser;

  vm.createContext(browser);
  for (const [, script] of html.matchAll(/<script>([\s\S]*?)<\/script>/g)) {
    vm.runInContext(script, browser);
  }

  if (process.argv[2] === 'tooltip-escape') {
    requests[0].reply({runtime: {goroutines_series: [10, 20, 30]}});
    await new Promise(setImmediate);
    const plot = chart.children.find(c => c.tagName === 'RECT');
    assert.ok(plot, 'live response should draw the chart plot');
    const move = {target: plot, clientX: 218, clientY: 80};
    plot.dispatch('mousemove', move);
    assert.equal(tip.textContent, 'goroutines 20');
    assert.equal(tip.style.display, 'block');
    document.dispatch('keydown', {key: 'Escape'});
    assert.equal(tip.style.display, 'none', 'Escape must dismiss the chart readout');
    plot.dispatch('mousemove', {...move, clientX: 225});
    assert.equal(tip.style.display, 'none', 'movement within the plot must not undo Escape');
    chartWrap.dispatch('mouseleave', {relatedTarget: null});
    plot.dispatch('mousemove', move);
    assert.equal(tip.style.display, 'block', 'returning to the plot must reopen the readout');
    return;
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

  // AC2: keyboard tab navigation (ArrowRight, ArrowLeft, End, Home) keeps focus, aria-selected, tabindex, and hash in sync.
  const tabsEl = getById('tabs');
  assert.equal(tabsEl.getAttribute('role'), 'tablist');
  getById('tab-overview').focus();
  tabsEl.dispatch('keydown', {key: 'ArrowRight', preventDefault() {}});
  assert.equal(document.activeElement, getById('tab-collectors'));
  assert.equal(browser.location.hash, '#collectors');
  assert.equal(getById('tab-collectors').getAttribute('aria-selected'), 'true');
  assert.equal(getById('tab-collectors').tabIndex, 0);
  tabsEl.dispatch('keydown', {key: 'End', preventDefault() {}});
  assert.equal(document.activeElement, getById('tab-config'));
  assert.equal(browser.location.hash, '#config');
  tabsEl.dispatch('keydown', {key: 'ArrowLeft', preventDefault() {}});
  assert.equal(document.activeElement, getById('tab-inventory'));
  assert.equal(browser.location.hash, '#inventory');
  tabsEl.dispatch('keydown', {key: 'Home', preventDefault() {}});
  assert.equal(document.activeElement, getById('tab-overview'));
  assert.equal(browser.location.hash, '#overview');

  // AC1: skip link focuses #main (tabindex="-1") cleanly without clobbering the active #tab hash.
  getById('tab-collectors').dispatch('click', {});
  assert.equal(browser.location.hash, '#collectors');
  let skipPrevented = false;
  skipLinkEl.dispatch('click', {preventDefault() { skipPrevented = true; }});
  assert.equal(skipPrevented, true);
  assert.equal(mainEl.tabIndex, -1);
  assert.equal(document.activeElement, mainEl);
  assert.equal(browser.location.hash, '#collectors');

  // AC3: #refreshNow is a <button type="button"> and triggers statusPoller.kick().
  const refreshBtn = getById('refreshNow');
  assert.equal(refreshBtn.tagName, 'BUTTON');
  assert.equal(refreshBtn.getAttribute('type'), 'button');
  assert.equal(refreshBtn.getAttribute('href'), null);
  const beforeKick = requests.length;
  refreshBtn.dispatch('click', {});
  assert.equal(requests.length, beforeKick + 1);
  assert.equal(requests[beforeKick].url, '/api/status.json');
  requests[beforeKick].reply({service: {uptime: '16s'}, health: 'healthy', health_reasons: []});
  await new Promise(setImmediate);

  // AC6: #rdnsPurgeMsg is a polite live region and does not rewrite unchanged text.
  const purgeMsg = getById('rdnsPurgeMsg');
  assert.equal(purgeMsg.getAttribute('role'), 'status');
  assert.equal(purgeMsg.getAttribute('aria-live'), 'polite');
  purgeMsg._writes.length = 0;

  const purgeBtn = getById('rdnsPurgeBtn');
  purgeBtn.dispatch('click', {});
  const p1 = requests[requests.length - 1];
  assert.equal(p1.url, '/api/rdns/purge');
  p1.reply({purged: 3});
  await new Promise(setImmediate);
  requests[requests.length - 1].reply({service: {uptime: '17s'}, health: 'healthy', health_reasons: []});
  await new Promise(setImmediate);
  assert.deepEqual(purgeMsg._writes, ['purged 3 entries']);

  // Second purge with identical count must NOT rewrite textContent.
  purgeBtn.dispatch('click', {});
  const p2 = requests[requests.length - 1];
  p2.reply({purged: 3});
  await new Promise(setImmediate);
  requests[requests.length - 1].reply({service: {uptime: '18s'}, health: 'healthy', health_reasons: []});
  await new Promise(setImmediate);
  assert.deepEqual(purgeMsg._writes, ['purged 3 entries']);

  // Changed purge count updates textContent once.
  purgeBtn.dispatch('click', {});
  requests[requests.length - 1].reply({purged: 1});
  await new Promise(setImmediate);
  requests[requests.length - 1].reply({service: {uptime: '19s'}, health: 'healthy', health_reasons: []});
  await new Promise(setImmediate);
  assert.deepEqual(purgeMsg._writes, ['purged 3 entries', 'purged 1 entry']);
}

run().catch(err => { console.error(err); process.exit(1); });
