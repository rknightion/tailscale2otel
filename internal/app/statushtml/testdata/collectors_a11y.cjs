// Exercise collector info tooltips, run-outcome strips, and sparkline text
// alternatives on the rendered Status page scripts (initial wiring + live
// rebuilds) without a browser or network.
const assert = require('node:assert/strict');
const vm = require('node:vm');

const html = require('node:fs').readFileSync(0, 'utf8');

function makeClassList(node) {
  const set = new Set();
  function syncFromStr(s) {
    set.clear();
    for (const part of String(s || '').split(/\s+/)) {
      if (part) set.add(part);
    }
  }
  return {
    _sync: syncFromStr,
    add(...names) { for (const n of names) if (n) set.add(n); node._className = [...set].join(' '); },
    remove(...names) { for (const n of names) set.delete(n); node._className = [...set].join(' '); },
    toggle(name, force) {
      const on = force === undefined ? !set.has(name) : !!force;
      if (on) set.add(name); else set.delete(name);
      node._className = [...set].join(' ');
      return on;
    },
    contains(name) { return set.has(name); },
  };
}

function createDocument() {
  const ids = new Map();
  let activeElement = null;

  function makeNode(tag) {
    const attrs = new Map();
    const listeners = new Map();
    const children = [];
    const node = {
      tagName: String(tag || 'DIV').toUpperCase(),
      style: {},
      value: '',
      _className: '',
      children,
      parentNode: null,
      get className() { return this._className; },
      set className(v) { this._className = String(v || ''); this.classList._sync(this._className); },
      set textContent(v) {
        if (v === '') {
          for (const ch of children) ch.parentNode = null;
          children.length = 0;
        }
        this._text = String(v ?? '');
      },
      get textContent() {
        if (children.length === 0) return this._text || '';
        return children.map(c => c.textContent).join('');
      },
      appendChild(child) {
        if (child.parentNode) {
          const idx = child.parentNode.children.indexOf(child);
          if (idx >= 0) child.parentNode.children.splice(idx, 1);
        }
        child.parentNode = this;
        children.push(child);
        return child;
      },
      setAttribute(k, v) {
        const val = String(v);
        attrs.set(k, val);
        if (k === 'id') ids.set(val, this);
        if (k === 'class') this.className = val;
      },
      getAttribute(k) {
        if (k === 'class') return this._className || null;
        return attrs.has(k) ? attrs.get(k) : null;
      },
      contains(target) {
        let cur = target;
        while (cur) {
          if (cur === this) return true;
          cur = cur.parentNode;
        }
        return false;
      },
      querySelector(sel) { return this.querySelectorAll(sel)[0] || null; },
      querySelectorAll(sel) {
        const out = [];
        function walk(el) {
          for (const ch of el.children) {
            if (matches(ch, sel)) out.push(ch);
            walk(ch);
          }
        }
        walk(this);
        return out;
      },
      getBoundingClientRect() { return {left: 40, top: 80, right: 56, bottom: 96, width: 16, height: 16}; },
      addEventListener(name, fn) {
        if (!listeners.has(name)) listeners.set(name, []);
        listeners.get(name).push(fn);
      },
      dispatch(name, ev = {}) {
        for (const fn of listeners.get(name) || []) fn(ev);
      },
      focus() {
        const prev = activeElement;
        if (prev && prev !== this) prev.dispatch('blur', {});
        activeElement = this;
        this.dispatch('focus', {});
      },
      blur() {
        if (activeElement === this) {
          activeElement = null;
          this.dispatch('blur', {});
        }
      },
    };
    node.classList = makeClassList(node);
    return node;
  }

  function matches(node, sel) {
    if (sel === 'button.collector-info') return node.tagName === 'BUTTON' && node.classList.contains('collector-info');
    if (sel === '.collector-info-wrap') return node.classList.contains('collector-info-wrap');
    if (sel === '.cinfo-tip') return node.classList.contains('cinfo-tip');
    if (sel === '.outcome') return node.classList.contains('outcome');
    if (sel === 'i') return node.tagName === 'I';
    if (sel === 'svg.spark') return node.tagName === 'SVG' && node.classList.contains('spark');
    return false;
  }

  const doc = makeNode('DOCUMENT');
  doc.documentElement = makeNode('HTML');
  doc.getElementById = id => {
    if (!ids.has(id)) {
      const el = makeNode('DIV');
      el.setAttribute('id', id);
      ids.set(id, el);
    }
    return ids.get(id);
  };
  doc.createElement = tag => makeNode(tag);
  doc.createElementNS = (_ns, tag) => makeNode(tag);
  doc.createDocumentFragment = () => makeNode('FRAGMENT');
  doc.createTextNode = txt => { const n = makeNode('#TEXT'); n._text = String(txt ?? ''); return n; };
  Object.defineProperty(doc, 'activeElement', {
    get() { return activeElement; },
  });
  return doc;
}

// Seed #collBody with the initial server-rendered collector trigger + tooltip
// parsed from the rendered HTML so initial-render hydration is exercised too.
function seedInitialCollBody(doc) {
  const tb = doc.getElementById('collBody');
  const tbodyMatch = html.match(/<tbody id="collBody">([\s\S]*?)<\/tbody>/);
  assert.ok(tbodyMatch, 'rendered HTML missing #collBody');
  const btnRe = /<button([^>]*)>/g;
  const tipRe = /<span class="cinfo-tip"([^>]*)>/g;
  const btns = [...tbodyMatch[1].matchAll(btnRe)];
  const tips = [...tbodyMatch[1].matchAll(tipRe)];
  assert.ok(btns.length > 0, 'initial #collBody missing <button> collector triggers');
  assert.equal(btns.length, tips.length, 'initial #collBody button/tooltip count mismatch');

  function parseAttrs(raw) {
    const out = {};
    for (const [, k, v] of raw.matchAll(/([a-zA-Z-]+)="([^"]*)"/g)) out[k] = v;
    return out;
  }

  for (let i = 0; i < btns.length; i++) {
    const bAttrs = parseAttrs(btns[i][1]);
    const tAttrs = parseAttrs(tips[i][1]);
    const wrap = doc.createElement('span');
    wrap.setAttribute('class', 'collector-info-wrap');
    wrap.setAttribute('data-collector', bAttrs['data-collector']);
    const btn = doc.createElement('button');
    for (const [k, v] of Object.entries(bAttrs)) btn.setAttribute(k, v);
    const tip = doc.createElement('span');
    tip.setAttribute('class', 'cinfo-tip');
    for (const [k, v] of Object.entries(tAttrs)) tip.setAttribute(k, v);
    wrap.appendChild(btn);
    wrap.appendChild(tip);
    tb.appendChild(wrap);
  }
}

async function run() {
  const doc = createDocument();
  seedInitialCollBody(doc);

  const timers = new Set();
  const requests = [];
  const resizeListeners = [];
  const browser = {
    document: doc,
    URLSearchParams,
    AbortController,
    innerWidth: 1280,
    location: {search: '', pathname: '/', hash: ''},
    history: {replaceState(){}, pushState(){}},
    getComputedStyle: () => ({getPropertyValue: () => ''}),
    addEventListener(name, fn) { if (name === 'resize') resizeListeners.push(fn); },
    setInterval(){},
    clearTimeout: t => timers.delete(t),
    setTimeout(fn, ms) { const t = {fn, ms}; timers.add(t); return t; },
    fetch(url, {signal}) {
      return new Promise((resolve, reject) => {
        requests.push({url, signal, reject, reply: data => resolve({ok: true, json: () => data})});
      });
    },
  };
  browser.window = browser;
  doc.documentElement.clientWidth = browser.innerWidth;
  doc.documentElement.clientHeight = 640;

  vm.createContext(browser);
  for (const [, script] of html.matchAll(/<script>([\s\S]*?)<\/script>/g)) vm.runInContext(script, browser);

  function flushTooltipTimers() {
    for (const t of [...timers]) {
      if (t.ms === 120) {
        timers.delete(t);
        t.fn();
      }
    }
  }

  // Initial server-rendered trigger is wired for focus + Escape before first poll.
  const initialBtn = doc.getElementById('collBody').querySelector('button.collector-info');
  assert.ok(initialBtn, 'expected initial collector-info button');
  assert.equal(initialBtn.getAttribute('type'), 'button');
  assert.equal(initialBtn.getAttribute('aria-label'), 'About devices');
  const initialTip = doc.getElementById(initialBtn.getAttribute('aria-describedby'));
  assert.equal(initialTip.getAttribute('role'), 'tooltip');
  let triggerTop = 80;
  const triggerHeight = 16;
  initialBtn.getBoundingClientRect = () => ({
    left: doc.documentElement.clientWidth - 100,
    top: triggerTop,
    bottom: triggerTop + triggerHeight,
  });
  // Supply layout measurements; the real browser check covers CSS sizing.
  let tipWidth = 340;
  const tipHeight = 120;
  initialTip.getBoundingClientRect = () => ({width: tipWidth, height: tipHeight});
  initialBtn.focus();
  assert.equal(initialBtn.parentNode.classList.contains('open'), true, 'initial button opens on focus');
  assert.equal(parseFloat(initialTip.style.left) + tipWidth, 1272, 'open tooltip keeps the right margin using its rendered width');
  assert.ok(parseFloat(initialTip.style.top) >= triggerTop + triggerHeight, 'tooltip opens below the trigger when it fits');

  doc.documentElement.clientWidth = browser.innerWidth = 320;
  tipWidth = 304;
  triggerTop = 584;
  for (const onResize of resizeListeners) onResize();
  assert.equal(parseFloat(initialTip.style.left), 8, 'open tooltip fits between both margins after resizing to 320px');
  const tipTop = parseFloat(initialTip.style.top);
  assert.ok(tipTop >= 8 && tipTop + tipHeight <= triggerTop, 'tooltip near the bottom edge fits above the trigger');
  doc.dispatch('keydown', {key: 'Escape'});
  assert.equal(initialBtn.parentNode.classList.contains('open'), false, 'Escape closes initial tooltip');
  assert.equal(doc.activeElement, initialBtn, 'Escape preserves focus on initial trigger');

  // Build 30 runs for users where the first 6 failed and the last 24 succeeded:
  // only the 24 shown runs should count in the text alternative.
  const thirtyRuns = Array.from({length: 30}, (_, i) => i >= 6);
  const payload = {
    service: {uptime: '10s'},
    collectors: [
      {
        name: 'devices',
        has_run: true,
        last_success: true,
        interval_seconds: 60,
        success_rate_pct: 80,
        runs: 10,
        failures: 2,
        last_duration_ms: 25,
        duration_ms_series: [12, 48, 25],
        outcome_series: [true, false, true, true, true, true, true, true, true, false],
        description: 'Lists every tailnet device and refreshes the enrichment cache.',
        metrics: [{name: 'tailscale.device.online', description: '1 if the device is online.'}],
      },
      {
        name: 'users',
        has_run: true,
        last_success: true,
        interval_seconds: 300,
        success_rate_pct: 80,
        runs: 30,
        failures: 6,
        last_duration_ms: 14,
        duration_ms_series: [10, 14],
        outcome_series: thirtyRuns,
        description: 'Lists tailnet users.',
      },
    ],
    api: {
      endpoints: [
        {endpoint: '/api/v2/devices', requests: 3, duration_ms_series: [10, 35, 22]},
      ],
    },
  };

  // First live rebuild while initialBtn is focused + Escape-dismissed (AC4).
  assert.equal(requests.length, 1);
  requests[0].reply(payload);
  await new Promise(setImmediate);

  const collBody = doc.getElementById('collBody');
  const btns = collBody.querySelectorAll('button.collector-info');
  assert.equal(btns.length, 2);

  // AC4: focus and Escape-dismissed state survive rebuild.
  const devBtn = btns[0];
  const devWrap = devBtn.parentNode;
  const devTip = doc.getElementById(devBtn.getAttribute('aria-describedby'));
  assert.notEqual(devBtn, initialBtn, 'rebuild replaced DOM nodes');
  assert.equal(doc.activeElement, devBtn, 'focus preserved on devices button across rebuild');
  assert.equal(devWrap.classList.contains('open'), false, 'Escape-dismissed state preserved across rebuild');

  // AC1: button semantics, accessible name, aria-describedby -> tooltip role & content.
  assert.equal(devBtn.getAttribute('type'), 'button');
  assert.equal(devBtn.getAttribute('aria-label'), 'About devices');
  assert.equal(devTip.getAttribute('role'), 'tooltip');
  assert.match(devTip.textContent, /Lists every tailnet device/);
  assert.match(devTip.textContent, /tailscale\.device\.online/);

  // AC2: reopen via hover while still focused, then Escape, then blur+focus reopen.
  devBtn.dispatch('mouseenter');
  assert.equal(devWrap.classList.contains('open'), true, 'hover reopens Escape-dismissed tooltip');
  doc.dispatch('keydown', {key: 'Escape'});
  assert.equal(devWrap.classList.contains('open'), false, 'Escape closes tooltip');
  assert.equal(doc.activeElement, devBtn, 'Escape does not move focus');
  devBtn.blur();
  devBtn.focus();
  assert.equal(devWrap.classList.contains('open'), true, 're-focusing reopens tooltip');

  // AC4: live rebuild while focused and OPEN preserves focus and open state.
  doc.getElementById('refreshNow').dispatch('click', {preventDefault(){}});
  assert.equal(requests.length, 2);
  requests[1].reply(payload);
  await new Promise(setImmediate);
  const devBtn2 = collBody.querySelectorAll('button.collector-info')[0];
  assert.notEqual(devBtn2, devBtn);
  assert.equal(doc.activeElement, devBtn2, 'focus preserved on devices button when open');
  assert.equal(devBtn2.parentNode.classList.contains('open'), true, 'open tooltip state preserved across rebuild');

  // AC3: hover bridge (moving from trigger to tooltip keeps it open; leaving closes).
  const userBtn = collBody.querySelectorAll('button.collector-info')[1];
  const userWrap = userBtn.parentNode;
  const userTip = doc.getElementById(userBtn.getAttribute('aria-describedby'));
  userBtn.dispatch('mouseenter');
  assert.equal(userWrap.classList.contains('open'), true);
  userBtn.dispatch('mouseleave');
  userTip.dispatch('mouseenter');
  flushTooltipTimers();
  assert.equal(userWrap.classList.contains('open'), true, 'tooltip stays open while pointer is inside tooltip');
  userTip.dispatch('mouseleave');
  flushTooltipTimers();
  assert.equal(userWrap.classList.contains('open'), false, 'tooltip closes after pointer leaves tooltip');

  // AC5: run-history strips state failures of shown runs.
  const outcomes = collBody.querySelectorAll('.outcome');
  assert.equal(outcomes.length, 2);
  assert.equal(outcomes[0].getAttribute('role'), 'img');
  assert.equal(outcomes[0].getAttribute('aria-label'), '2 of 10 recent runs failed');
  assert.equal(outcomes[0].querySelectorAll('i').length, 10);
  assert.equal(outcomes[0].querySelectorAll('i').filter(d => d.className === 'f').length, 2);

  assert.equal(outcomes[1].getAttribute('role'), 'img');
  assert.equal(outcomes[1].getAttribute('aria-label'), '0 of 24 recent runs failed');
  assert.equal(outcomes[1].querySelectorAll('i').length, 24);

  // AC6: sparklines in #collBody and #apiBody have role="img" and range/latest aria-label.
  const collSparks = collBody.querySelectorAll('svg.spark');
  assert.equal(collSparks.length, 2);
  assert.equal(collSparks[0].getAttribute('role'), 'img');
  assert.equal(collSparks[0].getAttribute('aria-label'), 'devices duration: latest 25ms, range 12ms to 48ms over 3 samples');

  const apiSparks = doc.getElementById('apiBody').querySelectorAll('svg.spark');
  assert.equal(apiSparks.length, 1);
  assert.equal(apiSparks[0].getAttribute('role'), 'img');
  assert.equal(apiSparks[0].getAttribute('aria-label'), '/api/v2/devices latency: latest 22ms, range 10ms to 35ms over 3 samples');
}

run().catch(err => {
  console.error(err);
  process.exit(1);
});
