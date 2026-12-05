'use strict';

// Shared by the create/update tests (not a test file itself: CI globs *.test.js).
// code.js has no exports, so it is run in a vm context against a stub `figma`.
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '..', 'code.js'), 'utf8');

// Cross-realm objects fail deepStrictEqual's prototype check, so compare as JSON.
const plain = (value) => JSON.parse(JSON.stringify(value));

// load runs code.js against a stub figma whose getNodeByIdAsync serves `nodes`.
// `figmaExtra` adds or overrides members of the stub (createFrame, loadFontAsync, ...).
function load(nodes = {}, figmaExtra = {}) {
  const calls = { commitUndo: 0 };
  const page = stubPage();
  const figma = {
    showUI() {},
    on() {},
    ui: { postMessage() {} },
    root: { name: 'test' },
    currentPage: page,
    getNodeByIdAsync: async (id) => nodes[id] || null,
    commitUndo() { calls.commitUndo += 1; },
    ...figmaExtra,
  };
  const context = vm.createContext({ __html__: '', figma });
  vm.runInContext(
    `${source}\n;globalThis.handleRequest = handleRequest;`
      + 'globalThis.gradientTransformFromAngle = gradientTransformFromAngle;'
      + 'globalThis.buildPaints = buildPaints;'
      + 'globalThis.buildEffects = buildEffects;',
    context,
  );
  const run = (type, params) => context.handleRequest({ type, requestId: 'r', params });
  return { run, calls, context, figma, page };
}

// A stub of what figma.createFrame()/createRectangle()/... return: a container-ish node
// that records appendChild, resize and remove.
let nextId = 100;
function stubNode(type, extra = {}) {
  const node = {
    id: `${nextId++}:1`,
    type,
    name: type,
    parent: null,
    removed: false,
    x: 0,
    y: 0,
    width: 100,
    height: 100,
    children: [],
    appendChild(child) {
      if (child.parent) child.parent.children = child.parent.children.filter((c) => c !== child);
      child.parent = this;
      this.children.push(child);
    },
    resize(w, h) { this.width = w; this.height = h; },
    remove() { this.removed = true; if (this.parent) this.parent.children = this.parent.children.filter((c) => c !== this); },
    ...extra,
  };
  return node;
}

// The current page. Its loadAsync is only called for a page that is not the current one.
function stubPage() {
  return {
    id: '0:1',
    type: 'PAGE',
    name: 'Page',
    parent: null,
    children: [],
    selection: [],
    appendChild(child) {
      if (child.parent) child.parent.children = child.parent.children.filter((c) => c !== child);
      child.parent = this;
      this.children.push(child);
    },
    loadAsync: async () => {},
  };
}

module.exports = { load, plain, stubNode, stubPage };
