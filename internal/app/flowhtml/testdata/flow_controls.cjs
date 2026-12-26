// Exercise flow view pause/resume, load-more retention, and identity-based
// focus preservation by running the rendered <script> blocks inside node:vm.
const assert = require('node:assert/strict');
const vm = require('node:vm');
const html = require('node:fs').readFileSync(0, 'utf8');

function createHarness() {
  const byId = new Map();
  const timers = new Set();
  const requests = [];
  let document;

  function makeElement(tagName) {
    const attrs = new Map();
    const listeners = new Map();
    let currentText = '';
    const el = {
      tagName: String(tagName || 'div').toUpperCase(),
      style: {},
      value: '',
      disabled: false,
      children: [],
      parentNode: null,
      isConnected: false,
      _writes: [],
      get firstChild() { return this.children[0] || null; },
      get textContent() {
        if (this.children.length === 0) return currentText;
        return this.children.map(c => c.textContent).join('');
      },
      set textContent(v) {
        this.children = [];
        currentText = v == null ? '' : String(v);
        this._writes.push(currentText);
      },
      get className() { return attrs.get('class') || ''; },
      set className(v) { attrs.set('class', String(v)); },
      classList: {
        add(...cls) {
          const cur = new Set((attrs.get('class') || '').split(/\s+/).filter(Boolean));
          for (const c of cls) cur.add(c);
          attrs.set('class', [...cur].join(' '));
        },
        remove(...cls) {
          const cur = new Set((attrs.get('class') || '').split(/\s+/).filter(Boolean));
          for (const c of cls) cur.delete(c);
          attrs.set('class', [...cur].join(' '));
        },
        toggle(c, force) {
          const cur = new Set((attrs.get('class') || '').split(/\s+/).filter(Boolean));
          const has = cur.has(c);
          const want = force === undefined ? !has : !!force;
          if (want) cur.add(c); else cur.delete(c);
          attrs.set('class', [...cur].join(' '));
          return want;
        },
      },
      setAttribute(name, val) {
        attrs.set(name, String(val));
        if (name === 'id') byId.set(String(val), this);
      },
      getAttribute(name) {
        return attrs.has(name) ? attrs.get(name) : null;
      },
      appendChild(child) {
        child.parentNode = this;
        this.children.push(child);
        setConnected(child, this.isConnected);
        return child;
      },
      removeChild(child) {
        const idx = this.children.indexOf(child);
        if (idx >= 0) this.children.splice(idx, 1);
        child.parentNode = null;
        setConnected(child, false);
        if (document.activeElement && !document.activeElement.isConnected) {
          document.activeElement = document.body;
        }
        return child;
      },
      addEventListener(name, fn) {
        if (!listeners.has(name)) listeners.set(name, []);
        listeners.get(name).push(fn);
      },
      removeEventListener(name, fn) {
        const list = listeners.get(name);
        if (!list) return;
        const idx = list.indexOf(fn);
        if (idx >= 0) list.splice(idx, 1);
      },
      dispatch(name, ev = {}) {
        ev.type = name;
        if (!ev.target) ev.target = this;
        let stopped = false;
        const origStop = ev.stopPropagation;
        ev.stopPropagation = () => { stopped = true; if (origStop) origStop(); };
        if (!ev.preventDefault) ev.preventDefault = () => {};
        const list = listeners.get(name) || [];
        for (const fn of [...list]) fn.call(this, ev);
        if (!stopped && this.parentNode && name === 'click') {
          this.parentNode.dispatch(name, ev);
        }
      },
      click(ev = {}) {
        this.dispatch('click', ev);
      },
      focus() {
        if (this.isConnected) document.activeElement = this;
      },
      closest(sel) {
        let cur = this;
        while (cur) {
          if (matches(cur, sel)) return cur;
          cur = cur.parentNode;
        }
        return null;
      },
      querySelectorAll(sel) {
        const out = [];
        walk(this, node => {
          if (node !== this && matches(node, sel)) out.push(node);
        });
        return out;
      },
      querySelector(sel) {
        return this.querySelectorAll(sel)[0] || null;
      },
      getBoundingClientRect() { return {width: 800, height: 400, left: 0, top: 0}; },
      viewBox: {baseVal: {width: 800, height: 400}},
    };
    return el;
  }

  function setConnected(node, connected) {
    node.isConnected = connected;
    for (const c of node.children || []) setConnected(c, connected);
  }

  function walk(node, fn) {
    for (const c of node.children || []) {
      fn(c);
      walk(c, fn);
    }
  }

  function matchesSimple(node, sel) {
    if (!node || typeof node.getAttribute !== 'function') return false;
    if (sel === '[data-focus-key]') return node.getAttribute('data-focus-key') !== null;
    if (sel === 'button') return node.tagName === 'BUTTON';
    if (sel === 'button.row-pick') {
      return node.tagName === 'BUTTON' && node.className.split(/\s+/).includes('row-pick');
    }
    if (sel.startsWith('#')) return node.getAttribute('id') === sel.slice(1);
    if (sel.startsWith('.')) return node.className.split(/\s+/).includes(sel.slice(1));
    return false;
  }

  function matches(node, sel) {
    const parts = sel.trim().split(/\s+/);
    if (parts.length === 1) return matchesSimple(node, parts[0]);
    if (!matchesSimple(node, parts[parts.length - 1])) return false;
    let cur = node.parentNode;
    for (let i = parts.length - 2; i >= 0; i--) {
      while (cur && !matchesSimple(cur, parts[i])) cur = cur.parentNode;
      if (!cur) return false;
      cur = cur.parentNode;
    }
    return true;
  }

  const root = makeElement('html');
  root.isConnected = true;
  const body = makeElement('body');
  root.appendChild(body);
  const skipLink = makeElement('a');
  skipLink.setAttribute('class', 'skip-link');
  skipLink.setAttribute('href', '#main');
  body.appendChild(skipLink);
  const mainEl = makeElement('main');
  mainEl.setAttribute('id', 'main');
  mainEl.setAttribute('tabindex', '-1');
  mainEl.scrollIntoView = () => {};
  body.appendChild(mainEl);

  const docListeners = new Map();
  document = {
    body,
    documentElement: root,
    activeElement: body,
    hidden: false,
    readyState: 'complete',
    getElementById(id) {
      if (!byId.has(id)) {
        const node = makeElement('div');
        node.setAttribute('id', id);
        body.appendChild(node);
      }
      return byId.get(id);
    },
    createElement(tag) { return makeElement(tag); },
    createElementNS(_ns, tag) { return makeElement(tag); },
    createDocumentFragment() { return makeElement('fragment'); },
    createTextNode(txt) { return {textContent: txt, children: []}; },
    querySelectorAll(sel) {
      const out = [];
      walk(root, node => { if (matches(node, sel)) out.push(node); });
      return out;
    },
    querySelector(sel) { return this.querySelectorAll(sel)[0] || null; },
    addEventListener(name, fn) {
      if (!docListeners.has(name)) docListeners.set(name, []);
      docListeners.get(name).push(fn);
    },
    dispatchEvent(name, ev) {
      for (const fn of docListeners.get(name) || []) fn(ev);
    },
  };

  // Seed key static elements from the template so selectors like #winSeg button
  // and #topSel / #filterType exist as realistic DOM nodes.
  for (const id of ['winSeg', 'matrixSeg']) {
    const seg = document.getElementById(id);
    if (id === 'winSeg') {
      for (const w of ['15m', '1h', '6h', '24h']) {
        const b = makeElement('button');
        b.setAttribute('data-win', w);
        b.setAttribute('aria-pressed', w === '1h' ? 'true' : 'false');
        seg.appendChild(b);
      }
    } else {
      for (const k of ['tag', 'user', 'os']) {
        const b = makeElement('button');
        b.setAttribute('data-kind', k);
        b.setAttribute('aria-pressed', k === 'tag' ? 'true' : 'false');
        seg.appendChild(b);
      }
    }
  }
  for (const id of ['filterDevice', 'filterAddr', 'filterService', 'filterIdentity']) {
    const inp = makeElement('input');
    inp.setAttribute('id', id);
    body.appendChild(inp);
  }
  for (const id of ['topSel', 'tnSel', 'filterType', 'filterVerdict', 'filterPath']) {
    const sel = makeElement('select');
    sel.setAttribute('id', id);
    body.appendChild(sel);
  }
  for (const id of ['liveBtn', 'nowBtn', 'refreshBtn', 'tlEarlier', 'tlZoomIn', 'tlLater', 'flowClear', 'flowLoadMore', 'matrixClear', 'themeToggle']) {
    const btn = makeElement('button');
    btn.setAttribute('id', id);
    body.appendChild(btn);
  }
  for (const [id, tag] of [['flowCount', 'span'], ['flowPageNote', 'p']]) {
    const m = html.match(new RegExp(`<${tag}\\b([^>]*\\bid="${id}"[^>]*)>`));
    assert.ok(m, `missing #${id} in rendered HTML`);
    const node = makeElement(tag);
    for (const [, k, v] of m[1].matchAll(/\b([a-z0-9-]+)="([^"]*)"/gi)) {
      node.setAttribute(k, v);
    }
    body.appendChild(node);
  }
  for (const id of ['exportCsv', 'exportJson']) {
    const a = makeElement('a');
    a.setAttribute('id', id);
    body.appendChild(a);
  }
  for (const [detId, listId] of [['policyMeanings', 'policyNotesList'], ['pathMeanings', 'pathNotesList']]) {
    const det = makeElement('details');
    det.setAttribute('id', detId);
    det.open = false;
    const sum = makeElement('summary');
    const dl = makeElement('dl');
    dl.setAttribute('id', listId);
    det.appendChild(sum);
    det.appendChild(dl);
    body.appendChild(det);
  }

  const browser = {
    document,
    URLSearchParams,
    AbortController,
    encodeURIComponent,
    location: {search: '', pathname: '/flows'},
    history: {
      replaceState(_s, _t, u) { const q = u.indexOf('?'); browser.location.search = q >= 0 ? u.slice(q) : ''; },
      pushState(_s, _t, u) { const q = u.indexOf('?'); browser.location.search = q >= 0 ? u.slice(q) : ''; },
    },
    matchMedia: () => ({matches: true}),
    getComputedStyle: () => ({getPropertyValue: () => ''}),
    requestAnimationFrame: () => 1,
    setTimeout(fn, ms) { const t = {fn, ms}; timers.add(t); return t; },
    clearTimeout(t) { timers.delete(t); },
    addEventListener(name, fn) { browser['on_' + name] = fn; },
    fetch(url, opts = {}) {
      return new Promise((resolve, reject) => {
        requests.push({
          url,
          signal: opts.signal,
          reject,
          reply: data => resolve({ok: true, status: 200, json: () => Promise.resolve(data)}),
        });
      });
    },
  };
  browser.window = browser;
  vm.createContext(browser);
  for (const [, script] of html.matchAll(/<script>([\s\S]*?)<\/script>/g)) {
    vm.runInContext(script, browser);
  }
  return {browser, document, timers, requests, get: id => document.getElementById(id)};
}

function makePayload({nodes, matrixTags, recent, nextCursor, verdicts, paths, derpRegions, policy}) {
  return {
    generated_at: '2026-12-24T12:00:00Z',
    retention: '6h0m0s',
    next_cursor: nextCursor || '',
    recent_matched: (recent || []).length + (nextCursor ? 2 : 0),
    recent_retained: 100,
    stats: {retained: 100, drops: 0},
    policy: policy || {available: false, rules: []},
    result: {
      window: {start: '2026-12-24T11:00:00Z', end: '2026-12-24T12:00:00Z'},
      totals: {tx_bytes: 1000, rx_bytes: 500, tx_packets: 10, rx_packets: 5},
      series: [],
      nodes: nodes || [],
      pairs: [],
      ports: [],
      traffic_types: [],
      transports: [],
      oses: [],
      users: [],
      tags: [],
      tag_matrix: matrixTags || [],
      user_matrix: [],
      verdicts: verdicts || [],
      paths: paths || [],
      derp_regions: derpRegions || [],
    },
    recent: recent || [],
  };
}

function nodeStat(name, tx, rx) {
  return {node: name, sent: {tx_bytes: tx, rx_bytes: 0, flows: 1}, received: {tx_bytes: 0, rx_bytes: rx, flows: 1}};
}

function tagCell(src, dst, tx) {
  return {src, dst, counts: {tx_bytes: tx, rx_bytes: 0, flows: 1}};
}

function flowRow(id, srcNode, dstNode) {
  return {
    time: '2026-12-24T11:59:00Z',
    src_node: srcNode,
    dst_node: dstNode,
    src_addr: '100.64.0.1',
    dst_addr: '100.64.0.2',
    dst_service: 'https',
    traffic_type: 'virtual',
    verdict: 'permitted',
    rule: 1,
    counts: {tx_bytes: id * 100, rx_bytes: 50},
  };
}

async function flush() {
  await new Promise(setImmediate);
}

async function testPauseResumeAndPinned() {
  const {browser, document, timers, requests, get} = createHarness();
  const basePayload = makePayload({
    nodes: [nodeStat('alpha', 500, 100), nodeStat('beta', 300, 50)],
    recent: [flowRow(1, 'alpha', 'beta'), flowRow(2, 'beta', 'alpha')],
    nextCursor: 'c1',
  });

  // Initial load fetches once and arms periodic timer.
  assert.equal(requests.length, 1);
  requests[0].reply(basePayload);
  await flush();
  assert.equal(get('liveBtn').getAttribute('aria-pressed'), 'true');
  assert.equal(get('liveBtn').textContent, '● live');
  assert.equal(get('nowBtn').style.display, 'none');
  assert.deepEqual([...timers].map(t => t.ms), [5000]);

  // Criterion 1: activating #liveBtn while unpinned pauses periodic polling.
  get('liveBtn').click();
  assert.equal(requests.length, 1, 'pausing must not fetch');
  assert.equal(get('liveBtn').getAttribute('aria-pressed'), 'false');
  assert.equal(get('liveBtn').textContent, '⏸ paused');
  assert.equal(get('nowBtn').style.display, 'none');
  assert.equal(timers.size, 0, 'pausing must stop periodic timer');
  assert.equal(new URLSearchParams(browser.location.search).has('paused'), false, 'pause state must not enter URL');

  // Criterion 2: visibilitychange while paused does not fetch or resume polling.
  document.hidden = true;
  document.dispatchEvent('visibilitychange');
  document.hidden = false;
  document.dispatchEvent('visibilitychange');
  assert.equal(requests.length, 1, 'visibilitychange while paused must not fetch');
  assert.equal(timers.size, 0, 'visibilitychange while paused must not arm timer');

  // Criterion 2: #refreshBtn while paused fetches once and stays paused.
  get('refreshBtn').click();
  assert.equal(requests.length, 2);
  requests[1].reply(basePayload);
  await flush();
  assert.equal(timers.size, 0);
  assert.equal(get('liveBtn').getAttribute('aria-pressed'), 'false');
  assert.equal(get('liveBtn').textContent, '⏸ paused');

  // Criterion 2: filter select and debounced text input while paused fetch once and stay paused.
  get('filterType').value = 'virtual';
  get('filterType').dispatch('change');
  assert.equal(requests.length, 3);
  assert.match(requests[2].url, /type=virtual/);
  requests[2].reply(basePayload);
  await flush();
  assert.equal(timers.size, 0);

  get('filterDevice').value = 'alpha';
  get('filterDevice').dispatch('input');
  assert.equal(timers.size, 1, 'only debounce timer should exist');
  const [debounceTimer] = timers;
  assert.equal(debounceTimer.ms, 300);
  timers.delete(debounceTimer);
  debounceTimer.fn();
  assert.equal(requests.length, 4);
  assert.match(requests[3].url, /device=alpha/);
  requests[3].reply(basePayload);
  await flush();
  assert.equal(timers.size, 0);
  assert.equal(get('liveBtn').textContent, '⏸ paused');

  // Criterion 2: window change while paused fetches once and stays paused.
  const win6h = get('winSeg').children.find(b => b.getAttribute('data-win') === '6h');
  assert.ok(win6h, 'missing 6h window button');
  win6h.click();
  assert.equal(requests.length, 5);
  assert.match(requests[4].url, /window=6h/);
  requests[4].reply(basePayload);
  await flush();
  assert.equal(timers.size, 0);
  assert.equal(get('liveBtn').getAttribute('aria-pressed'), 'false');
  assert.equal(get('liveBtn').textContent, '⏸ paused');

  // Criterion 2: top change while paused fetches once and stays paused.
  get('topSel').value = '50';
  get('topSel').dispatch('change');
  assert.equal(requests.length, 6);
  assert.match(requests[5].url, /top=50/);
  requests[5].reply(basePayload);
  await flush();
  assert.equal(timers.size, 0);
  assert.equal(get('liveBtn').textContent, '⏸ paused');

  // Criterion 4: load more rows while paused stay intact across interactions/visibility.
  get('flowLoadMore').click();
  assert.equal(requests.length, 7);
  assert.match(requests[6].url, /cursor=c1/);
  requests[6].reply({
    recent: [flowRow(3, 'alpha', 'gamma'), flowRow(4, 'gamma', 'alpha')],
    next_cursor: 'c2',
  });
  await flush();
  assert.equal(get('flowCount').textContent, '4 shown');
  assert.equal(browser.state.recentExtra.length, 2);

  // Client-side select/unselect while paused must not wipe recentExtra.
  get('tblNodes').querySelector('button.row-pick').click();
  assert.equal(browser.state.recentExtra.length, 2);
  get('tblNodes').querySelector('button.row-pick').click();
  assert.equal(get('flowCount').textContent, '4 shown');
  assert.equal(browser.state.recentExtra.length, 2);

  // Criterion 1: activating #liveBtn again resumes with an immediate fetch and clears recentExtra.
  get('liveBtn').click();
  assert.equal(get('liveBtn').getAttribute('aria-pressed'), 'true');
  assert.equal(get('liveBtn').textContent, '● live');
  assert.equal(requests.length, 8);
  requests[7].reply(basePayload);
  await flush();
  assert.equal(browser.state.recentExtra.length, 0);
  assert.equal(get('flowCount').textContent, '2 of 4 matched');
  assert.deepEqual([...timers].map(t => t.ms), [5000]);

  // Criterion 3: pause -> pin -> #liveBtn returns to live and clears paused state.
  get('liveBtn').click(); // pause
  assert.equal(timers.size, 0);
  get('tlEarlier').click(); // pin
  assert.equal(get('liveBtn').getAttribute('aria-pressed'), 'false');
  assert.equal(get('liveBtn').textContent, '⏸ pinned');
  assert.equal(get('nowBtn').style.display, '');
  assert.equal(get('tlLater').disabled, false);
  assert.equal(requests.length, 9);
  requests[8].reply(basePayload);
  await flush();
  assert.equal(timers.size, 0);

  get('liveBtn').click(); // unpin via #liveBtn
  assert.equal(get('liveBtn').getAttribute('aria-pressed'), 'true');
  assert.equal(get('liveBtn').textContent, '● live');
  assert.equal(get('nowBtn').style.display, 'none');
  assert.equal(get('tlLater').disabled, true);
  assert.equal(requests.length, 10);
  requests[9].reply(basePayload);
  await flush();
  assert.deepEqual([...timers].map(t => t.ms), [5000], 'unpinning via #liveBtn must clear paused state');

  // Criterion 3: pause -> pin -> #nowBtn returns to live and clears paused state.
  get('liveBtn').click(); // pause
  get('tlEarlier').click(); // pin
  requests[10].reply(basePayload);
  await flush();
  get('nowBtn').click(); // jump to now
  assert.equal(get('liveBtn').getAttribute('aria-pressed'), 'true');
  assert.equal(get('liveBtn').textContent, '● live');
  assert.equal(get('nowBtn').style.display, 'none');
  assert.equal(requests.length, 12);
  requests[11].reply(basePayload);
  await flush();
  assert.deepEqual([...timers].map(t => t.ms), [5000], 'unpinning via #nowBtn must clear paused state');
}

async function testFocusPreservation() {
  const {browser, document, requests, get} = createHarness();
  const payload1 = makePayload({
    nodes: [nodeStat('alpha', 900, 100), nodeStat('beta', 500, 100), nodeStat('gamma', 100, 100)],
    matrixTags: [tagCell('tag:a', 'tag:b', 900), tagCell('tag:c', 'tag:d', 300)],
  });
  const payloadReordered = makePayload({
    nodes: [nodeStat('gamma', 1200, 100), nodeStat('alpha', 800, 100), nodeStat('beta', 200, 100)],
    matrixTags: [tagCell('tag:c', 'tag:d', 1200), tagCell('tag:a', 'tag:b', 400)],
  });
  const payloadBetaGone = makePayload({
    nodes: [nodeStat('gamma', 1200, 100), nodeStat('alpha', 800, 100)],
    matrixTags: [tagCell('tag:a', 'tag:b', 400)],
  });

  requests[0].reply(payload1);
  await flush();

  // 1. Topology node focus preserved across refresh + reorder, and lost gracefully when gone.
  const topoNodes1 = get('topo').querySelectorAll('.node');
  assert.equal(topoNodes1.length, 3);
  const topoBeta1 = topoNodes1.find(n => n.getAttribute('data-focus-key') === 'topo:beta');
  assert.ok(topoBeta1);
  topoBeta1.focus();
  assert.equal(document.activeElement, topoBeta1);

  // Activate topology node via Enter keydown.
  topoBeta1.dispatch('keydown', {key: 'Enter'});
  assert.equal(browser.state.selected, 'beta');
  assert.equal(document.activeElement.getAttribute('data-focus-key'), 'topo:beta');
  // Deselect so all nodes show on refresh.
  topoBeta1.dispatch('keydown', {key: 'Enter'});
  assert.equal(browser.state.selected, null);

  get('refreshBtn').click();
  requests[1].reply(payloadReordered);
  await flush();
  assert.equal(document.activeElement.getAttribute('data-focus-key'), 'topo:beta');
  assert.notEqual(document.activeElement, topoBeta1, 'must focus newly rendered SVG node');
  assert.equal(document.activeElement.parentNode.parentNode, get('topo'));

  get('refreshBtn').click();
  requests[2].reply(payloadBetaGone);
  await flush();
  assert.equal(document.activeElement, document.body, 'gone topology node should not steal focus');

  // 2. #tblNodes button.row-pick focus preserved across activation and refresh + reorder.
  get('refreshBtn').click();
  requests[3].reply(payload1);
  await flush();
  const rowButtons1 = get('tblNodes').querySelectorAll('button.row-pick');
  assert.equal(rowButtons1.length, 3);
  const rowBeta1 = rowButtons1[1];
  assert.equal(rowBeta1.getAttribute('data-focus-key'), 'node:beta');
  rowBeta1.focus();

  // Activate row button -> filters to beta only, button recreated at index 0.
  rowBeta1.click();
  assert.equal(browser.state.selected, 'beta');
  assert.equal(document.activeElement.getAttribute('data-focus-key'), 'node:beta');
  assert.equal(document.activeElement.getAttribute('aria-pressed'), 'true');
  assert.notEqual(document.activeElement, rowBeta1);

  // Activate again -> unfilters, beta returns to index 1, focus stays on beta (not index 0 alpha).
  document.activeElement.click();
  assert.equal(browser.state.selected, null);
  assert.equal(document.activeElement.getAttribute('data-focus-key'), 'node:beta');
  assert.equal(document.activeElement.getAttribute('aria-pressed'), 'false');

  // Refresh where beta moves to index 2 -> focus follows beta by identity.
  get('refreshBtn').click();
  requests[4].reply(payloadReordered);
  await flush();
  const rowButtonsReordered = get('tblNodes').querySelectorAll('button.row-pick');
  assert.equal(rowButtonsReordered[2].getAttribute('data-focus-key'), 'node:beta');
  assert.equal(document.activeElement, rowButtonsReordered[2]);

  // Refresh where beta is gone -> do nothing special.
  get('refreshBtn').click();
  requests[5].reply(payloadBetaGone);
  await flush();
  assert.equal(document.activeElement, document.body);

  // 3. Matrix cell focus preserved across activation and refresh + reorder.
  get('refreshBtn').click();
  requests[6].reply(payload1);
  await flush();
  const cells1 = get('matrix').querySelectorAll('.cell');
  const cellCD1 = cells1.find(c => c.getAttribute('data-focus-key') === 'cell:tag:tag%3Ac:tag%3Ad');
  assert.ok(cellCD1, 'missing tag:c -> tag:d matrix cell');
  cellCD1.focus();

  // Activate via Enter -> pickCell rebuilds #matrix.
  cellCD1.dispatch('keydown', {key: 'Enter'});
  assert.deepEqual({src: browser.state.cell.src, dst: browser.state.cell.dst}, {src: 'tag:c', dst: 'tag:d'});
  assert.equal(document.activeElement.getAttribute('data-focus-key'), 'cell:tag:tag%3Ac:tag%3Ad');
  assert.equal(document.activeElement.getAttribute('aria-pressed'), 'true');
  assert.notEqual(document.activeElement, cellCD1);

  // Refresh where tag:c -> tag:d reorders -> focus stays on tag:c -> tag:d.
  get('refreshBtn').click();
  requests[7].reply(payloadReordered);
  await flush();
  assert.equal(document.activeElement.getAttribute('data-focus-key'), 'cell:tag:tag%3Ac:tag%3Ad');

  // Refresh where tag:c -> tag:d is gone -> do nothing special.
  get('refreshBtn').click();
  requests[8].reply(payloadBetaGone);
  await flush();
  assert.equal(document.activeElement, document.body);
}

function textOf(node) {
  if (!node) return '';
  if (typeof node.textContent === 'string' && (!node.children || node.children.length === 0)) {
    return node.textContent;
  }
  return (node.children || []).map(textOf).join('');
}

async function testLegendAccessibilityAndDetailsPersistence() {
  const {requests, get} = createHarness();
  const payload1 = makePayload({
    policy: {available: true, rules: [{index: 1, kind: 'allow', source: 'tag:a -> tag:b:*'}]},
    verdicts: [
      {label: 'permitted', counts: {flows: 8}},
      {label: 'permitted_reverse', counts: {flows: 2}},
    ],
    paths: [
      {label: 'direct_ipv4', counts: {flows: 10}},
      {label: 'derp', counts: {flows: 3}},
    ],
    derpRegions: [
      {label: '8', counts: {flows: 3, tx_bytes: 2048, rx_bytes: 1024}},
    ],
  });
  const payload2 = makePayload({
    policy: {available: true, rules: [{index: 1, kind: 'allow', source: 'tag:a -> tag:b:*'}]},
    verdicts: [
      {label: 'permitted', counts: {flows: 12}},
      {label: 'no_rule', counts: {flows: 1}},
    ],
    paths: [
      {label: 'direct_ipv6', counts: {flows: 7}},
      {label: 'derp', counts: {flows: 5}},
    ],
    derpRegions: [
      {label: '12', counts: {flows: 5, tx_bytes: 4096, rx_bytes: 1024}},
    ],
  });

  // 1. Legend notes are populated on init inside <details>, outside replaced DOM.
  const policyTextBefore = textOf(get('policyNotesList'));
  assert.match(policyTextBefore, /A rule covers this in the direction it was observed\./);
  assert.match(policyTextBefore, /Never a finding\./);
  const pathTextBefore = textOf(get('pathNotesList'));
  assert.match(pathTextBefore, /reached each other directly over IPv4/);
  assert.match(pathTextBefore, /went through a DERP relay/);

  requests[0].reply(payload1);
  await flush();

  // 2. Legend items and DERP regions expose no hover-only title tooltips; DERP bytes are visible.
  for (const item of get('policyLegend').children) {
    assert.equal(item.getAttribute('title'), null, 'policy legend item must not rely on title tooltip');
  }
  for (const item of get('pathLegend').children) {
    assert.equal(item.getAttribute('title'), null, 'path legend item must not rely on title tooltip');
  }
  assert.equal(get('derpRegions').children.length, 1);
  assert.equal(get('derpRegions').children[0].getAttribute('title'), null, 'DERP region must not hide bytes in title tooltip');
  assert.equal(textOf(get('derpRegions').children[0]), '3 via region 8 (3.00 KiB)');

  // 3. Opening <details> survives a live poll/refresh render().
  get('policyMeanings').open = true;
  get('pathMeanings').open = true;
  get('refreshBtn').click();
  requests[1].reply(payload2);
  await flush();

  assert.equal(get('policyMeanings').open, true, 'policy <details> must remain open after render()');
  assert.equal(get('pathMeanings').open, true, 'path <details> must remain open after render()');
  assert.equal(textOf(get('policyNotesList')), policyTextBefore);
  assert.equal(textOf(get('pathNotesList')), pathTextBefore);
  assert.equal(textOf(get('derpRegions').children[0]), '5 via region 12 (5.00 KiB)');
}

async function testSkipLinkAndPoliteLiveRegionGuard() {
  const {document, requests, get} = createHarness();
  const skipLink = document.querySelector('.skip-link');
  const mainEl = get('main');
  assert.ok(skipLink, 'expected .skip-link');
  assert.equal(mainEl.getAttribute('tabindex'), '-1');

  // AC1: skip link moves focus to #main.
  let prevented = false;
  skipLink.click({preventDefault() { prevented = true; }});
  assert.equal(prevented, true);
  assert.equal(document.activeElement, mainEl);

  // AC6: #flowCount and #flowPageNote have polite live-region attributes and skip redundant textContent writes.
  const flowCount = get('flowCount');
  const flowPageNote = get('flowPageNote');
  assert.equal(flowCount.getAttribute('role'), 'status');
  assert.equal(flowCount.getAttribute('aria-live'), 'polite');
  assert.equal(flowPageNote.getAttribute('role'), 'status');
  assert.equal(flowPageNote.getAttribute('aria-live'), 'polite');

  const p1 = makePayload({recent: [flowRow(1, 'alpha', 'beta')], recentMatched: 3, nextCursor: 'c1'});
  requests[0].reply(p1);
  await flush();
  assert.deepEqual(flowCount._writes, ['1 of 3 matched']);
  assert.deepEqual(flowPageNote._writes, ['2 more match the current filters — use load more.']);

  // Second refresh with identical text must NOT rewrite textContent on either live region.
  get('refreshBtn').click();
  requests[1].reply(p1);
  await flush();
  assert.deepEqual(flowCount._writes, ['1 of 3 matched']);
  assert.deepEqual(flowPageNote._writes, ['2 more match the current filters — use load more.']);

  // Changed counts/note writes the new text once.
  const p2 = makePayload({recent: [flowRow(1, 'alpha', 'beta'), flowRow(2, 'beta', 'gamma')], recentMatched: 2});
  get('refreshBtn').click();
  requests[2].reply(p2);
  await flush();
  assert.deepEqual(flowCount._writes, ['1 of 3 matched', '2 shown']);
  assert.deepEqual(flowPageNote._writes, ['2 more match the current filters — use load more.', '']);
}

async function testTopologyTooltipEscape() {
  const {document, requests, get} = createHarness();
  const payload = makePayload({nodes: [nodeStat('alpha', 500, 100), nodeStat('beta', 300, 50)]});
  payload.result.pairs.push({src: 'alpha', dst: 'beta', traffic_type: 'virtual', counts: {tx_bytes: 500, flows: 1}});
  requests[0].reply(payload);
  await flush();
  const tip = get('tip');
  for (const [selector, text] of [['.node', 'alpha\nsent'], ['.edge', 'alpha → beta']]) {
    const trigger = get('topo').querySelector(selector);
    assert.ok(trigger, `live response should draw a topology ${selector}`);
    const point = {target: trigger, clientX: 100, clientY: 100};
    trigger.dispatch('mouseenter', point);
    document.dispatchEvent('mousemove', point);
    assert.ok(tip.textContent.startsWith(text));
    assert.equal(tip.style.display, 'block');
    document.dispatchEvent('keydown', {key: 'Escape'});
    assert.equal(tip.style.display, 'none', `Escape must dismiss the topology ${selector} tooltip`);
    document.dispatchEvent('mousemove', {...point, clientX: 102});
    assert.equal(tip.style.display, 'none', 'movement within the topology target must not undo Escape');
    const away = {target: document.body, clientX: 60, clientY: 60};
    trigger.dispatch('mouseleave', {relatedTarget: away.target});
    document.dispatchEvent('mousemove', away);
    trigger.dispatch('mouseenter', point);
    document.dispatchEvent('mousemove', point);
    assert.equal(tip.style.display, 'block', 'returning to a topology target must reopen the tooltip');
    trigger.dispatch('mouseleave', {relatedTarget: away.target});
    document.dispatchEvent('mousemove', away);
  }
}

const check = process.argv[2] === 'tooltip-escape' ? testTopologyTooltipEscape() : Promise.all([
  testPauseResumeAndPinned(),
  testFocusPreservation(),
  testLegendAccessibilityAndDetailsPersistence(),
  testSkipLinkAndPoliteLiveRegionGuard(),
]);
check.catch(err => {
  console.error(err);
  process.exit(1);
});
