'use strict';

// Run with: node --test plugin/test/delete-and-text-style.test.js
const test = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '..', 'code.js'), 'utf8');

// load runs code.js against a stub figma whose getNodeByIdAsync serves `nodes`.
function load(nodes, figmaExtra = {}) {
  const calls = { commitUndo: 0 };
  const figma = {
    showUI() {},
    on() {},
    ui: { postMessage() {} },
    root: { name: 'test' },
    currentPage: { selection: [] },
    getNodeByIdAsync: async (id) => nodes[id] || null,
    commitUndo() { calls.commitUndo += 1; },
    ...figmaExtra,
  };
  const context = vm.createContext({ __html__: '', figma });
  vm.runInContext(`${source}\n;globalThis.handleRequest = handleRequest;`, context);
  const run = (type, params) => context.handleRequest({ type, requestId: 'r', params });
  return { run, calls };
}

const page = { id: '0:1', type: 'PAGE', name: 'Page', parent: null };
function node(id, extra = {}) {
  return { id, name: `n${id}`, type: 'FRAME', parent: page, removed: false, remove() { this.removed = true; }, ...extra };
}

// ── delete_nodes ──────────────────────────────────────────────────────────────

test('delete_nodes removes every node and reports what it removed', async () => {
  const a = node('1:2');
  const b = node('1:3', { type: 'TEXT', name: 'Caption' });
  const { run, calls } = load({ '1:2': a, '1:3': b });
  const res = await run('delete_nodes', { nodeIds: ['1:2', '1:3'] });
  assert.strictEqual(res.error, undefined);
  assert.ok(a.removed && b.removed);
  assert.deepStrictEqual(JSON.parse(JSON.stringify(res.data.deleted)), [
    { id: '1:2', name: 'n1:2', type: 'FRAME' },
    { id: '1:3', name: 'Caption', type: 'TEXT' },
  ]);
  assert.strictEqual(calls.commitUndo, 1);
});

test('delete_nodes refuses a page before removing anything', async () => {
  const a = node('1:2');
  const { run } = load({ '1:2': a, '0:1': page });
  const res = await run('delete_nodes', { nodeIds: ['1:2', '0:1'] });
  assert.match(res.error, /0:1 is a PAGE/);
  assert.strictEqual(a.removed, false);
});

test('delete_nodes refuses a missing node before removing anything', async () => {
  const a = node('1:2');
  const { run } = load({ '1:2': a });
  const res = await run('delete_nodes', { nodeIds: ['1:2', '9:9'] });
  assert.match(res.error, /Node not found: 9:9/);
  assert.strictEqual(a.removed, false);
});

test('delete_nodes refuses a layer inside an instance', async () => {
  const instance = node('5:1', { type: 'INSTANCE' });
  const inner = node('I5:1;2:3', { parent: instance });
  const { run } = load({ 'I5:1;2:3': inner });
  const res = await run('delete_nodes', { nodeIds: ['I5:1;2:3'] });
  assert.match(res.error, /inside an instance/);
  assert.strictEqual(inner.removed, false);
});

test('delete_nodes skips a node already removed with its listed parent', async () => {
  const parent = node('1:2');
  const child = node('1:3', { parent });
  parent.remove = function () { this.removed = true; child.removed = true; };
  const { run } = load({ '1:2': parent, '1:3': child });
  const res = await run('delete_nodes', { nodeIds: ['1:2', '1:3'] });
  assert.strictEqual(res.error, undefined);
  assert.strictEqual(res.data.count, 2);
});

// ── set_text_style ────────────────────────────────────────────────────────────

const available = [
  { fontName: { family: 'SF Pro Display', style: 'Medium' } },
  { fontName: { family: 'SF Pro Display', style: 'Bold' } },
  { fontName: { family: 'Inter', style: 'Regular' } },
];
const fontStubs = (loaded) => ({
  loadFontAsync: async (f) => {
    if (!available.some((a) => a.fontName.family === f.family && a.fontName.style === f.style)) {
      throw new Error(`The font "${f.family} ${f.style}" could not be loaded`);
    }
    loaded.push(`${f.family} ${f.style}`);
  },
  listAvailableFontsAsync: async () => available,
});
function textNode(extra = {}) {
  return node('2:1', {
    type: 'TEXT',
    characters: 'SLEEP BETTER',
    hasMissingFont: false,
    fontName: { family: 'SF Pro Display', style: 'Medium' },
    fontSize: 42,
    getRangeAllFontNames() { return [this.fontName]; },
    ...extra,
  });
}

test('set_text_style changes family, style and size after loading both fonts', async () => {
  const loaded = [];
  const t = textNode();
  const { run, calls } = load({ '2:1': t }, fontStubs(loaded));
  const res = await run('set_text_style', { nodeId: '2:1', fontFamily: 'SF Pro Display', fontStyle: 'Bold', fontSize: 48 });
  assert.strictEqual(res.error, undefined);
  assert.deepStrictEqual(JSON.parse(JSON.stringify(t.fontName)), { family: 'SF Pro Display', style: 'Bold' });
  assert.strictEqual(t.fontSize, 48);
  assert.ok(loaded.includes('SF Pro Display Medium') && loaded.includes('SF Pro Display Bold'));
  assert.strictEqual(res.data.fontSize, 48);
  assert.strictEqual(calls.commitUndo, 1);
});

test('set_text_style with only fontStyle keeps the family', async () => {
  const t = textNode();
  const { run } = load({ '2:1': t }, fontStubs([]));
  await run('set_text_style', { nodeId: '2:1', fontStyle: 'Bold' });
  assert.deepStrictEqual(JSON.parse(JSON.stringify(t.fontName)), { family: 'SF Pro Display', style: 'Bold' });
  assert.strictEqual(t.fontSize, 42);
});

test('set_text_style names a missing font and lists the styles that exist', async () => {
  const t = textNode();
  const { run } = load({ '2:1': t }, fontStubs([]));
  const res = await run('set_text_style', { nodeId: '2:1', fontStyle: 'Heavy' });
  assert.match(res.error, /SF Pro Display Heavy/);
  assert.match(res.error, /Medium, Bold/);
  assert.deepStrictEqual(JSON.parse(JSON.stringify(t.fontName)), { family: 'SF Pro Display', style: 'Medium' });
});

test('set_text_style needs fontFamily when the node mixes families', async () => {
  const mixed = Symbol('mixed');
  const t = textNode({
    fontName: mixed,
    getRangeAllFontNames() { return [{ family: 'SF Pro Display', style: 'Medium' }, { family: 'Inter', style: 'Regular' }]; },
  });
  const { run } = load({ '2:1': t, }, { ...fontStubs([]), mixed });
  const res = await run('set_text_style', { nodeId: '2:1', fontStyle: 'Bold' });
  assert.match(res.error, /mixes fonts/);
});

test('set_text_style refuses a node that is not TEXT', async () => {
  const { run } = load({ '1:2': node('1:2') }, fontStubs([]));
  const res = await run('set_text_style', { nodeId: '1:2', fontSize: 40 });
  assert.match(res.error, /not TEXT/);
});
