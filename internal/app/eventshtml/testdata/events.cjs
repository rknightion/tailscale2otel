// Execute rendered eventshtml scripts without a browser or network. Only the
// DOM, clock and fetch are fakes; the template markup, controls, query builder,
// poller and announcement logic are real.
const assert = require('node:assert/strict');
const vm = require('node:vm');
const html = require('node:fs').readFileSync(0, 'utf8');
const mode = process.argv[2];

function makeElement(attrs = {}, text = '') {
  const attrMap = new Map(Object.entries(attrs));
  const writes = [];
  let currentText = text;
  const el = {
    style: {},
    value: '',
    checked: false,
    className: '',
    innerHTML: '',
    classList: {
      _set: new Set(),
      add(...cs){ cs.forEach(c => this._set.add(c)); },
      remove(...cs){ cs.forEach(c => this._set.delete(c)); },
      contains(c){ return this._set.has(c); },
      toggle(c){ if (this._set.has(c)) this._set.delete(c); else this._set.add(c); },
    },
    appendChild(child){ return child; },
    setAttribute(k, v){ attrMap.set(String(k), String(v)); },
    getAttribute(k){ return attrMap.has(String(k)) ? attrMap.get(String(k)) : null; },
    addEventListener(name, fn) { this[name] = fn; },
    _writes: writes,
  };
  Object.defineProperty(el, 'textContent', {
    get() { return currentText; },
    set(v) {
      currentText = v == null ? '' : String(v);
      writes.push(currentText);
    },
  });
  return el;
}

function buildDom(markup) {
  const nodes = new Map();
  const bodyOnly = markup.replace(/<script[\s\S]*?<\/script>/g, '');
  for (const [, , attrText] of bodyOnly.matchAll(/<([a-z0-9]+)\b([^>]*)>/gi)) {
    const attrs = {};
    for (const [, k, v] of attrText.matchAll(/\b([a-z0-9-]+)="([^"]*)"/gi)) {
      attrs[k] = v;
    }
    if (attrs.id) {
      nodes.set(attrs.id, makeElement(attrs));
    }
  }
  return nodes;
}

function setupRuntime(markup) {
  const nodes = buildDom(markup);
  const skipLink = makeElement({class: 'skip-link', href: '#main'});
  const timers = new Set();
  const requests = [];
  const document = {
    ...makeElement(),
    activeElement: null,
    hidden: false,
    documentElement: makeElement(),
    getElementById: id => (nodes.has(id) ? nodes.get(id) : null),
    querySelector: sel => (sel === '.skip-link' ? skipLink : null),
    querySelectorAll: () => [],
    createElement: () => makeElement(),
    createElementNS: () => makeElement(),
    createDocumentFragment: () => makeElement(),
    createTextNode: text => makeElement({}, text),
  };
  const mainEl = nodes.get('main');
  if (mainEl) {
    mainEl.focus = function() { document.activeElement = this; };
    mainEl.scrollIntoView = function() {};
  }
  const historyCalls = [];
  const browser = {
    ...makeElement(),
    document,
    URLSearchParams,
    AbortController,
    location: {search: '', pathname: '/events'},
    history: {
      replaceState(...args){ historyCalls.push(['replaceState', ...args]); },
      pushState(...args){ historyCalls.push(['pushState', ...args]); },
    },
    clearTimeout: timer => timers.delete(timer),
    setTimeout(fn, ms) { const timer = {fn, ms}; timers.add(timer); return timer; },
    fetch(url, {signal}) {
      return new Promise((resolve, reject) => {
        requests.push({
          url,
          signal,
          reject,
          reply: data => resolve({ok: true, json: () => data}),
        });
      });
    },
  };
  browser.window = browser;
  vm.createContext(browser);
  for (const [, script] of markup.matchAll(/<script>([\s\S]*?)<\/script>/g)) {
    vm.runInContext(script, browser);
  }
  return {nodes, skipLink, timers, requests, document, browser, historyCalls};
}

function payload(matched, rows = []) {
  return {
    stats: {retained: matched, capacity: 100, recorded: matched, evicted: 0},
    rows,
    matched,
    truncated: false,
  };
}

function pollTimers(timers) {
  return [...timers].filter(t => t.ms !== 10000);
}

async function testLivePage() {
  const {nodes, skipLink, timers, requests, document, browser, historyCalls} = setupRuntime(html);
  const pauseBtn = nodes.get('pauseBtn');
  const refreshBtn = nodes.get('refreshBtn');
  const loadingState = nodes.get('loadingState');
  const filterStatus = nodes.get('filterStatus');
  const statMatched = nodes.get('statMatched');
  const errBanner = nodes.get('errBanner');
  assert.ok(pauseBtn, 'expected #pauseBtn when RefreshMs > 0');
  assert.ok(refreshBtn, 'expected #refreshBtn in header');
  assert.ok(loadingState, 'expected #loadingState');
  assert.ok(filterStatus, 'expected #filterStatus live region');
  assert.equal(filterStatus.getAttribute('role'), 'status');
  assert.equal(filterStatus.getAttribute('aria-live'), 'polite');

  // AC1: skip link moves focus to <main id="main" tabindex="-1">.
  const mainEl = nodes.get('main');
  assert.ok(mainEl, 'expected #main landmark');
  assert.equal(mainEl.getAttribute('tabindex'), '-1');
  let skipPrevented = false;
  skipLink.click({preventDefault(){ skipPrevented = true; }});
  assert.equal(skipPrevented, true);
  assert.equal(document.activeElement, mainEl);

  // 1. Initial load shows loading message until first response, fetches once,
  // schedules periodic refresh, and does NOT announce.
  assert.notEqual(loadingState.style.display, 'none');
  assert.equal(requests.length, 1);
  requests[0].reply(payload(3));
  await new Promise(setImmediate);
  assert.equal(loadingState.style.display, 'none');
  assert.equal(loadingState.textContent, '');
  assert.equal(statMatched.textContent, '3');
  assert.deepEqual(filterStatus._writes, []);
  assert.deepEqual(pollTimers(timers).map(t => t.ms), [5000]);

  // 2. Unapplied edits in filter inputs do NOT affect periodic refreshes or manual refresh.
  nodes.get('fActor').value = 'draft';
  pollTimers(timers)[0].fn();
  assert.equal(requests.length, 2);
  assert.equal(requests[1].url, '/api/events.json');
  requests[1].reply(payload(7));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '7');
  assert.deepEqual(filterStatus._writes, []);
  assert.deepEqual(pollTimers(timers).map(t => t.ms), [5000]);

  // Manual header refresh while live also uses applied (still empty) filters, without announcing.
  refreshBtn.click();
  assert.equal(requests.length, 3);
  assert.equal(requests[2].url, '/api/events.json');
  requests[2].reply(payload(8));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '8');
  assert.deepEqual(filterStatus._writes, []);
  nodes.get('fActor').value = '';

  // 3. Pause stops periodic refresh and offers the Resume action.
  pauseBtn.click();
  assert.equal(pauseBtn.textContent, 'Resume');
  assert.equal(pauseBtn.getAttribute('aria-pressed'), null, 'Resume must not expose a pressed state');
  assert.equal(pollTimers(timers).length, 0);

  // Returning to the tab while paused does NOT resume polling or fetch.
  document.hidden = true;
  document.visibilitychange();
  document.hidden = false;
  document.visibilitychange();
  assert.equal(requests.length, 3);
  assert.equal(pollTimers(timers).length, 0);

  // 4. While paused, #btnApply snapshots filters, fetches once, announces once, and stays paused.
  nodes.get('fSource').value = 'audit';
  nodes.get('btnApply').click();
  assert.equal(requests.length, 4);
  assert.match(requests[3].url, /source=audit/);
  requests[3].reply(payload(1));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '1');
  assert.deepEqual(filterStatus._writes, ['', '1 event matches']);
  assert.equal(pollTimers(timers).length, 0);

  // Unapplied edit after an apply still does not leak into manual #refreshBtn while paused;
  // #refreshBtn fetches immediately with last applied filters and stays paused.
  filterStatus._writes.length = 0;
  nodes.get('fActor').value = 'unapplied';
  refreshBtn.click();
  assert.equal(requests.length, 5);
  assert.equal(requests[4].url, '/api/events.json?source=audit');
  requests[4].reply(payload(6));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '6');
  assert.deepEqual(filterStatus._writes, []);
  assert.equal(pollTimers(timers).length, 0);

  // Another visibilitychange while paused still stays paused.
  document.hidden = true;
  document.visibilitychange();
  document.hidden = false;
  document.visibilitychange();
  assert.equal(requests.length, 5);
  assert.equal(pollTimers(timers).length, 0);

  // 4b. Pressing Enter in any filter field applies without reloading, announces via applyFilterPoll,
  // and stays paused when paused. Non-Enter keys and IME composition are ignored.
  nodes.get('fActor').value = '';
  let prevented = 0;
  nodes.get('fActor').keydown({key: 'a', preventDefault(){ prevented++; }});
  nodes.get('fActor').keydown({key: 'Enter', isComposing: true, preventDefault(){ prevented++; }});
  assert.equal(requests.length, 5);
  assert.equal(prevented, 0);

  for (const [id, prop, val, queryRe] of [
    ['fSource', 'value', 'webhook', /source=webhook/],
    ['fSeverity', 'value', 'warn', /severity=warn/],
    ['fActor', 'value', 'alice', /actor=alice/],
    ['fAction', 'value', 'create', /action=create/],
    ['fTarget', 'value', 'node-1', /target=node-1/],
    ['fType', 'value', 'nodeCreated', /type=nodeCreated/],
    ['fErrors', 'checked', true, /errors=1/],
  ]) {
    filterStatus._writes.length = 0;
    nodes.get(id)[prop] = val;
    let calls = 0;
    nodes.get(id).keydown({key: 'Enter', preventDefault(){ calls++; }});
    assert.equal(calls, 1, `expected preventDefault on Enter in ${id}`);
    const req = requests[requests.length - 1];
    assert.match(req.url, queryRe);
    req.reply(payload(2));
    await new Promise(setImmediate);
    assert.deepEqual(filterStatus._writes, ['', '2 events match']);
    assert.equal(pollTimers(timers).length, 0, `Enter in ${id} must not resume polling`);
  }

  // 5. While paused, #btnClear resets filters AND applied snapshot, fetches once, announces "no events match", and stays paused.
  filterStatus._writes.length = 0;
  const clearIdx = requests.length;
  nodes.get('btnClear').click();
  assert.equal(nodes.get('fSource').value, '');
  assert.equal(nodes.get('fSeverity').value, '');
  assert.equal(nodes.get('fActor').value, '');
  assert.equal(nodes.get('fAction').value, '');
  assert.equal(nodes.get('fTarget').value, '');
  assert.equal(nodes.get('fType').value, '');
  assert.equal(nodes.get('fErrors').checked, false);
  assert.equal(requests.length, clearIdx + 1);
  assert.equal(requests[clearIdx].url, '/api/events.json');
  requests[clearIdx].reply(payload(0));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '0');
  assert.deepEqual(filterStatus._writes, ['', 'no events match']);
  assert.equal(pollTimers(timers).length, 0);

  // Subsequent manual refresh after Clear uses the cleared snapshot.
  refreshBtn.click();
  assert.equal(requests[requests.length - 1].url, '/api/events.json');
  requests[requests.length - 1].reply(payload(0));
  await new Promise(setImmediate);

  // 6. Plural match count + consecutive identical count still transitions "" -> msg.
  filterStatus._writes.length = 0;
  nodes.get('btnApply').click();
  requests[requests.length - 1].reply(payload(4));
  await new Promise(setImmediate);
  assert.deepEqual(filterStatus._writes, ['', '4 events match']);

  filterStatus._writes.length = 0;
  nodes.get('btnApply').click();
  requests[requests.length - 1].reply(payload(4));
  await new Promise(setImmediate);
  assert.deepEqual(filterStatus._writes, ['', '4 events match']);

  // 7. Failed apply clears announcement intent and shows #errBanner;
  // clicking #refreshBtn retries and clears #errBanner on success (while staying paused).
  filterStatus._writes.length = 0;
  nodes.get('btnApply').click();
  requests[requests.length - 1].reject(new Error('boom'));
  await new Promise(setImmediate);
  assert.match(errBanner.textContent, /boom/);
  assert.equal(errBanner.classList.contains('show'), true);
  assert.deepEqual(filterStatus._writes, ['']);

  refreshBtn.click();
  requests[requests.length - 1].reply(payload(5));
  await new Promise(setImmediate);
  assert.equal(errBanner.textContent, '');
  assert.equal(errBanner.classList.contains('show'), false);
  assert.equal(statMatched.textContent, '5');
  assert.equal(pollTimers(timers).length, 0);

  // 8. Resume updates button, kicks one fetch (without announcing), and restarts periodic timer.
  filterStatus._writes.length = 0;
  pauseBtn.click();
  assert.equal(pauseBtn.textContent, 'Pause');
  assert.equal(pauseBtn.getAttribute('aria-pressed'), null, 'Pause must not expose a pressed state');
  const resumeIdx = requests.length - 1;
  requests[resumeIdx].reply(payload(9));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '9');
  assert.deepEqual(filterStatus._writes, []);
  assert.deepEqual(pollTimers(timers).map(t => t.ms), [5000]);

  // 9. Background refresh after Resume still does not announce when count changes,
  // and still ignores unapplied input edits.
  nodes.get('fTarget').value = 'unapplied-target';
  pollTimers(timers)[0].fn();
  assert.equal(requests[requests.length - 1].url, '/api/events.json');
  requests[requests.length - 1].reply(payload(12));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '12');
  assert.deepEqual(filterStatus._writes, []);

  // 10. In-flight background refresh superseded by #btnApply announces only the applied result.
  nodes.get('fTarget').value = '';
  pollTimers(timers)[0].fn();
  const bgIdx = requests.length - 1;
  nodes.get('fSeverity').value = 'warn';
  nodes.get('btnApply').click();
  assert.equal(requests.length, bgIdx + 1); // queued behind in-flight request
  requests[bgIdx].reply(payload(99));
  await new Promise(setImmediate);
  assert.equal(requests.length, bgIdx + 2);
  assert.match(requests[bgIdx + 1].url, /severity=warn/);
  assert.deepEqual(filterStatus._writes, ['']); // superseded background response did not announce
  requests[bgIdx + 1].reply(payload(2));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '2');
  assert.deepEqual(filterStatus._writes, ['', '2 events match']);

  // 11. Filters never touch URL or history.
  assert.equal(browser.location.search, '');
  assert.deepEqual(historyCalls, []);
}

async function testInitialErrorClearsLoadingAndRetryRecovers() {
  const {nodes, requests} = setupRuntime(html);
  const loadingState = nodes.get('loadingState');
  const errBanner = nodes.get('errBanner');
  const statMatched = nodes.get('statMatched');
  const refreshBtn = nodes.get('refreshBtn');

  assert.notEqual(loadingState.style.display, 'none');
  assert.equal(requests.length, 1);
  requests[0].reject(new Error('initial fail'));
  await new Promise(setImmediate);

  assert.equal(loadingState.style.display, 'none');
  assert.equal(loadingState.textContent, '');
  assert.match(errBanner.textContent, /initial fail/);
  assert.equal(errBanner.classList.contains('show'), true);

  refreshBtn.click();
  assert.equal(requests.length, 2);
  requests[1].reply(payload(4));
  await new Promise(setImmediate);

  assert.equal(errBanner.textContent, '');
  assert.equal(errBanner.classList.contains('show'), false);
  assert.equal(statMatched.textContent, '4');
}

async function testDisabledRefreshPage() {
  const {nodes, timers, requests, browser, historyCalls} = setupRuntime(html);
  const pauseBtn = nodes.get('pauseBtn');
  const refreshBtn = nodes.get('refreshBtn');
  const loadingState = nodes.get('loadingState');
  const filterStatus = nodes.get('filterStatus');
  assert.equal(pauseBtn, undefined, 'expected #pauseBtn to be absent when RefreshMs <= 0');
  assert.ok(refreshBtn, 'expected #refreshBtn when RefreshMs <= 0');
  assert.ok(filterStatus, 'expected #filterStatus live region');

  // Initial load shows loading until response, fetches once, schedules no timer, does not announce.
  assert.notEqual(loadingState.style.display, 'none');
  assert.equal(requests.length, 1);
  requests[0].reply(payload(5));
  await new Promise(setImmediate);
  assert.equal(loadingState.style.display, 'none');
  assert.deepEqual(filterStatus._writes, []);
  assert.equal(pollTimers(timers).length, 0);

  // Unapplied edit is ignored by manual #refreshBtn when auto-refresh is disabled.
  nodes.get('fType').value = 'draftType';
  refreshBtn.click();
  assert.equal(requests.length, 2);
  assert.equal(requests[1].url, '/api/events.json');
  requests[1].reply(payload(5));
  await new Promise(setImmediate);

  // Pressing Enter applies filters, fetches once and announces once, with no periodic timer.
  nodes.get('fType').value = 'nodeCreated';
  nodes.get('fType').keydown({key: 'Enter', preventDefault(){}});
  assert.equal(requests.length, 3);
  assert.match(requests[2].url, /type=nodeCreated/);
  requests[2].reply(payload(2));
  await new Promise(setImmediate);
  assert.deepEqual(filterStatus._writes, ['', '2 events match']);
  assert.equal(pollTimers(timers).length, 0);
  assert.equal(browser.location.search, '');
  assert.deepEqual(historyCalls, []);
}

(mode === 'disabled'
  ? testDisabledRefreshPage()
  : Promise.all([testLivePage(), testInitialErrorClearsLoadingAndRetryRecovers()])
).catch(err => {
  console.error(err);
  process.exit(1);
});
