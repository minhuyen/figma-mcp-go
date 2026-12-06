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
    figma: { createFrame: make('FRAME'), createRectangle: make('RECTANGLE'), createEllipse: make('ELLIPSE'), createVector: make('VECTOR') },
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
  ['an unknown shape', { shape: 'STAR' }, /shape must be RECTANGLE, ELLIPSE or VECTOR, got: STAR/],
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

// ── create_shape VECTOR ───────────────────────────────────────────────────────

// Parses Figma path data back into numbers, so comparisons tolerate rounding.
const numbersOf = (data) => data.split(/\s+/).filter((t) => !/^[A-Z]$/.test(t)).map(Number);
const commandsOf = (data) => data.split(/\s+/).filter((t) => /^[A-Z]$/.test(t)).join('');
const assertClose = (actual, expected, eps = 1e-3) => {
  assert.strictEqual(actual.length, expected.length, `${actual} vs ${expected}`);
  actual.forEach((v, i) => assert.ok(Math.abs(v - expected[i]) <= eps, `index ${i}: ${actual} vs ${expected}`));
};

test('create_shape VECTOR sets the path at the origin of its bounding box and places it at x, y', async () => {
  const { created, figma } = creators();
  const { run, calls, page } = load({}, figma);
  const res = await run('create_shape', {
    shape: 'VECTOR', name: 'Arrow', x: 30, y: 40, path: 'M10 20 L30 20 L20 35 Z',
    fills: solid('#FF0000'), strokes: solid('#000000'), strokeWeight: 2, opacity: 0.5,
  });
  assert.strictEqual(res.error, undefined);
  const [vector] = created;
  assert.strictEqual(vector.type, 'VECTOR');
  assert.strictEqual(vector.parent, page);
  assert.strictEqual(vector.name, 'Arrow');
  assert.deepStrictEqual(plain(vector.vectorPaths), [{ windingRule: 'NONZERO', data: 'M 0 0 L 20 0 L 10 15 Z' }]);
  assert.deepStrictEqual([vector.x, vector.y], [30, 40]);
  assert.strictEqual(vector.fills[0].type, 'SOLID');
  assert.strictEqual(vector.strokeWeight, 2);
  assert.strictEqual(vector.opacity, 0.5);
  assert.strictEqual(calls.commitUndo, 1);
});

test('create_shape VECTOR names the layer Vector and passes windingRule', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  await run('create_shape', { shape: 'VECTOR', path: 'M0 0 L1 0 L1 1 Z', windingRule: 'EVENODD' });
  assert.strictEqual(created[0].name, 'Vector');
  assert.strictEqual(created[0].vectorPaths[0].windingRule, 'EVENODD');
});

test('create_shape VECTOR converts relative, H/V and S/T commands to absolute M/L/C/Q', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  const res = await run('create_shape', { shape: 'VECTOR', path: 'm0 0h10v10H0V0zm2 2c1 0 2 1 2 2s1 2 2 2q1 0 1 1t1 1' });
  assert.strictEqual(res.error, undefined);
  const { data } = created[0].vectorPaths[0];
  assert.strictEqual(commandsOf(data), 'MLLLLZMCCQQ');
  assertClose(numbersOf(data), [
    0, 0, 10, 0, 10, 10, 0, 10, 0, 0,
    2, 2, 3, 2, 4, 3, 4, 4, // c
    4, 5, 5, 6, 6, 6, // s: first control reflects (4,3) about (4,4)
    7, 6, 7, 7, // q
    7, 8, 8, 8, // t: control reflects (7,6) about (7,7)
  ]);
});

test('create_shape VECTOR starts a new subpath at the start point when a command follows Z', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  await run('create_shape', { shape: 'VECTOR', path: 'M0 0 L4 0 L4 4 Z L0 4' });
  assert.strictEqual(created[0].vectorPaths[0].data, 'M 0 0 L 4 0 L 4 4 Z M 0 0 L 0 4');
});

test('create_shape VECTOR reads compact numbers and arc flags', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  const res = await run('create_shape', { shape: 'VECTOR', path: 'M0,0L.5.5-1e1,2a5 5 0 1110 0' });
  assert.strictEqual(res.error, undefined);
  assert.match(commandsOf(created[0].vectorPaths[0].data), /^MLLC+$/);
});

test('create_shape VECTOR turns an arc into cubic curves on the circle', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  // Upper half of a circle of radius 10 centred on (10, 10).
  await run('create_shape', { shape: 'VECTOR', path: 'M0 10 A10 10 0 0 1 20 10' });
  const { data } = created[0].vectorPaths[0];
  assert.strictEqual(commandsOf(data), 'MCC');
  const n = numbersOf(data);
  // The bounding box is the half circle: 20 wide, 10 high, so the centre moves to (10, 10).
  assertClose([n[0], n[1]], [0, 10]);
  assertClose([n[6], n[7]], [10, 0]); // the top of the circle
  assertClose([n[12], n[13]], [20, 10]);
  const k = 10 * 0.5522847;
  assertClose(n.slice(2, 6), [0, 10 - k, 10 - k, 0]);
});

test('create_shape VECTOR measures curves by their extent, not their control points', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  // The control points reach y=-10 but the curve only reaches y=-7.5.
  await run('create_shape', { shape: 'VECTOR', path: 'M0 0 C0 -10 10 -10 10 0' });
  assertClose(numbersOf(created[0].vectorPaths[0].data), [0, 7.5, 0, -2.5, 10, -2.5, 10, 7.5]);
});

test('create_shape VECTOR drops a moveto that draws nothing, so it does not stretch the box', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  await run('create_shape', { shape: 'VECTOR', path: 'M50 50 M0 0 L10 10 M100 100', width: 20 });
  assert.strictEqual(created[0].vectorPaths[0].data, 'M 0 0 L 20 20');
});

test('create_shape VECTOR scales the path to width and height', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  await run('create_shape', { shape: 'VECTOR', path: 'M2 2 L22 2 L22 12 Z', width: 40, height: 40 });
  assert.strictEqual(created[0].vectorPaths[0].data, 'M 0 0 L 40 0 L 40 40 Z');
});

test('create_shape VECTOR with only width scales proportionally', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  await run('create_shape', { shape: 'VECTOR', path: 'M0 0 L20 0 L20 10 Z', width: 10 });
  assert.strictEqual(created[0].vectorPaths[0].data, 'M 0 0 L 10 0 L 10 5 Z');
});

test('create_shape VECTOR sizes a gradient for the scaled path', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  await run('create_shape', {
    shape: 'VECTOR', path: 'M0 0 L10 0 L10 10 Z', width: 400, height: 100,
    fills: [{ type: 'GRADIENT_LINEAR', angle: 45, stops: [{ color: '#000000', position: 0 }, { color: '#FFFFFF', position: 1 }] }],
  });
  const [[a, b]] = plain(created[0].fills[0].gradientTransform);
  assert.notStrictEqual(a, b, 'a square transform would have equal weights');
});

for (const [name, params, pattern] of [
  ['a missing path', {}, /path is required for VECTOR/],
  ['a path that does not start with M', { path: 'L0 0' }, /path must start with M/],
  ['an unknown command', { path: 'M0 0 X1 1' }, /unknown command X at character 5/],
  ['a missing number', { path: 'M0 0 L1' }, /expected a number at character 7/],
  ['a bad arc flag', { path: 'M0 0 A1 1 0 2 1 5 5' }, /expected an arc flag 0 or 1/],
  ['a number out of range', { path: 'M0 0 L1e400 0' }, /number out of range at character 6/],
  ['a path that draws nothing', { path: 'M5 5 M6 6 Z' }, /path draws nothing/],
  ['height on a flat path', { path: 'M0 0 L10 0', height: 5 }, /the path has no height to scale/],
  ['a bad windingRule', { path: 'M0 0 L1 1', windingRule: 'ODD' }, /windingRule must be NONZERO or EVENODD, got: ODD/],
  ['a corner radius', { path: 'M0 0 L1 1', cornerRadius: 2 }, /cornerRadius applies to RECTANGLE only/],
  ['a zero width', { path: 'M0 0 L1 1', width: 0 }, /width must be a number greater than 0/],
]) {
  test(`create_shape VECTOR refuses ${name} before creating anything`, async () => {
    const { created, figma } = creators();
    const { run } = load({}, figma);
    const res = await run('create_shape', { shape: 'VECTOR', ...params });
    assert.match(res.error, pattern);
    assert.strictEqual(created.length, 0);
  });
}

test('create_shape refuses path on a rectangle', async () => {
  const { created, figma } = creators();
  const { run } = load({}, figma);
  const res = await run('create_shape', { shape: 'RECTANGLE', width: 10, height: 10, path: 'M0 0 L1 1' });
  assert.match(res.error, /path applies to VECTOR only/);
  assert.strictEqual(created.length, 0);
});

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

// ── create_text ───────────────────────────────────────────────────────────────

const installed = [
  { fontName: { family: 'Inter', style: 'Regular' } },
  { fontName: { family: 'Inter', style: 'Bold' } },
  { fontName: { family: 'SF Pro Display', style: 'Medium' } },
];

// A figma stub for text: a createText that makes text nodes which, like Figma, refuse
// characters until their font is loaded, and whose resize drops auto-resize to NONE.
function textCreators() {
  const created = [];
  const loaded = [];
  const figma = {
    loadFontAsync: async (font) => {
      if (!installed.some((f) => f.fontName.family === font.family && f.fontName.style === font.style)) {
        throw new Error(`The font "${font.family} ${font.style}" could not be loaded`);
      }
      loaded.push(`${font.family} ${font.style}`);
    },
    listAvailableFontsAsync: async () => installed,
    createText: () => {
      let characters = '';
      const node = stubNode('TEXT', {
        fontName: { family: 'Inter', style: 'Regular' },
        textAutoResize: 'WIDTH_AND_HEIGHT',
        resize(w, h) { this.width = w; this.height = h; this.textAutoResize = 'NONE'; },
      });
      Object.defineProperty(node, 'characters', {
        get: () => characters,
        set(value) {
          const key = `${node.fontName.family} ${node.fontName.style}`;
          if (!loaded.includes(key)) throw new Error(`Cannot write characters before loading ${key}`);
          characters = value;
        },
      });
      created.push(node);
      return node;
    },
  };
  return { created, loaded, figma };
}

test('create_text uses Inter Regular, black, auto width by default', async () => {
  const { created, loaded, figma } = textCreators();
  const { run, calls, page } = load({}, figma);
  const res = await run('create_text', { text: 'Track gold live', fontSize: 64, x: 12, y: 34 });
  assert.strictEqual(res.error, undefined);
  const [text] = created;
  assert.deepStrictEqual(loaded, ['Inter Regular']);
  assert.strictEqual(text.parent, page);
  assert.strictEqual(text.characters, 'Track gold live');
  assert.deepStrictEqual(plain(text.fontName), { family: 'Inter', style: 'Regular' });
  assert.strictEqual(text.fontSize, 64);
  assert.strictEqual(text.fills[0].type, 'SOLID');
  assert.deepStrictEqual(plain(text.fills[0].color), { r: 0, g: 0, b: 0 });
  assert.strictEqual(text.textAutoResize, 'WIDTH_AND_HEIGHT');
  assert.deepStrictEqual([text.x, text.y], [12, 34]);
  assert.strictEqual('textAlignHorizontal' in text, false);
  assert.strictEqual(calls.commitUndo, 1);
  assert.strictEqual(res.data.id, text.id);
  assert.strictEqual(res.data.type, 'TEXT');
  assert.strictEqual(res.data.parentId, '0:1');
});

test('create_text with a width wraps: fixed width, auto height', async () => {
  const { created, figma } = textCreators();
  const { run } = load({}, figma);
  const res = await run('create_text', { text: 'A long headline', fontSize: 96, width: 1200 });
  assert.strictEqual(res.error, undefined);
  assert.strictEqual(created[0].width, 1200);
  assert.strictEqual(created[0].textAutoResize, 'HEIGHT');
});

test('create_text applies family, style, alignment, line height, letter spacing, fills and name', async () => {
  const { created, loaded, figma } = textCreators();
  const { run } = load({}, figma);
  const res = await run('create_text', {
    text: 'Headline', name: 'Hero', fontFamily: 'Inter', fontStyle: 'Bold', fontSize: 120,
    fills: [{ type: 'SOLID', color: '#FFFFFF' }], textAlignHorizontal: 'CENTER', lineHeight: 130, letterSpacing: -1.5,
  });
  assert.strictEqual(res.error, undefined);
  const [text] = created;
  assert.ok(loaded.includes('Inter Bold'));
  assert.deepStrictEqual(plain(text.fontName), { family: 'Inter', style: 'Bold' });
  assert.strictEqual(text.name, 'Hero');
  assert.strictEqual(text.textAlignHorizontal, 'CENTER');
  assert.deepStrictEqual(plain(text.lineHeight), { value: 130, unit: 'PIXELS' });
  assert.deepStrictEqual(plain(text.letterSpacing), { value: -1.5, unit: 'PIXELS' });
  assert.deepStrictEqual(plain(text.fills[0].color), { r: 1, g: 1, b: 1 });
});

test('create_text goes into parentId', async () => {
  const { created, figma } = textCreators();
  const frame = stubNode('FRAME', { id: '5:1' });
  const { run, page } = load({ '5:1': frame }, figma);
  frame.parent = page;
  await run('create_text', { text: 'Hi', fontSize: 12, parentId: '5:1' });
  assert.strictEqual(created[0].parent, frame);
});

test('create_text refuses a missing style and lists the installed styles of the family', async () => {
  const { created, figma } = textCreators();
  const { run, calls } = load({}, figma);
  const res = await run('create_text', { text: 'Hi', fontSize: 12, fontFamily: 'Inter', fontStyle: 'Heavy' });
  assert.match(res.error, /Inter Heavy is not available/);
  assert.match(res.error, /available Inter styles: Regular, Bold/);
  assert.strictEqual(created.length, 0);
  assert.strictEqual(calls.commitUndo, 0);
});

test('create_text refuses a missing family', async () => {
  const { created, figma } = textCreators();
  const { run } = load({}, figma);
  const res = await run('create_text', { text: 'Hi', fontSize: 12, fontFamily: 'Comic Nope' });
  assert.match(res.error, /no font family named Comic Nope is installed/);
  assert.strictEqual(created.length, 0);
});

for (const [name, params, pattern] of [
  ['text that is not a string', { text: 5 }, /text is required/],
  ['a missing fontSize', { fontSize: undefined }, /fontSize must be a number greater than 0/],
  ['a zero fontSize', { fontSize: 0 }, /fontSize must be a number greater than 0/],
  ['an unknown alignment', { textAlignHorizontal: 'JUSTIFIED' }, /textAlignHorizontal must be LEFT, CENTER or RIGHT, got: JUSTIFIED/],
  ['a zero width', { width: 0 }, /width must be a number greater than 0/],
  ['a zero lineHeight', { lineHeight: 0 }, /lineHeight must be a number greater than 0/],
  ['a letterSpacing that is not a number', { letterSpacing: '1' }, /letterSpacing must be a number/],
  ['bad fills', { fills: [{ type: 'SOLID', color: 'white' }] }, /fills\[0\]\.color/],
  ['a missing parent', { parentId: '9:9' }, /Node not found: 9:9/],
]) {
  test(`create_text refuses ${name} before creating anything`, async () => {
    const { created, loaded, figma } = textCreators();
    const { run } = load({}, figma);
    const res = await run('create_text', { text: 'Hi', fontSize: 12, ...params });
    assert.match(res.error, pattern);
    assert.strictEqual(created.length, 0);
    assert.strictEqual(loaded.length, 0, 'no font is loaded for a call that will be refused');
  });
}

test('create_text removes the node when Figma refuses a step', async () => {
  const { created, figma } = textCreators();
  const { run, figma: stub } = load({}, figma);
  const makeText = stub.createText;
  stub.createText = () => {
    const node = makeText();
    Object.defineProperty(node, 'fontSize', { set() { throw new Error('size refused'); } });
    return node;
  };
  const res = await run('create_text', { text: 'Hi', fontSize: 12 });
  assert.match(res.error, /size refused/);
  assert.strictEqual(created[0].removed, true);
});
