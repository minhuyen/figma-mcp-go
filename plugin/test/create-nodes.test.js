'use strict';

// Run with: node --test plugin/test/create-nodes.test.js
// create_frame, create_shape and create_text against a stub figma. These tests cover
// the plugin logic only; whether Figma accepts the values is not covered (see CHANGELOG).
const test = require('node:test');
const assert = require('node:assert');
const { load, plain, stubNode } = require('./harness');

// A figma stub that hands out one new node per create* call and counts them.
function creators() {
  const created = [];
  const make = (type) => () => {
    const node = stubNode(type);
    created.push(node);
    return node;
  };
  return {
    created,
    figma: { createFrame: make('FRAME'), createRectangle: make('RECTANGLE'), createEllipse: make('ELLIPSE') },
  };
}

const solid = (color) => [{ type: 'SOLID', color }];

// ── create_frame ──────────────────────────────────────────────────────────────

test('create_frame makes a frame on the current page with every property applied', async () => {
  const { created, figma } = creators();
  const { run, calls, page } = load({}, figma);
  const res = await run('create_frame', {
    name: 'Header', x: 40, y: -20, width: 3840, height: 1646,
    fills: solid('#112233'), cornerRadius: 24, clipsContent: false,
  });
  assert.strictEqual(res.error, undefined);
  const [frame] = created;
  assert.strictEqual(frame.parent, page);
  assert.strictEqual(frame.name, 'Header');
  assert.deepStrictEqual([frame.x, frame.y, frame.width, frame.height], [40, -20, 3840, 1646]);
  assert.strictEqual(frame.fills[0].type, 'SOLID');
  assert.strictEqual(frame.cornerRadius, 24);
  assert.strictEqual(frame.clipsContent, false);
  assert.strictEqual(calls.commitUndo, 1);
  assert.deepStrictEqual(plain(res.data), {
    id: frame.id, name: 'Header', type: 'FRAME', parentId: '0:1', x: 40, y: -20, width: 3840, height: 1646,
  });
});

test('create_frame defaults: name, position, clipsContent true, fills untouched', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  const res = await run('create_frame', { width: 100, height: 50 });
  assert.strictEqual(res.error, undefined);
  const [frame] = created;
  assert.strictEqual(frame.name, 'Frame');
  assert.deepStrictEqual([frame.x, frame.y], [0, 0]);
  assert.strictEqual(frame.clipsContent, true);
  assert.strictEqual('fills' in frame, false);
});

test('create_frame with an empty fills array clears the fills', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  await run('create_frame', { width: 10, height: 10, fills: [] });
  assert.deepStrictEqual(plain(created[0].fills), []);
});

test('create_frame sizes a gradient for the frame it fills', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  await run('create_frame', {
    width: 3840, height: 1646,
    fills: [{ type: 'GRADIENT_LINEAR', angle: 45, stops: [{ color: '#000000', position: 0 }, { color: '#FFFFFF', position: 1 }] }],
  });
  const [[a, b]] = plain(created[0].fills[0].gradientTransform);
  assert.notStrictEqual(a, b, 'a square transform would have equal weights');
});

test('create_frame goes into parentId, relative to it', async () => {
  const { created, figma } = creators();
  const section = stubNode('SECTION', { id: '5:1', parent: null });
  const { run, page } = load({ '5:1': section }, figma);
  section.parent = page;
  const res = await run('create_frame', { parentId: '5:1', x: 10, y: 20, width: 100, height: 100 });
  assert.strictEqual(res.error, undefined);
  assert.strictEqual(created[0].parent, section);
  assert.strictEqual(res.data.parentId, '5:1');
  assert.deepStrictEqual([created[0].x, created[0].y], [10, 20]);
});

test('create_frame loads a parent on another page first', async () => {
  const { figma } = creators();
  let loaded = 0;
  const otherPage = { id: '9:1', type: 'PAGE', parent: null, children: [], loadAsync: async () => { loaded += 1; } };
  const frame = stubNode('FRAME', { id: '9:2', parent: otherPage });
  const { run } = load({ '9:2': frame }, figma);
  const res = await run('create_frame', { parentId: '9:2', width: 10, height: 10 });
  assert.strictEqual(res.error, undefined);
  assert.strictEqual(loaded, 1);
});

for (const [name, params, setup, pattern] of [
  ['a missing parent', { parentId: '9:9' }, () => ({}), /Node not found: 9:9/],
  ['a parent that is not a container', { parentId: '5:1' }, () => ({ '5:1': stubNode('RECTANGLE', { id: '5:1' }) }), /5:1 is RECTANGLE; it must be one of/],
  ['a parent inside an instance', { parentId: '5:2' }, () => {
    const instance = stubNode('INSTANCE', { id: '5:9' });
    return { '5:2': stubNode('FRAME', { id: '5:2', parent: instance }) };
  }, /inside an instance/],
  ['bad fills', { fills: [{ type: 'SOLID', color: 'red' }] }, () => ({}), /fills\[0\]\.color must be #RRGGBB or #RRGGBBAA, got: red/],
  ['a zero width', { width: 0 }, () => ({}), /width must be a number greater than 0/],
  ['a missing height', { height: undefined }, () => ({}), /height must be a number greater than 0/],
  ['a negative corner radius', { cornerRadius: -1 }, () => ({}), /cornerRadius must be a number of 0 or more/],
]) {
  test(`create_frame refuses ${name} before creating anything`, async () => {
    const { created, figma } = creators();
    const { run, calls } = load(setup(), figma);
    const res = await run('create_frame', { width: 100, height: 100, ...params });
    assert.match(res.error, pattern);
    assert.strictEqual(created.length, 0);
    assert.strictEqual(calls.commitUndo, 0);
  });
}

test('create_frame removes the frame when Figma refuses a step', async () => {
  const { created } = creators();
  const { run, calls, figma } = load({}, creators().figma);
  figma.createFrame = () => {
    const node = stubNode('FRAME', { resize() { throw new Error('resize refused'); } });
    created.push(node);
    return node;
  };
  const res = await run('create_frame', { width: 10, height: 10 });
  assert.match(res.error, /resize refused/);
  assert.strictEqual(created[0].removed, true);
  assert.strictEqual(calls.commitUndo, 0);
});

// ── create_shape ──────────────────────────────────────────────────────────────

test('create_shape makes a rectangle with fills, strokes, radius, opacity and effects', async () => {
  const { created, figma } = creators();
  const { run, calls, page } = load({}, figma);
  const res = await run('create_shape', {
    shape: 'RECTANGLE', name: 'Card', x: 5, y: 6, width: 300, height: 200,
    fills: solid('#FFFFFF'), strokes: solid('#000000'), strokeWeight: 3, cornerRadius: 16, opacity: 0.8,
    effects: [{ type: 'DROP_SHADOW', color: '#00000040', offsetY: 8, radius: 16 }],
  });
  assert.strictEqual(res.error, undefined);
  const [rect] = created;
  assert.strictEqual(rect.type, 'RECTANGLE');
  assert.strictEqual(rect.parent, page);
  assert.strictEqual(rect.name, 'Card');
  assert.deepStrictEqual([rect.x, rect.y, rect.width, rect.height], [5, 6, 300, 200]);
  assert.strictEqual(rect.fills.length, 1);
  assert.strictEqual(rect.strokes.length, 1);
  assert.strictEqual(rect.strokeWeight, 3);
  assert.strictEqual(rect.cornerRadius, 16);
  assert.strictEqual(rect.opacity, 0.8);
  assert.strictEqual(rect.effects[0].type, 'DROP_SHADOW');
  assert.strictEqual(calls.commitUndo, 1);
  assert.deepStrictEqual(plain(res.data), {
    id: rect.id, name: 'Card', type: 'RECTANGLE', parentId: '0:1', x: 5, y: 6, width: 300, height: 200,
  });
});

test('create_shape makes an ellipse named Ellipse by default', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  const res = await run('create_shape', { shape: 'ELLIPSE', width: 80, height: 80 });
  assert.strictEqual(res.error, undefined);
  assert.strictEqual(created[0].type, 'ELLIPSE');
  assert.strictEqual(created[0].name, 'Ellipse');
  assert.strictEqual(res.data.type, 'ELLIPSE');
});

test('create_shape names a rectangle Rectangle and leaves unset properties alone', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  await run('create_shape', { shape: 'RECTANGLE', width: 10, height: 10 });
  const [rect] = created;
  assert.strictEqual(rect.name, 'Rectangle');
  for (const key of ['fills', 'strokes', 'strokeWeight', 'cornerRadius', 'opacity', 'effects']) {
    assert.strictEqual(key in rect, false, key);
  }
});

test('create_shape goes into parentId', async () => {
  const { created, figma } = creators();
  const frame = stubNode('FRAME', { id: '5:1' });
  const { run, page } = load({ '5:1': frame }, figma);
  frame.parent = page;
  await run('create_shape', { shape: 'ELLIPSE', parentId: '5:1', width: 10, height: 10 });
  assert.strictEqual(created[0].parent, frame);
});

for (const [name, params, pattern] of [
  ['an unknown shape', { shape: 'STAR' }, /shape must be RECTANGLE or ELLIPSE, got: STAR/],
  ['a corner radius on an ellipse', { shape: 'ELLIPSE', cornerRadius: 4 }, /cornerRadius applies to RECTANGLE only/],
  ['strokeWeight without strokes', { strokeWeight: 2 }, /strokeWeight needs strokes/],
  ['bad strokes', { strokes: [{ type: 'SOLID', color: 'x' }] }, /strokes\[0\]\.color/],
  ['bad effects', { effects: [{ type: 'GLOW', radius: 1 }] }, /effects\[0\]\.type/],
  ['opacity above 1', { opacity: 2 }, /opacity must be a number from 0 to 1/],
  ['a zero height', { height: 0 }, /height must be a number greater than 0/],
]) {
  test(`create_shape refuses ${name} before creating anything`, async () => {
    const { created, figma } = creators();
    const { run } = load({}, figma);
    const res = await run('create_shape', { shape: 'RECTANGLE', width: 10, height: 10, ...params });
    assert.match(res.error, pattern);
    assert.strictEqual(created.length, 0);
  });
}

test('create_shape removes the node when Figma refuses a step', async () => {
  const { created } = creators();
  const { run, figma } = load({}, creators().figma);
  figma.createRectangle = () => {
    const node = stubNode('RECTANGLE');
    Object.defineProperty(node, 'cornerRadius', { set() { throw new Error('radius refused'); } });
    created.push(node);
    return node;
  };
  const res = await run('create_shape', { shape: 'RECTANGLE', width: 10, height: 10, cornerRadius: 4 });
  assert.match(res.error, /radius refused/);
  assert.strictEqual(created[0].removed, true);
});
