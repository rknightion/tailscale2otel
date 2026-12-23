// Execute the rendered scripts without a browser or network. Only the DOM,
// clock and fetch are fakes; the controls, query builders and renderers are real.
const assert = require('node:assert/strict');
const vm = require('node:vm');
const html = require('node:fs').readFileSync(0, 'utf8');
const page = process.argv[2];
const flows = page === 'flows', status = page === 'status';

function element() {
  return {
    style: {}, value: '', className: '', classList: {add(){}, remove(){}, toggle(){}},
    appendChild(child){ return child; }, setAttribute(){}, getAttribute(){ return null; },
    getBoundingClientRect(){ return {width: 0, height: 0}; },
    addEventListener(name, fn) { this[name] = fn; },
  };
}

async function exercise(rejectOld) {
  const nodes = new Map(), timers = new Set(), requests = [];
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
  get('fSource').value = 'first';
  vm.createContext(browser);
  for (const [, script] of html.matchAll(/<script>([\s\S]*?)<\/script>/g)) vm.runInContext(script, browser);
  assert.equal(requests.length, 1);
  if (flows) {
    browser.location.search = '?end=2020-01-01T00:00:00Z&device=latest';
    browser.popstate(); // pin a historical window while the live request is pending
    get('refreshBtn').click();
  } else if (status) {
    get('pauseBtn').click();
    get('refreshNow').click({preventDefault(){}});
    get('refreshNow').click({preventDefault(){}});
  } else {
    assert.match(requests[0].url, /source=first/);
    for (const value of ['second', 'latest']) {
      get('fSource').value = value;
      get('btnApply').click();
    }
  }
  assert.equal(requests.length, 1, 'no overlapping requests');
  const result = get(flows ? 'flowCount' : status ? 'uptime' : 'statMatched');
  const error = get(status ? 'staleBanner' : 'errBanner');
  const payload = {result: {}, service: {uptime: '2s'}, stats: {}, matched: 2};
  if (rejectOld) requests[0].reject(new Error('obsolete'));
  else requests[0].reply(payload);
  await new Promise(setImmediate);
  assert.deepEqual({requests: requests.length, result: result.textContent, error: error.textContent},
    {requests: 2, result: undefined, error: undefined}, 'expected latest request without superseded output');
  if (flows) {
    assert.match(requests[1].url, /device=latest/);
    assert.match(requests[1].url, /end=2020-01-01/);
  } else if (!status) assert.match(requests[1].url, /source=latest/);
  requests[1].reply(payload);
  await new Promise(setImmediate);
  assert.equal(result.textContent, flows ? '0 shown' : status ? '2s' : 2);
  assert.equal(requests.length, 2);
  assert.deepEqual([...timers].map(t => t.ms), page === 'events-live' ? [5000] : []);
  document.hidden = true;
  document.visibilitychange();
  assert.equal(timers.size, 0);
  document.hidden = false;
  document.visibilitychange();
  assert.equal(requests.length, page === 'events-live' ? 3 : 2);
  if (page === 'events-live') {
    const [timeout] = timers;
    assert.equal(timeout.ms, 10000);
    timeout.fn();
    assert.equal(requests[2].signal.aborted, true);
    requests[2].reject(new Error('aborted'));
    await new Promise(setImmediate);
    assert.match(error.textContent, /timed out/);
    assert.deepEqual([...timers].map(t => t.ms), [10000]); // first retry backs off
  }
}

exercise(false).then(() => exercise(true));
