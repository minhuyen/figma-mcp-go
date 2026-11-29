'use strict';

// Run with: node --test plugin/test/serialize.test.js
// code.js has no exports and no build step, so it is run in a vm context with a
// stubbed `figma` and the serializer is read back from that same script.
const test = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '..', 'code.js'), 'utf8');
const context = vm.createContext({
  __html__: '',
  figma: {
    showUI() {},
    on() {},
    ui: { postMessage() {} },
    root: { name: 'test' },
    currentPage: { selection: [] },
  },
});
vm.runInContext(`${source}\n;globalThis.serializeNode = serializeNode;`, context);
// Cross-realm objects fail deepStrictEqual's prototype check, so compare as JSON.
const serialize = (node) => JSON.parse(JSON.stringify(context.serializeNode(node)));

const rect = (extra) => ({ id: '1:2', name: 'Screen Shape', type: 'RECTANGLE', x: 0, y: 0, width: 10, height: 20, ...extra });

test('a visible node has no visible key', () => {
  const out = serialize(rect({ visible: true, fills: [] }));
  assert.strictEqual('visible' in out, false);
});

test('a hidden node reports visible: false', () => {
  const out = serialize(rect({ visible: false, fills: [] }));
  assert.strictEqual(out.visible, false);
});

test('an image fill is kept as type, scaleMode and imageHash, never bytes', () => {
  const out = serialize(rect({
    visible: true,
    fills: [{ type: 'IMAGE', visible: true, opacity: 1, scaleMode: 'FILL', imageHash: 'abc123', imageTransform: [[1, 0, 0], [0, 1, 0]] }],
  }));
  assert.deepStrictEqual(out.styles.fills, [{ type: 'IMAGE', scaleMode: 'FILL', imageHash: 'abc123' }]);
});

test('a hidden image paint reports visible: false', () => {
  const out = serialize(rect({ fills: [{ type: 'IMAGE', visible: false, scaleMode: 'FIT', imageHash: 'h' }] }));
  assert.deepStrictEqual(out.styles.fills, [{ type: 'IMAGE', scaleMode: 'FIT', imageHash: 'h', visible: false }]);
});

test('a null imageHash (image still loading) is still reported as an IMAGE paint', () => {
  const out = serialize(rect({ fills: [{ type: 'IMAGE', scaleMode: 'FILL', imageHash: null }] }));
  assert.strictEqual(out.styles.fills.length, 1);
  assert.strictEqual(out.styles.fills[0].type, 'IMAGE');
});

test('solid fills are unchanged and sit beside image fills', () => {
  const out = serialize(rect({
    fills: [
      { type: 'SOLID', color: { r: 1, g: 0, b: 0 }, opacity: 0.5 },
      { type: 'IMAGE', scaleMode: 'FILL', imageHash: 'h' },
    ],
  }));
  assert.deepStrictEqual(out.styles.fills, [
    { type: 'SOLID', color: '#ff0000', opacity: 0.5 },
    { type: 'IMAGE', scaleMode: 'FILL', imageHash: 'h' },
  ]);
});

test('children report their own visibility', () => {
  const out = serialize({
    id: '1:1', name: 'Mockup', type: 'INSTANCE', x: 0, y: 0, width: 1, height: 1, visible: true,
    children: [rect({ id: '1:2', visible: false, fills: [] }), rect({ id: '1:3', visible: true, fills: [{ type: 'IMAGE', scaleMode: 'FILL', imageHash: 'h' }] })],
  });
  assert.strictEqual(out.children[0].visible, false);
  assert.strictEqual('visible' in out.children[1], false);
  assert.strictEqual(out.children[1].styles.fills[0].type, 'IMAGE');
});
