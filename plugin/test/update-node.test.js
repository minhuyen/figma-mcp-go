'use strict';

// Run with: node --test plugin/test/update-node.test.js
// update_node against stub nodes. A stub only has the properties its Figma type has, which
// is what the "does not support" check reads. These tests cover the plugin logic; whether
// Figma accepts a value, or throws for a layer inside an instance, is not covered.
const test = require('node:test');
const assert = require('node:assert');
const { load, plain, stubNode } = require('./harness');

const solid = (color) => [{ type: 'SOLID', color }];

// What a rectangle or frame has in Figma, as far as update_node cares.
const shapeProps = () => ({
  fills: [], strokes: [], strokeWeight: 1, cornerRadius: 0, opacity: 1, effects: [], visible: true, rotation: 0,
  rescale(scale) { this.width *= scale; this.height *= scale; },
});
const rect = (id = '1:2', extra = {}) => stubNode('RECTANGLE', { id, ...shapeProps(), ...extra });

async function setup(node, figmaExtra) {
  const env = load({ [node.id]: node }, figmaExtra);
  node.parent = env.page;
  return env;
}

test('update_node changes every field it is given, in one undo step', async () => {
  const node = rect('1:2', { width: 300, height: 200 });
  const { run, calls } = await setup(node);
  const res = await run('update_node', {
    nodeId: '1:2', name: 'Card', x: 40, y: 50, width: 600, height: 400,
    fills: solid('#112233'), strokes: solid('#FFFFFF'), strokeWeight: 4, cornerRadius: 24, opacity: 0.5,
    effects: [{ type: 'LAYER_BLUR', radius: 8 }], visible: false, rotation: 15,
  });
  assert.strictEqual(res.error, undefined);
  assert.strictEqual(node.name, 'Card');
  assert.deepStrictEqual([node.x, node.y, node.width, node.height], [40, 50, 600, 400]);
  assert.strictEqual(node.fills[0].type, 'SOLID');
  assert.strictEqual(node.strokes.length, 1);
  assert.strictEqual(node.strokeWeight, 4);
  assert.strictEqual(node.cornerRadius, 24);
  assert.strictEqual(node.opacity, 0.5);
  assert.strictEqual(node.effects[0].type, 'LAYER_BLUR');
  assert.strictEqual(node.visible, false);
  assert.strictEqual(node.rotation, 15);
  assert.strictEqual(calls.commitUndo, 1);
  assert.deepStrictEqual(plain(res.data).updated, [
    'name', 'x', 'y', 'width', 'height', 'fills', 'strokes', 'strokeWeight', 'cornerRadius', 'opacity', 'effects', 'visible', 'rotation',
  ]);
  assert.strictEqual(res.data.id, '1:2');
  assert.strictEqual(res.data.width, 600);
});

test('update_node leaves the fields it is not given alone', async () => {
  const node = rect('1:2', { width: 300, height: 200, x: 7, fills: solid('#000000') });
  const { run } = await setup(node);
  await run('update_node', { nodeId: '1:2', name: 'Only name' });
  assert.deepStrictEqual([node.x, node.width, node.height], [7, 300, 200]);
  assert.strictEqual(node.fills[0].color, '#000000');
});

test('update_node with only width keeps the height, and the other way round', async () => {
  const node = rect('1:2', { width: 300, height: 200 });
  const { run } = await setup(node);
  await run('update_node', { nodeId: '1:2', width: 500 });
  assert.deepStrictEqual([node.width, node.height], [500, 200]);
  await run('update_node', { nodeId: '1:2', height: 100 });
  assert.deepStrictEqual([node.width, node.height], [500, 100]);
});

test('update_node scale rescales an instance proportionally and then moves it', async () => {
  const instance = stubNode('INSTANCE', { id: '7:1', width: 1000, height: 2000, x: 0, y: 0, ...shapeProps() });
  const { run } = await setup(instance);
  const res = await run('update_node', { nodeId: '7:1', scale: 0.5, x: 120, y: 80 });
  assert.strictEqual(res.error, undefined);
  assert.deepStrictEqual([instance.width, instance.height, instance.x, instance.y], [500, 1000, 120, 80]);
});

test('update_node with a width on a TEXT node keeps the height automatic', async () => {
  const text = stubNode('TEXT', {
    id: '3:1', ...{ fills: [], strokes: [], strokeWeight: 0, opacity: 1, effects: [], visible: true, rotation: 0 },
    textAutoResize: 'WIDTH_AND_HEIGHT',
    resize(w, h) { this.width = w; this.height = h; this.textAutoResize = 'NONE'; },
  });
  const { run } = await setup(text);
  await run('update_node', { nodeId: '3:1', width: 800 });
  assert.strictEqual(text.width, 800);
  assert.strictEqual(text.textAutoResize, 'HEIGHT');
});

test('update_node sizes a gradient for the size the node ends up with', async () => {
  const node = rect('1:2', { width: 100, height: 100 });
  const { run } = await setup(node);
  await run('update_node', {
    nodeId: '1:2', width: 3840, height: 1646,
    fills: [{ type: 'GRADIENT_LINEAR', angle: 45, stops: [{ color: '#000000', position: 0 }, { color: '#FFFFFF', position: 1 }] }],
  });
  const [[a, b]] = plain(node.fills[0].gradientTransform);
  assert.notStrictEqual(a, b);
});

test('update_node with an empty fills array clears the fills', async () => {
  const node = rect('1:2', { fills: solid('#000000') });
  const { run } = await setup(node);
  await run('update_node', { nodeId: '1:2', fills: [] });
  assert.deepStrictEqual(plain(node.fills), []);
});

test('update_node strokeWeight alone works on a node that has strokes', async () => {
  const node = rect('1:2', { strokes: solid('#000000') });
  const { run } = await setup(node);
  const res = await run('update_node', { nodeId: '1:2', strokeWeight: 6 });
  assert.strictEqual(res.error, undefined);
  assert.strictEqual(node.strokeWeight, 6);
});

// ── refusals: nothing is applied ──────────────────────────────────────────────

test('update_node refuses a field the node type does not support and applies nothing', async () => {
  const group = stubNode('GROUP', { id: '4:1', opacity: 1, effects: [], visible: true, rotation: 0, name: 'Group' });
  const { run, calls } = await setup(group);
  const res = await run('update_node', { nodeId: '4:1', name: 'Renamed', opacity: 0.5, fills: solid('#000000'), cornerRadius: 4 });
  assert.match(res.error, /Node 4:1 is a GROUP and does not support fills, cornerRadius/);
  assert.strictEqual(group.name, 'Group');
  assert.strictEqual(group.opacity, 1);
  assert.strictEqual(calls.commitUndo, 0);
});

test('update_node refuses a corner radius on an ellipse', async () => {
  const ellipse = stubNode('ELLIPSE', { id: '4:2', ...shapeProps() });
  const { run } = await setup(ellipse);
  const res = await run('update_node', { nodeId: '4:2', cornerRadius: 8 });
  assert.match(res.error, /ELLIPSE and does not support cornerRadius/);
  assert.strictEqual(ellipse.cornerRadius, 0);
});

test('update_node refuses size on a node that cannot be resized', async () => {
  const node = stubNode('GROUP', { id: '4:3', resize: undefined });
  const { run } = await setup(node);
  const res = await run('update_node', { nodeId: '4:3', width: 10 });
  assert.match(res.error, /GROUP and does not support width/);
});

test('update_node refuses scale on a node that cannot rescale', async () => {
  const node = stubNode('SECTION', { id: '4:4', fills: [] });
  const { run } = await setup(node);
  const res = await run('update_node', { nodeId: '4:4', scale: 2 });
  assert.match(res.error, /SECTION and does not support scale/);
});

for (const [name, params, pattern] of [
  ['scale with width', { scale: 2, width: 10 }, /scale cannot be combined with width or height/],
  ['scale with height', { scale: 2, height: 10 }, /scale cannot be combined with width or height/],
  ['a zero scale', { scale: 0 }, /scale must be a number greater than 0/],
  ['a zero width', { width: 0 }, /width must be a number greater than 0/],
  ['an empty name', { name: '' }, /name must be a non-empty string/],
  ['x that is not a number', { x: '1' }, /x must be a number/],
  ['bad fills', { fills: [{ type: 'SOLID', color: 'red' }] }, /fills\[0\]\.color must be #RRGGBB or #RRGGBBAA, got: red/],
  ['bad strokes', { strokes: [{ type: 'SOLID' }] }, /strokes\[0\]\.color/],
  ['bad effects', { effects: [{ type: 'GLOW', radius: 1 }] }, /effects\[0\]\.type/],
  ['a negative strokeWeight', { strokeWeight: -1 }, /strokeWeight must be a number of 0 or more/],
  ['a negative cornerRadius', { cornerRadius: -1 }, /cornerRadius must be a number of 0 or more/],
  ['opacity above 1', { opacity: 2 }, /opacity must be a number from 0 to 1/],
  ['visible that is not a boolean', { visible: 'no' }, /visible must be a boolean/],
  ['rotation that is not a number', { rotation: '45' }, /rotation must be a number/],
  ['nothing to change', {}, /pass at least one of name, x, y, width, height, scale/],
]) {
  test(`update_node refuses ${name} and applies nothing`, async () => {
    const node = rect('1:2', { width: 300, height: 200 });
    const { run, calls } = await setup(node);
    const base = name === 'nothing to change' ? { nodeId: '1:2' } : { nodeId: '1:2', name: 'Renamed' };
    const res = await run('update_node', { ...base, ...params });
    assert.match(res.error, pattern);
    assert.strictEqual(node.name, 'RECTANGLE');
    assert.strictEqual(node.width, 300);
    assert.strictEqual(calls.commitUndo, 0);
  });
}

test('update_node refuses a missing node', async () => {
  const { run } = load({});
  const res = await run('update_node', { nodeId: '9:9', name: 'x' });
  assert.match(res.error, /Node not found: 9:9/);
});

test('update_node refuses a missing nodeId', async () => {
  const { run } = load({});
  const res = await run('update_node', { name: 'x' });
  assert.match(res.error, /nodeId is required/);
});

test('update_node refuses a page', async () => {
  const nodes = {};
  const env = load(nodes);
  nodes['0:1'] = env.page;
  const res = await env.run('update_node', { nodeId: '0:1', name: 'x' });
  assert.match(res.error, /0:1 is a PAGE/);
});

// ── layers inside an instance ─────────────────────────────────────────────────

function instanceLayer(extra = {}) {
  const instance = stubNode('INSTANCE', { id: '33:1361' });
  return rect('I33:1361;2381:13006', { parent: instance, ...extra });
}

test('update_node can fill a layer inside an instance (Figma allows paint overrides)', async () => {
  const layer = instanceLayer();
  const { run } = load({ [layer.id]: layer });
  const res = await run('update_node', { nodeId: layer.id, fills: solid('#FF0000') });
  assert.strictEqual(res.error, undefined);
  assert.strictEqual(layer.fills[0].type, 'SOLID');
});

test('update_node passes geometry changes on an instance layer to Figma instead of refusing them', async () => {
  const layer = instanceLayer();
  const { run } = load({ [layer.id]: layer });
  const res = await run('update_node', { nodeId: layer.id, x: 10, width: 50 });
  assert.strictEqual(res.error, undefined);
  assert.deepStrictEqual([layer.x, layer.width], [10, 50]);
});

// ── Figma throws midway: everything already applied is put back ───────────────

test('update_node puts every earlier change back when Figma refuses a later one', async () => {
  const node = rect('1:2', { width: 300, height: 200, x: 5, y: 6, fills: solid('#000000') });
  Object.defineProperty(node, 'opacity', { get: () => 1, set() { throw new Error('opacity refused'); } });
  const { run, calls } = await setup(node);
  const res = await run('update_node', { nodeId: '1:2', name: 'Renamed', x: 99, width: 10, height: 10, fills: solid('#FFFFFF'), opacity: 0.5 });
  assert.match(res.error, /opacity refused/);
  assert.strictEqual(node.name, 'RECTANGLE');
  assert.deepStrictEqual([node.x, node.y, node.width, node.height], [5, 6, 300, 200]);
  assert.strictEqual(node.fills[0].color, '#000000');
  assert.strictEqual(calls.commitUndo, 0);
});

test('update_node puts a scale back when a later step is refused', async () => {
  const node = stubNode('INSTANCE', { id: '7:1', width: 1000, height: 2000, ...shapeProps() });
  Object.defineProperty(node, 'visible', { get: () => true, set() { throw new Error('visible refused'); } });
  const { run } = await setup(node);
  const res = await run('update_node', { nodeId: '7:1', scale: 0.5, visible: false });
  assert.match(res.error, /visible refused/);
  assert.ok(Math.abs(node.width - 1000) < 1e-9 && Math.abs(node.height - 2000) < 1e-9);
});
