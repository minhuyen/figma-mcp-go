'use strict';

// Run with: node --test plugin/test/errors.test.js
const test = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '..', 'code.js'), 'utf8');

function load(extra) {
  const context = vm.createContext({
    __html__: '',
    figma: {
      showUI() {},
      on() {},
      ui: { postMessage() {} },
      root: { name: 'test' },
      currentPage: { selection: [] },
    },
    ...extra,
  });
  vm.runInContext(`${source}\n;globalThis.describeError = describeError; globalThis.handleRequest = handleRequest;`, context);
  return context;
}

test('describeError keeps an Error message', () => {
  assert.strictEqual(load().describeError(new Error('boom')), 'boom');
});

test('describeError reads message from a plain object', () => {
  assert.strictEqual(load().describeError({ message: 'Failed to fetch' }), 'Failed to fetch');
});

test('describeError never answers [object Object]', () => {
  const out = load().describeError({ status: 0 });
  assert.notStrictEqual(out, '[object Object]');
  assert.match(out, /status/);
});

test('describeError passes a string through', () => {
  assert.strictEqual(load().describeError('nope'), 'nope');
});

test('a rejected image fetch names the URL and the CORS header', async () => {
  const ctx = load({ fetch: () => Promise.reject({}) });
  const res = await ctx.handleRequest({ type: 'import_image', requestId: 'r1', params: { imageData: 'http://localhost:8765/a.png' } });
  assert.match(res.error, /http:\/\/localhost:8765\/a\.png/);
  assert.match(res.error, /Access-Control-Allow-Origin/);
  assert.match(res.error, /imagePath/);
});
