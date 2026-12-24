// Execute each rendered page's theme initialization and toggle handler in a
// minimal DOM without a browser, verifying AC1-AC3 across stored and OS-derived
// initial themes and subsequent clicks.
const assert = require('node:assert/strict');
const vm = require('node:vm');

const html = require('node:fs').readFileSync(0, 'utf8');
const page = process.argv[2];

const btnMatch = html.match(/<button\b[^>]*\bid=["']themeToggle["'][^>]*>/i);
assert.ok(btnMatch, `${page}: rendered HTML missing #themeToggle button`);
const btnTag = btnMatch[0];

function htmlAttr(tag, name) {
  const m = tag.match(new RegExp(`\\b${name}=(["'])([\\s\\S]*?)\\1`, 'i'));
  return m ? m[2] : null;
}

function element(initialAttrs) {
  const attrs = Object.create(null);
  if (initialAttrs) {
    for (const [k, v] of Object.entries(initialAttrs)) {
      if (v !== null && v !== undefined) attrs[k] = String(v);
    }
  }
  return {
    style: {},
    value: '',
    className: '',
    classList: {add() {}, remove() {}, toggle() {}},
    appendChild(child) { return child; },
    setAttribute(k, v) { attrs[String(k)] = String(v); },
    getAttribute(k) {
      return Object.prototype.hasOwnProperty.call(attrs, String(k)) ? attrs[String(k)] : null;
    },
    getBoundingClientRect() { return {width: 0, height: 0}; },
    addEventListener(name, fn) { this[name] = fn; },
  };
}

function runScenario({name, storedTheme, osTheme, wantInitialDark}) {
  const nodes = new Map();
  nodes.set('themeToggle', element({
    'aria-label': htmlAttr(btnTag, 'aria-label'),
    'aria-pressed': htmlAttr(btnTag, 'aria-pressed'),
    title: htmlAttr(btnTag, 'title'),
  }));
  function get(id) {
    if (!nodes.has(id)) nodes.set(id, element());
    return nodes.get(id);
  }
  const storage = new Map();
  if (storedTheme !== null) storage.set('ts2otel-theme', storedTheme);

  const document = {
    ...element(),
    documentElement: element(),
    getElementById: get,
    querySelector: () => null,
    querySelectorAll: () => [],
    createElement: element,
    createElementNS: element,
    createDocumentFragment: element,
    createTextNode: element,
  };
  const browser = {
    ...element(),
    document,
    URLSearchParams,
    AbortController,
    location: {search: '', pathname: '/'},
    history: {replaceState() {}, pushState() {}},
    localStorage: {
      getItem(k) { return storage.has(k) ? storage.get(k) : null; },
      setItem(k, v) { storage.set(k, String(v)); },
    },
    matchMedia(query) {
      const dark = osTheme === 'dark';
      const light = osTheme === 'light';
      return {
        matches: query === '(prefers-color-scheme: dark)' ? dark : (query === '(prefers-color-scheme: light)' ? light : false),
        media: query,
        addEventListener() {},
        removeEventListener() {},
      };
    },
    getComputedStyle: () => ({getPropertyValue: () => ''}),
    setInterval() {},
    clearTimeout() {},
    setTimeout() { return {}; },
    fetch() { return new Promise(() => {}); },
  };
  browser.window = browser;

  vm.createContext(browser);
  for (const [, script] of html.matchAll(/<script>([\s\S]*?)<\/script>/g)) {
    vm.runInContext(script, browser);
  }

  const toggle = get('themeToggle');
  assert.equal(
    toggle.getAttribute('aria-label'),
    'Dark theme',
    `${page} (${name}): accessible name must be "Dark theme"`
  );
  assert.equal(
    toggle.getAttribute('aria-pressed'),
    wantInitialDark ? 'true' : 'false',
    `${page} (${name}): initial aria-pressed mismatch`
  );
  assert.equal(typeof toggle.click, 'function', `${page} (${name}): #themeToggle click listener not wired`);

  toggle.click();
  const afterFirstTheme = wantInitialDark ? 'light' : 'dark';
  assert.equal(
    document.documentElement.getAttribute('data-theme'),
    afterFirstTheme,
    `${page} (${name}): first click data-theme`
  );
  assert.equal(
    toggle.getAttribute('aria-pressed'),
    afterFirstTheme === 'dark' ? 'true' : 'false',
    `${page} (${name}): first click aria-pressed`
  );
  assert.equal(storage.get('ts2otel-theme'), afterFirstTheme, `${page} (${name}): first click localStorage`);

  toggle.click();
  const afterSecondTheme = wantInitialDark ? 'dark' : 'light';
  assert.equal(
    document.documentElement.getAttribute('data-theme'),
    afterSecondTheme,
    `${page} (${name}): second click data-theme`
  );
  assert.equal(
    toggle.getAttribute('aria-pressed'),
    afterSecondTheme === 'dark' ? 'true' : 'false',
    `${page} (${name}): second click aria-pressed`
  );
  assert.equal(storage.get('ts2otel-theme'), afterSecondTheme, `${page} (${name}): second click localStorage`);
}

for (const scenario of [
  {name: 'os-light-default', storedTheme: null, osTheme: 'light', wantInitialDark: false},
  {name: 'os-dark-default', storedTheme: null, osTheme: 'dark', wantInitialDark: true},
  {name: 'os-unspecified-defaults-light', storedTheme: null, osTheme: 'none', wantInitialDark: false},
  {name: 'stored-dark-overrides-os-light', storedTheme: 'dark', osTheme: 'light', wantInitialDark: true},
  {name: 'stored-light-overrides-os-dark', storedTheme: 'light', osTheme: 'dark', wantInitialDark: false},
]) {
  runScenario(scenario);
}
