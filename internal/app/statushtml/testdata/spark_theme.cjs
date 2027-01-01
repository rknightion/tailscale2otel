// Run the rendered page's drawSpark in a minimal DOM. A sparkline is redrawn only
// when a poll arrives, so any literal colour written into the SVG would outlive a
// theme toggle (#1840).
const assert = require('node:assert/strict');
const vm = require('node:vm');

const html = require('node:fs').readFileSync(0, 'utf8');
const src = html.match(/function drawSpark\([\s\S]*?\n\}\n/);
assert.ok(src, 'drawSpark not found in the rendered page');

function element() {
  const attrs = {};
  const children = [];
  return {
    attrs,
    children,
    style: {},
    get firstChild() { return children[0]; },
    removeChild(c) { children.splice(children.indexOf(c), 1); },
    appendChild(c) { children.push(c); },
    setAttribute(k, v) { attrs[k] = String(v); },
  };
}

const context = {
  SVGNS: 'http://www.w3.org/2000/svg',
  document: {createElementNS: element},
  cssVar: () => '#00645c',
  svg: element(),
};
vm.createContext(context);
vm.runInContext(src[0] + "drawSpark(svg, [1, 2, 3]);", context);

const line = context.svg.children[0];
assert.ok(line, 'no polyline drawn');
assert.equal(line.attrs.stroke, undefined, 'sparkline carries a stroke colour fixed at draw time');
assert.equal(line.style.stroke, undefined, 'sparkline carries a stroke colour fixed at draw time');
