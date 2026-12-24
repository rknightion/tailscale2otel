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
    classList: {add(){}, remove(){}, toggle(){}},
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
  const timers = new Set();
  const requests = [];
  const document = {
    ...makeElement(),
    hidden: false,
    documentElement: makeElement(),
    getElementById: id => (nodes.has(id) ? nodes.get(id) : null),
    querySelector: () => null,
    querySelectorAll: () => [],
    createElement: () => makeElement(),
    createElementNS: () => makeElement(),
    createDocumentFragment: () => makeElement(),
    createTextNode: text => makeElement({}, text),
  };
  const browser = {
    ...makeElement(),
    document,
    URLSearchParams,
    AbortController,
    location: {search: '', pathname: '/events'},
    history: {replaceState(){}, pushState(){}},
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
  return {nodes, timers, requests, document};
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
  const {nodes, timers, requests, document} = setupRuntime(html);
  const pauseBtn = nodes.get('pauseBtn');
  const filterStatus = nodes.get('filterStatus');
  const statMatched = nodes.get('statMatched');
  const errBanner = nodes.get('errBanner');
  assert.ok(pauseBtn, 'expected #pauseBtn when RefreshMs > 0');
  assert.ok(filterStatus, 'expected #filterStatus live region');
  assert.equal(filterStatus.getAttribute('role'), 'status');
  assert.equal(filterStatus.getAttribute('aria-live'), 'polite');

  // 1. Initial load fetches once, schedules periodic refresh, and does NOT announce.
  assert.equal(requests.length, 1);
  requests[0].reply(payload(3));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '3');
  assert.deepEqual(filterStatus._writes, []);
  assert.deepEqual(pollTimers(timers).map(t => t.ms), [5000]);

  // 2. Background periodic refresh changes count but does NOT announce.
  pollTimers(timers)[0].fn();
  assert.equal(requests.length, 2);
  requests[1].reply(payload(7));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '7');
  assert.deepEqual(filterStatus._writes, []);
  assert.deepEqual(pollTimers(timers).map(t => t.ms), [5000]);

  // 3. Pause stops periodic refresh and updates label + aria-pressed.
  pauseBtn.click();
  assert.equal(pauseBtn.textContent, 'Resume');
  assert.equal(pauseBtn.getAttribute('aria-pressed'), 'true');
  assert.equal(pollTimers(timers).length, 0);

  // Returning to the tab while paused does NOT resume polling or fetch.
  document.hidden = true;
  document.visibilitychange();
  document.hidden = false;
  document.visibilitychange();
  assert.equal(requests.length, 2);
  assert.equal(pollTimers(timers).length, 0);

  // 4. While paused, #btnApply fetches once, announces once, and stays paused.
  nodes.get('fSource').value = 'audit';
  nodes.get('btnApply').click();
  assert.equal(requests.length, 3);
  assert.match(requests[2].url, /source=audit/);
  requests[2].reply(payload(1));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '1');
  assert.deepEqual(filterStatus._writes, ['', '1 event matches']);
  assert.equal(pollTimers(timers).length, 0);

  // Another visibilitychange while paused still stays paused.
  document.hidden = true;
  document.visibilitychange();
  document.hidden = false;
  document.visibilitychange();
  assert.equal(requests.length, 3);
  assert.equal(pollTimers(timers).length, 0);

  // 5. While paused, #btnClear resets filters, fetches once, announces "no events match", and stays paused.
  filterStatus._writes.length = 0;
  nodes.get('fActor').value = 'alice';
  nodes.get('fErrors').checked = true;
  nodes.get('btnClear').click();
  assert.equal(nodes.get('fSource').value, '');
  assert.equal(nodes.get('fActor').value, '');
  assert.equal(nodes.get('fErrors').checked, false);
  assert.equal(requests.length, 4);
  assert.equal(requests[3].url, '/api/events.json');
  requests[3].reply(payload(0));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '0');
  assert.deepEqual(filterStatus._writes, ['', 'no events match']);
  assert.equal(pollTimers(timers).length, 0);

  // 6. Plural match count + consecutive identical count still transitions "" -> msg.
  filterStatus._writes.length = 0;
  nodes.get('btnApply').click();
  requests[4].reply(payload(4));
  await new Promise(setImmediate);
  assert.deepEqual(filterStatus._writes, ['', '4 events match']);

  filterStatus._writes.length = 0;
  nodes.get('btnApply').click();
  requests[5].reply(payload(4));
  await new Promise(setImmediate);
  assert.deepEqual(filterStatus._writes, ['', '4 events match']);

  // 7. Failed apply clears announcement intent so subsequent Resume does not announce.
  filterStatus._writes.length = 0;
  nodes.get('btnApply').click();
  requests[6].reject(new Error('boom'));
  await new Promise(setImmediate);
  assert.match(errBanner.textContent, /boom/);
  assert.deepEqual(filterStatus._writes, ['']);

  // 8. Resume updates button, kicks one fetch (without announcing), and restarts periodic timer.
  filterStatus._writes.length = 0;
  pauseBtn.click();
  assert.equal(pauseBtn.textContent, 'Pause');
  assert.equal(pauseBtn.getAttribute('aria-pressed'), 'false');
  assert.equal(requests.length, 8);
  requests[7].reply(payload(9));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '9');
  assert.deepEqual(filterStatus._writes, []);
  assert.deepEqual(pollTimers(timers).map(t => t.ms), [5000]);

  // 9. Background refresh after Resume still does not announce when count changes.
  pollTimers(timers)[0].fn();
  assert.equal(requests.length, 9);
  requests[8].reply(payload(12));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '12');
  assert.deepEqual(filterStatus._writes, []);

  // 10. In-flight background refresh superseded by #btnApply announces only the applied result.
  pollTimers(timers)[0].fn();
  assert.equal(requests.length, 10);
  nodes.get('fSeverity').value = 'warn';
  nodes.get('btnApply').click();
  assert.equal(requests.length, 10); // queued behind in-flight request
  requests[9].reply(payload(99));
  await new Promise(setImmediate);
  assert.equal(requests.length, 11);
  assert.match(requests[10].url, /severity=warn/);
  assert.deepEqual(filterStatus._writes, ['']); // superseded background response did not announce
  requests[10].reply(payload(2));
  await new Promise(setImmediate);
  assert.equal(statMatched.textContent, '2');
  assert.deepEqual(filterStatus._writes, ['', '2 events match']);
}

async function testDisabledRefreshPage() {
  const {nodes, timers, requests} = setupRuntime(html);
  const pauseBtn = nodes.get('pauseBtn');
  const filterStatus = nodes.get('filterStatus');
  assert.equal(pauseBtn, undefined, 'expected #pauseBtn to be absent when RefreshMs <= 0');
  assert.ok(filterStatus, 'expected #filterStatus live region');

  // Initial load fetches once, schedules no timer, does not announce.
  assert.equal(requests.length, 1);
  requests[0].reply(payload(5));
  await new Promise(setImmediate);
  assert.deepEqual(filterStatus._writes, []);
  assert.equal(pollTimers(timers).length, 0);

  // Apply and clear still fetch once and announce once, with no periodic timer.
  nodes.get('fType').value = 'nodeCreated';
  nodes.get('btnApply').click();
  assert.equal(requests.length, 2);
  requests[1].reply(payload(2));
  await new Promise(setImmediate);
  assert.deepEqual(filterStatus._writes, ['', '2 events match']);
  assert.equal(pollTimers(timers).length, 0);
}

(mode === 'disabled' ? testDisabledRefreshPage() : testLivePage()).catch(err => {
  console.error(err);
  process.exit(1);
});
