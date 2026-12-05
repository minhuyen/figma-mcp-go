'use strict';

// Run with: node --test plugin/test/paints.test.js
// The paint/effect parser and the gradient angle math that create_frame, create_shape,
// create_text and update_node share.
const test = require('node:test');
const assert = require('node:assert');
const { load, plain } = require('./harness');

const { context } = load();
const transform = (...args) => plain(context.gradientTransformFromAngle(...args));
const paints = (...args) => plain(context.buildPaints(...args));
const effects = (...args) => plain(context.buildEffects(...args));

const near = (actual, expected, message) => {
  assert.ok(Math.abs(actual - expected) < 1e-9, `${message || ''} expected ${expected}, got ${actual}`);
};

// ── gradientTransformFromAngle ────────────────────────────────────────────────

test('0 degrees runs left to right: Figma\'s identity transform', () => {
  assert.deepStrictEqual(transform(0), [[1, 0, 0], [0, 1, 0]]);
});

test('90 degrees runs top to bottom', () => {
  assert.deepStrictEqual(transform(90), [[0, 1, 0], [-1, 0, 1]]);
});

test('180 degrees runs right to left', () => {
  assert.deepStrictEqual(transform(180), [[-1, 0, 1], [0, -1, 1]]);
});

test('45 degrees on a square runs from the top-left to the bottom-right corner', () => {
  assert.deepStrictEqual(transform(45), [[0.5, 0.5, 0], [-0.5, 0.5, 0.5]]);
});

test('270 and -90 degrees both run bottom to top', () => {
  assert.deepStrictEqual(transform(270), transform(-90));
  const [[a, b, c]] = transform(270);
  // colour position t = a*x + b*y + c: 0 at the bottom edge (y=1), 1 at the top (y=0)
  near(a * 0.5 + b * 1 + c, 0, 'bottom');
  near(a * 0.5 + b * 0 + c, 1, 'top');
});

test('45 degrees on a wide node still puts the corners at 0 and 1', () => {
  const [[a, b, c]] = transform(45, 3840, 1646);
  near(a * 0 + b * 0 + c, 0, 'top-left');
  near(a * 1 + b * 1 + c, 1, 'bottom-right');
});

test('0 degrees on a wide node is still the identity (the angle is measured in pixels, not in normalized space)', () => {
  assert.deepStrictEqual(transform(0, 3840, 1646), [[1, 0, 0], [0, 1, 0]]);
});

test('the gradient line stays through the node centre at any angle', () => {
  for (const angle of [0, 30, 45, 90, 135, 180, 225, 300]) {
    const [row0, row1] = transform(angle, 3840, 1646);
    // centre of the node maps to the middle of the colour ramp, on the line (y = 0.5)
    near(row0[0] * 0.5 + row0[1] * 0.5 + row0[2], 0.5, `t at centre, ${angle}`);
    near(row1[0] * 0.5 + row1[1] * 0.5 + row1[2], 0.5, `v at centre, ${angle}`);
  }
});

// ── buildPaints ───────────────────────────────────────────────────────────────

test('a solid paint becomes color and opacity', () => {
  const [p] = paints([{ type: 'SOLID', color: '#FF8000' }], 'fills');
  assert.strictEqual(p.type, 'SOLID');
  near(p.color.r, 1);
  near(p.color.g, 128 / 255);
  near(p.color.b, 0);
  assert.strictEqual(p.opacity, 1);
});

test('the alpha of #RRGGBBAA and the opacity field multiply', () => {
  const [a] = paints([{ type: 'SOLID', color: '#00000080' }], 'fills');
  near(a.opacity, 128 / 255);
  const [b] = paints([{ type: 'SOLID', color: '#000000FF', opacity: 0.5 }], 'fills');
  near(b.opacity, 0.5);
  const [c] = paints([{ type: 'SOLID', color: '#00000080', opacity: 0.5 }], 'fills');
  near(c.opacity, 0.5 * 128 / 255);
});

test('an empty array clears the paints', () => {
  assert.deepStrictEqual(paints([], 'fills'), []);
});

test('a linear gradient gets a transform from its angle and stops with alpha', () => {
  const [p] = paints([{
    type: 'GRADIENT_LINEAR',
    angle: 90,
    stops: [{ color: '#112233', position: 0 }, { color: '#44556680', position: 1 }],
  }], 'fills');
  assert.strictEqual(p.type, 'GRADIENT_LINEAR');
  assert.deepStrictEqual(p.gradientTransform, [[0, 1, 0], [-1, 0, 1]]);
  assert.strictEqual(p.gradientStops.length, 2);
  assert.strictEqual(p.gradientStops[0].position, 0);
  near(p.gradientStops[0].color.r, 0x11 / 255);
  assert.strictEqual(p.gradientStops[0].color.a, 1);
  near(p.gradientStops[1].color.a, 128 / 255);
});

test('a linear gradient without an angle runs left to right', () => {
  const [p] = paints([{ type: 'GRADIENT_LINEAR', stops: [{ color: '#000000', position: 0 }, { color: '#FFFFFF', position: 1 }] }], 'fills');
  assert.deepStrictEqual(p.gradientTransform, [[1, 0, 0], [0, 1, 0]]);
});

test('the node size feeds the angle math', () => {
  const stops = [{ color: '#000000', position: 0 }, { color: '#FFFFFF', position: 1 }];
  const [square] = paints([{ type: 'GRADIENT_LINEAR', angle: 45, stops }], 'fills');
  const [wide] = paints([{ type: 'GRADIENT_LINEAR', angle: 45, stops }], 'fills', { width: 3840, height: 1646 });
  assert.notDeepStrictEqual(square.gradientTransform, wide.gradientTransform);
});

test('stops are sorted by position', () => {
  const [p] = paints([{
    type: 'GRADIENT_LINEAR',
    stops: [{ color: '#FFFFFF', position: 1 }, { color: '#000000', position: 0 }, { color: '#808080', position: 0.5 }],
  }], 'fills');
  assert.deepStrictEqual(p.gradientStops.map((s) => s.position), [0, 0.5, 1]);
});

test('a radial gradient is centered', () => {
  const [p] = paints([{ type: 'GRADIENT_RADIAL', stops: [{ color: '#FFFFFF', position: 0 }, { color: '#000000', position: 1 }] }], 'fills');
  assert.strictEqual(p.type, 'GRADIENT_RADIAL');
  assert.deepStrictEqual(p.gradientTransform, [[1, 0, 0], [0, 1, 0]]);
});

test('paint opacity applies to gradients too', () => {
  const [p] = paints([{ type: 'GRADIENT_RADIAL', opacity: 0.4, stops: [{ color: '#FFFFFF', position: 0 }, { color: '#000000', position: 1 }] }], 'fills');
  assert.strictEqual(p.opacity, 0.4);
});

const badPaints = [
  ['not an array', 'red', /fills must be an array/],
  ['item not an object', ['red'], /fills\[0\] must be an object/],
  ['unknown type', [{ type: 'IMAGE' }], /fills\[0\]\.type must be SOLID, GRADIENT_LINEAR or GRADIENT_RADIAL, got: IMAGE/],
  ['missing color', [{ type: 'SOLID' }], /fills\[0\]\.color must be #RRGGBB or #RRGGBBAA, got: undefined/],
  ['named color', [{ type: 'SOLID', color: 'red' }], /fills\[0\]\.color must be #RRGGBB or #RRGGBBAA, got: red/],
  ['short hex', [{ type: 'SOLID', color: '#fff' }], /fills\[0\]\.color/],
  ['opacity above 1', [{ type: 'SOLID', color: '#000000', opacity: 2 }], /fills\[0\]\.opacity must be a number from 0 to 1/],
  ['angle not a number', [{ type: 'GRADIENT_LINEAR', angle: '90', stops: [] }], /fills\[0\]\.angle must be a number/],
  ['one stop', [{ type: 'GRADIENT_LINEAR', stops: [{ color: '#000000', position: 0 }] }], /fills\[0\]\.stops must be an array of at least 2 stops/],
  ['no stops', [{ type: 'GRADIENT_RADIAL' }], /fills\[0\]\.stops must be an array of at least 2 stops/],
  ['bad stop color', [{ type: 'GRADIENT_LINEAR', stops: [{ color: '#000000', position: 0 }, { color: 'blue', position: 1 }] }], /fills\[0\]\.stops\[1\]\.color must be #RRGGBB or #RRGGBBAA, got: blue/],
  ['stop position out of range', [{ type: 'GRADIENT_LINEAR', stops: [{ color: '#000000', position: 0 }, { color: '#FFFFFF', position: 1.5 }] }], /fills\[0\]\.stops\[1\]\.position must be a number from 0 to 1/],
  ['second paint bad', [{ type: 'SOLID', color: '#000000' }, { type: 'SOLID', color: 'x' }], /fills\[1\]\.color/],
];
for (const [name, input, pattern] of badPaints) {
  test(`buildPaints rejects ${name}`, () => {
    assert.throws(() => context.buildPaints(input, 'fills'), (error) => pattern.test(error.message));
  });
}

test('buildPaints names the key it was given', () => {
  assert.throws(() => context.buildPaints([{ type: 'SOLID', color: 'x' }], 'strokes'), /strokes\[0\]\.color/);
});

// ── buildEffects ──────────────────────────────────────────────────────────────

test('a drop shadow becomes an RGBA colour, an offset and a radius', () => {
  const [e] = effects([{ type: 'DROP_SHADOW', color: '#00000040', offsetX: 0, offsetY: 24, radius: 48, spread: 4 }], 'effects');
  assert.strictEqual(e.type, 'DROP_SHADOW');
  assert.deepStrictEqual(e.offset, { x: 0, y: 24 });
  assert.strictEqual(e.radius, 48);
  assert.strictEqual(e.spread, 4);
  near(e.color.a, 64 / 255);
  assert.strictEqual(e.visible, true);
  assert.strictEqual(e.blendMode, 'NORMAL');
});

test('an inner shadow defaults the offset and spread to 0', () => {
  const [e] = effects([{ type: 'INNER_SHADOW', color: '#FFFFFF', radius: 8 }], 'effects');
  assert.strictEqual(e.type, 'INNER_SHADOW');
  assert.deepStrictEqual(e.offset, { x: 0, y: 0 });
  assert.strictEqual(e.spread, 0);
  assert.strictEqual(e.color.a, 1);
});

test('blurs take a radius only', () => {
  const out = effects([{ type: 'LAYER_BLUR', radius: 12 }, { type: 'BACKGROUND_BLUR', radius: 30 }], 'effects');
  assert.deepStrictEqual(out.map((e) => [e.type, e.radius, e.visible]), [['LAYER_BLUR', 12, true], ['BACKGROUND_BLUR', 30, true]]);
});

test('an empty array clears the effects', () => {
  assert.deepStrictEqual(effects([], 'effects'), []);
});

const badEffects = [
  ['not an array', {}, /effects must be an array/],
  ['item not an object', [1], /effects\[0\] must be an object/],
  ['unknown type', [{ type: 'GLOW', radius: 4 }], /effects\[0\]\.type must be DROP_SHADOW, INNER_SHADOW, LAYER_BLUR or BACKGROUND_BLUR, got: GLOW/],
  ['shadow without color', [{ type: 'DROP_SHADOW', radius: 4 }], /effects\[0\]\.color must be #RRGGBB or #RRGGBBAA/],
  ['shadow with a bad color', [{ type: 'DROP_SHADOW', color: 'black', radius: 4 }], /effects\[0\]\.color must be #RRGGBB or #RRGGBBAA, got: black/],
  ['negative radius', [{ type: 'LAYER_BLUR', radius: -1 }], /effects\[0\]\.radius must be a number of 0 or more/],
  ['missing radius', [{ type: 'LAYER_BLUR' }], /effects\[0\]\.radius must be a number of 0 or more/],
  ['offset not a number', [{ type: 'DROP_SHADOW', color: '#000000', radius: 4, offsetX: 'a' }], /effects\[0\]\.offsetX must be a number/],
  ['spread not a number', [{ type: 'INNER_SHADOW', color: '#000000', radius: 4, spread: 'a' }], /effects\[0\]\.spread must be a number/],
];
for (const [name, input, pattern] of badEffects) {
  test(`buildEffects rejects ${name}`, () => {
    assert.throws(() => context.buildEffects(input, 'effects'), (error) => pattern.test(error.message));
  });
}
