// Serializer

const isMixed = (value) => typeof value === "symbol";

const toHex = (color) => {
  const clamp = (v) => Math.min(255, Math.max(0, Math.round(v * 255)));
  const [r, g, b] = [clamp(color.r), clamp(color.g), clamp(color.b)];
  return `#${[r, g, b].map((v) => v.toString(16).padStart(2, "0")).join("")}`;
};

const serializePaints = (paints) => {
  if (isMixed(paints) || !paints || !Array.isArray(paints)) {
    return isMixed(paints) ? "mixed" : [];
  }
  return paints.flatMap((paint) => {
    // Image bytes are never sent, only enough to tell which layer holds which image.
    let out;
    if (paint.type === "SOLID" && "color" in paint) {
      out = { type: paint.type, color: toHex(paint.color), opacity: paint.opacity };
    } else if (paint.type === "IMAGE") {
      out = { type: paint.type, scaleMode: paint.scaleMode, imageHash: paint.imageHash };
    } else {
      return [];
    }
    if (paint.visible === false) out.visible = false;
    return [out];
  });
};

const getBounds = (node) => {
  if ("x" in node && "y" in node && "width" in node && "height" in node) {
    return { x: node.x, y: node.y, width: node.width, height: node.height };
  }
  return undefined;
};

const serializeStyles = (node) => {
  const styles = {};
  if ("fills" in node) styles.fills = serializePaints(node.fills);
  if ("strokes" in node) styles.strokes = serializePaints(node.strokes);
  if ("cornerRadius" in node) {
    styles.cornerRadius = isMixed(node.cornerRadius) ? "mixed" : node.cornerRadius;
  }
  if ("paddingLeft" in node) {
    styles.padding = {
      top: node.paddingTop,
      right: node.paddingRight,
      bottom: node.paddingBottom,
      left: node.paddingLeft,
    };
  }
  return styles;
};

const serializeText = (node, base) => {
  let font;
  if (typeof node.fontName === "symbol") {
    font = "mixed";
  } else if (node.fontName) {
    font = node.fontName.family;
  }
  return Object.assign({}, base, {
    characters: node.characters,
    styles: Object.assign({}, base.styles, {
      fontSize: isMixed(node.fontSize) ? "mixed" : node.fontSize,
      fontFamily: font,
      textAlignHorizontal: isMixed(node.textAlignHorizontal) ? "mixed" : node.textAlignHorizontal,
    }),
  });
};

const serializeNode = (node) => {
  const base = {
    id: node.id,
    name: node.name,
    type: node.type,
    bounds: getBounds(node),
    styles: serializeStyles(node),
  };
  if (node.visible === false) base.visible = false;
  if (node.type === "TEXT") return serializeText(node, base);
  if ("children" in node) {
    return Object.assign({}, base, { children: node.children.map((child) => serializeNode(child)) });
  }
  return base;
};

// Plugin core

const sendStatus = () => {
  figma.ui.postMessage({
    type: "plugin-status",
    payload: {
      fileName: figma.root.name,
      selectionCount: figma.currentPage.selection.length,
    },
  });
};

const serializeVariableValue = (value) => {
  if (typeof value === "object" && value !== null) {
    if ("type" in value && value.type === "VARIABLE_ALIAS") {
      return { type: "VARIABLE_ALIAS", id: value.id };
    }
    if ("r" in value && "g" in value && "b" in value) {
      return { type: "COLOR", r: value.r, g: value.g, b: value.b, a: "a" in value ? value.a : 1 };
    }
  }
  return value;
};

// Figma refuses to change a text node's characters until every font used in it is loaded.
const loadFontsOf = async (node) => {
  if (node.hasMissingFont) throw new Error(`Node ${node.id} uses a font that is not available`);
  const fonts = node.characters.length > 0
    ? node.getRangeAllFontNames(0, node.characters.length)
    : [node.fontName];
  await Promise.all(fonts.map((font) => figma.loadFontAsync(font)));
};

// Loads a font ({family, style}); when it is not installed, throws an error that lists
// the styles of that family which are.
const loadFontOrExplain = async (font) => {
  try {
    await figma.loadFontAsync(font);
  } catch (error) {
    const fonts = await figma.listAvailableFontsAsync();
    const styles = fonts.filter((f) => f.fontName.family === font.family).map((f) => f.fontName.style);
    const hint = styles.length > 0
      ? `available ${font.family} styles: ${styles.join(", ")}`
      : `no font family named ${font.family} is installed`;
    throw new Error(`Font ${font.family} ${font.style} is not available (${hint})`);
  }
};

// Figma does not let a plugin add or remove children of an instance.
const isInsideInstance = (node) => {
  for (let p = node.parent; p; p = p.parent) if (p.type === "INSTANCE") return true;
  return false;
};

const CONTAINER_TARGET_TYPES = ["PAGE", "FRAME", "GROUP", "SECTION", "COMPONENT"];
const SECTION_PARENT_TYPES = ["PAGE", "SECTION"];

const pageOf = (node) => {
  let n = node;
  while (n && n.type !== "PAGE") n = n.parent;
  return n;
};

const isSameOrAncestor = (node, other) => {
  for (let n = other; n; n = n.parent) if (n.id === node.id) return true;
  return false;
};

const canvasXY = (node) => ({ x: node.absoluteTransform[0][2], y: node.absoluteTransform[1][2] });

// With documentAccess "dynamic-page", a page other than the current one must be
// loaded before nodes are added to it.
const loadPageOf = async (node) => {
  const page = pageOf(node);
  if (page && page !== figma.currentPage) await page.loadAsync();
};

// The container that duplicate_nodes / move_nodes put nodes into, loaded and checked.
const resolveTarget = async (parentId) => {
  const target = await figma.getNodeByIdAsync(parentId);
  if (!target) throw new Error(`Node not found: ${parentId}`);
  if (!CONTAINER_TARGET_TYPES.includes(target.type)) {
    throw new Error(`parentId ${parentId} is ${target.type}; it must be one of ${CONTAINER_TARGET_TYPES.join(", ")}`);
  }
  if (isInsideInstance(target)) throw new Error(`parentId ${parentId} is inside an instance`);
  await loadPageOf(target);
  return target;
};

// A node that move_nodes / create_section may reparent.
const checkMovable = (node, id) => {
  if (!node) throw new Error(`Node not found: ${id}`);
  if (node.type === "DOCUMENT" || node.type === "PAGE") throw new Error(`Node ${id} is a ${node.type} and cannot be moved`);
  if (isInsideInstance(node)) throw new Error(`Node ${id} is inside an instance and cannot be moved`);
};

// Remembers where each node was so a failed call can put them back. Figma deletes a
// group when its last child leaves, so a node can lose its old parent; failed() names
// those nodes in the error instead of hiding that they stayed moved.
const moveLog = () => {
  const entries = [];
  return {
    record(node) {
      entries.push({ node, parent: node.parent, index: node.parent.children.indexOf(node), x: node.x, y: node.y });
    },
    failed(error) {
      const stranded = [];
      for (const e of entries.reverse()) {
        if (e.node.removed) continue;
        if (e.parent.removed) {
          stranded.push(e.node.id);
          continue;
        }
        e.parent.insertChild(Math.min(e.index, e.parent.children.length), e.node);
        e.node.x = e.x;
        e.node.y = e.y;
      }
      const message = error instanceof Error ? error.message : String(error);
      if (stranded.length === 0) return error;
      return new Error(`${message}; could not put back ${stranded.join(", ")} (their old group was deleted when emptied)`);
    },
  };
};

// Append node to target. On the same page it keeps its place on the canvas; on another
// page it keeps its x/y. Measuring after the append also handles groups, whose children
// use the group's parent's coordinates.
const reparent = (node, target) => {
  const samePage = pageOf(node) === pageOf(target);
  const before = samePage ? canvasXY(node) : null;
  const { x, y } = node;
  target.appendChild(node);
  if (samePage) {
    const after = canvasXY(node);
    node.x += before.x - after.x;
    node.y += before.y - after.y;
  } else {
    node.x = x;
    node.y = y;
  }
};

const placement = (node) => ({
  id: node.id,
  name: node.name,
  type: node.type,
  parentId: node.parent ? node.parent.id : null,
  x: node.x,
  y: node.y,
  width: node.width,
  height: node.height,
});

// ── Paints and effects ───────────────────────────────────────────────────────
// One parser for the `fills`, `strokes` and `effects` arguments of create_frame,
// create_shape, create_text and update_node. internal/schema.go validates the same
// shapes with the same messages; every function here throws an Error that names the
// offending argument (fills[1].stops[0].color ...) and builds plain values without
// touching the document, so a caller can parse everything before it changes anything.

const isNumber = (value) => typeof value === "number" && Number.isFinite(value);
const isPlainObject = (value) => typeof value === "object" && value !== null && !Array.isArray(value);

const round10 = (n) => {
  const r = Math.round(n * 1e10) / 1e10;
  return r === 0 ? 0 : r; // also turns -0 into 0
};

// "#RRGGBB" or "#RRGGBBAA" to {r, g, b, a}, each 0..1.
const parseHexColor = (value, label) => {
  if (typeof value !== "string" || !/^#([0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/.test(value)) {
    throw new Error(`${label} must be #RRGGBB or #RRGGBBAA, got: ${String(value)}`);
  }
  const channel = (i) => parseInt(value.slice(1 + 2 * i, 3 + 2 * i), 16) / 255;
  return { r: channel(0), g: channel(1), b: channel(2), a: value.length === 9 ? channel(3) : 1 };
};

// Figma's gradientTransform maps the node's normalized (0..1) coordinates to gradient
// space, where the ramp runs along x from 0 to 1 on the line y = 0.5. angleDeg is
// measured like CSS but with 0 = left to right and 90 = top to bottom. The angle is
// taken in pixels, so on a wide node 45 degrees is a true diagonal, and the ramp is
// as long as the node's extent along that direction: the corners it points at get
// exactly the first and last stop. width/height default to a square.
const gradientTransformFromAngle = (angleDeg, width, height) => {
  const w = width > 0 ? width : 1;
  const h = height > 0 ? height : 1;
  const rad = (angleDeg * Math.PI) / 180;
  const dx = Math.cos(rad);
  const dy = Math.sin(rad);
  const length = Math.abs(w * dx) + Math.abs(h * dy);
  // Row 0 is the position along the ramp: the pixel offset from the centre, projected
  // on the direction and divided by the ramp length, plus 0.5.
  const a = (w * dx) / length;
  const b = (h * dy) / length;
  const c = 0.5 - (a + b) / 2;
  // Row 1 is the perpendicular coordinate, which does not change a linear ramp; this
  // choice keeps 0 and 90 degrees equal to what Figma writes itself and puts the centre
  // of the node on the line y = 0.5.
  const f = 0.5 - (a - b) / 2;
  return [[round10(a), round10(b), round10(c)], [round10(-b), round10(a), round10(f)]];
};

const PAINT_TYPES = ["SOLID", "GRADIENT_LINEAR", "GRADIENT_RADIAL"];

// `size` ({width, height}, optional) is the node the gradient will sit on.
const buildPaint = (paint, label, size) => {
  if (!isPlainObject(paint)) throw new Error(`${label} must be an object`);
  if (!PAINT_TYPES.includes(paint.type)) {
    throw new Error(`${label}.type must be SOLID, GRADIENT_LINEAR or GRADIENT_RADIAL, got: ${String(paint.type)}`);
  }
  if (paint.opacity !== undefined && !(isNumber(paint.opacity) && paint.opacity >= 0 && paint.opacity <= 1)) {
    throw new Error(`${label}.opacity must be a number from 0 to 1`);
  }
  const opacity = paint.opacity === undefined ? 1 : paint.opacity;

  if (paint.type === "SOLID") {
    const { r, g, b, a } = parseHexColor(paint.color, `${label}.color`);
    return { type: "SOLID", color: { r, g, b }, opacity: opacity * a };
  }

  if (paint.type === "GRADIENT_LINEAR" && paint.angle !== undefined && !isNumber(paint.angle)) {
    throw new Error(`${label}.angle must be a number`);
  }
  if (!Array.isArray(paint.stops) || paint.stops.length < 2) {
    throw new Error(`${label}.stops must be an array of at least 2 stops`);
  }
  const stops = paint.stops.map((stop, j) => {
    const stopLabel = `${label}.stops[${j}]`;
    if (!isPlainObject(stop)) throw new Error(`${stopLabel} must be an object`);
    const color = parseHexColor(stop.color, `${stopLabel}.color`);
    if (!(isNumber(stop.position) && stop.position >= 0 && stop.position <= 1)) {
      throw new Error(`${stopLabel}.position must be a number from 0 to 1`);
    }
    return { position: stop.position, color };
  });
  stops.sort((p, q) => p.position - q.position);
  const gradientTransform = paint.type === "GRADIENT_LINEAR"
    ? gradientTransformFromAngle(paint.angle === undefined ? 0 : paint.angle, size && size.width, size && size.height)
    : [[1, 0, 0], [0, 1, 0]];
  return { type: paint.type, gradientTransform, gradientStops: stops, opacity };
};

// `label` is the argument name ("fills" or "strokes"). An empty array means no paints.
const buildPaints = (paints, label, size) => {
  if (!Array.isArray(paints)) throw new Error(`${label} must be an array of paints`);
  return paints.map((paint, i) => buildPaint(paint, `${label}[${i}]`, size));
};

const SHADOW_TYPES = ["DROP_SHADOW", "INNER_SHADOW"];
const BLUR_TYPES = ["LAYER_BLUR", "BACKGROUND_BLUR"];

const buildEffect = (effect, label) => {
  if (!isPlainObject(effect)) throw new Error(`${label} must be an object`);
  const isShadow = SHADOW_TYPES.includes(effect.type);
  if (!isShadow && !BLUR_TYPES.includes(effect.type)) {
    throw new Error(`${label}.type must be DROP_SHADOW, INNER_SHADOW, LAYER_BLUR or BACKGROUND_BLUR, got: ${String(effect.type)}`);
  }
  if (!(isNumber(effect.radius) && effect.radius >= 0)) throw new Error(`${label}.radius must be a number of 0 or more`);
  if (!isShadow) return { type: effect.type, radius: effect.radius, visible: true };

  const color = parseHexColor(effect.color, `${label}.color`);
  const optional = (key) => {
    if (effect[key] === undefined) return 0;
    if (!isNumber(effect[key])) throw new Error(`${label}.${key} must be a number`);
    return effect[key];
  };
  return {
    type: effect.type,
    color,
    offset: { x: optional("offsetX"), y: optional("offsetY") },
    radius: effect.radius,
    spread: optional("spread"),
    visible: true,
    blendMode: "NORMAL",
  };
};

const buildEffects = (effects, label) => {
  if (!Array.isArray(effects)) throw new Error(`${label} must be an array of effects`);
  return effects.map((effect, i) => buildEffect(effect, `${label}[${i}]`));
};

// ── Creating nodes ───────────────────────────────────────────────────────────

const requireSize = (params) => {
  for (const key of ["width", "height"]) {
    if (!(isNumber(params[key]) && params[key] > 0)) throw new Error(`${key} must be a number greater than 0`);
  }
  return { width: params.width, height: params.height };
};

const checkNumberInRange = (value, key, min, max) => {
  if (value === undefined) return;
  if (!(isNumber(value) && value >= min && (max === undefined || value <= max))) {
    throw new Error(max === undefined ? `${key} must be a number of ${min} or more` : `${key} must be a number from ${min} to ${max}`);
  }
};

// The container a new node goes into: parentId (checked), or the current page.
const resolveParent = async (parentId) => (parentId ? resolveTarget(parentId) : figma.currentPage);

// Appends a node that a create* call made and runs `apply` on it; if Figma refuses any
// step the node is removed again, so a failed call leaves nothing behind.
const placeNew = (node, target, apply) => {
  try {
    target.appendChild(node);
    apply(node);
  } catch (error) {
    if (!node.removed) node.remove();
    throw error;
  }
};

const positionOf = (params) => ({
  x: isNumber(params.x) ? params.x : 0,
  y: isNumber(params.y) ? params.y : 0,
});

// ── update_node ──────────────────────────────────────────────────────────────

// Reported in this order. A field is supported when the node has the property (or, for
// width/height/scale, the method) in Figma; corner radius is also refused on an
// ellipse, which only has it through Figma's shared mixin.
const UPDATE_FIELDS = [
  "name", "x", "y", "width", "height", "scale", "fills", "strokes", "strokeWeight",
  "cornerRadius", "opacity", "effects", "visible", "rotation",
];

const UPDATE_SUPPORT = {
  name: () => true,
  x: (node) => "x" in node,
  y: (node) => "y" in node,
  width: (node) => typeof node.resize === "function",
  height: (node) => typeof node.resize === "function",
  scale: (node) => typeof node.rescale === "function",
  fills: (node) => "fills" in node,
  strokes: (node) => "strokes" in node,
  strokeWeight: (node) => "strokeWeight" in node,
  cornerRadius: (node) => "cornerRadius" in node && node.type !== "ELLIPSE",
  opacity: (node) => "opacity" in node,
  effects: (node) => "effects" in node,
  visible: (node) => "visible" in node,
  rotation: (node) => "rotation" in node,
};

// Checks the values of an update_node call (not what the node supports).
const checkUpdateValues = (params) => {
  if (params.name !== undefined && (typeof params.name !== "string" || params.name === "")) throw new Error("name must be a non-empty string");
  for (const key of ["x", "y", "rotation"]) {
    if (params[key] !== undefined && !isNumber(params[key])) throw new Error(`${key} must be a number`);
  }
  for (const key of ["width", "height", "scale"]) {
    if (params[key] !== undefined && !(isNumber(params[key]) && params[key] > 0)) throw new Error(`${key} must be a number greater than 0`);
  }
  if (params.scale !== undefined && (params.width !== undefined || params.height !== undefined)) {
    throw new Error("scale cannot be combined with width or height");
  }
  checkNumberInRange(params.strokeWeight, "strokeWeight", 0);
  checkNumberInRange(params.cornerRadius, "cornerRadius", 0);
  checkNumberInRange(params.opacity, "opacity", 0, 1);
  if (params.visible !== undefined && typeof params.visible !== "boolean") throw new Error("visible must be a boolean");
};

const resizeNode = (node, width, height) => {
  if (node.type === "SECTION" && typeof node.resizeWithoutConstraints === "function") node.resizeWithoutConstraints(width, height);
  else node.resize(width, height);
};

// describeError turns anything thrown into readable text. Figma's sandbox can
// reject with values that are not Error instances (a failed fetch), and
// String() of those is "[object Object]".
const describeError = (error) => {
  if (error instanceof Error) return error.message;
  if (typeof error === "string") return error;
  if (error && typeof error.message === "string" && error.message !== "") return error.message;
  try {
    const json = JSON.stringify(error);
    if (json && json !== "{}") return json;
  } catch (_) {
    // fall through
  }
  return `${Object.prototype.toString.call(error)} with no message`;
};

const handleRequest = async (request) => {
  try {
    switch (request.type) {
      case "get_document":
        return { type: request.type, requestId: request.requestId, data: serializeNode(figma.currentPage) };

      case "get_selection":
        return {
          type: request.type,
          requestId: request.requestId,
          data: figma.currentPage.selection.map((node) => serializeNode(node)),
        };

      case "get_node": {
        const nodeId = request.nodeIds && request.nodeIds[0];
        if (!nodeId) throw new Error("nodeIds is required for get_node");
        const node = await figma.getNodeByIdAsync(nodeId);
        if (!node || node.type === "DOCUMENT") throw new Error(`Node not found: ${nodeId}`);
        return { type: request.type, requestId: request.requestId, data: serializeNode(node) };
      }

      case "get_styles": {
        const [paintStyles, textStyles, effectStyles, gridStyles] = await Promise.all([
          figma.getLocalPaintStylesAsync(),
          figma.getLocalTextStylesAsync(),
          figma.getLocalEffectStylesAsync(),
          figma.getLocalGridStylesAsync(),
        ]);
        return {
          type: request.type,
          requestId: request.requestId,
          data: {
            paints: paintStyles.map((s) => ({ id: s.id, name: s.name, paints: s.paints })),
            text: textStyles.map((s) => ({ id: s.id, name: s.name, fontSize: s.fontSize, fontName: s.fontName })),
            effects: effectStyles.map((s) => ({ id: s.id, name: s.name, effects: s.effects })),
            grids: gridStyles.map((s) => ({ id: s.id, name: s.name, layoutGrids: s.layoutGrids })),
          },
        };
      }

      case "get_metadata":
        return {
          type: request.type,
          requestId: request.requestId,
          data: {
            fileName: figma.root.name,
            currentPageId: figma.currentPage.id,
            currentPageName: figma.currentPage.name,
            pageCount: figma.root.children.length,
            pages: figma.root.children.map((page) => ({ id: page.id, name: page.name })),
          },
        };

      case "get_design_context": {
        const depth = (request.params && request.params.depth != null) ? request.params.depth : 2;
        const serializeWithDepth = async (node, currentDepth) => {
          const serialized = serializeNode(node);
          if (currentDepth >= depth && serialized.children) {
            return Object.assign({}, serialized, { children: undefined, childCount: node.children ? node.children.length : 0 });
          }
          if (serialized.children) {
            const childNodes = await Promise.all(
              serialized.children.map((child) => figma.getNodeByIdAsync(child.id))
            );
            const serializedChildren = await Promise.all(
              childNodes
                .filter((n) => n !== null && n.type !== "DOCUMENT")
                .map((n) => serializeWithDepth(n, currentDepth + 1))
            );
            return Object.assign({}, serialized, { children: serializedChildren });
          }
          return serialized;
        };
        const selection = figma.currentPage.selection;
        const contextNodes =
          selection.length > 0
            ? await Promise.all(selection.map((node) => serializeWithDepth(node, 0)))
            : [await serializeWithDepth(figma.currentPage, 0)];
        return {
          type: request.type,
          requestId: request.requestId,
          data: {
            fileName: figma.root.name,
            currentPage: { id: figma.currentPage.id, name: figma.currentPage.name },
            selectionCount: selection.length,
            context: contextNodes,
          },
        };
      }

      case "get_variable_defs": {
        const collections = await figma.variables.getLocalVariableCollectionsAsync();
        const variableData = await Promise.all(
          collections.map(async (collection) => {
            const variables = await Promise.all(
              collection.variableIds.map((id) => figma.variables.getVariableByIdAsync(id))
            );
            return {
              id: collection.id,
              name: collection.name,
              modes: collection.modes.map((mode) => ({ modeId: mode.modeId, name: mode.name })),
              variables: variables
                .filter((v) => v !== null)
                .map((variable) => ({
                  id: variable.id,
                  name: variable.name,
                  resolvedType: variable.resolvedType,
                  valuesByMode: Object.fromEntries(
                    Object.entries(variable.valuesByMode).map(([modeId, value]) => [
                      modeId,
                      serializeVariableValue(value),
                    ])
                  ),
                })),
            };
          })
        );
        return { type: request.type, requestId: request.requestId, data: { collections: variableData } };
      }

      case "get_screenshot": {
        const format = (request.params && request.params.format) ? request.params.format : "PNG";
        const scale = (request.params && request.params.scale != null) ? request.params.scale : 2;
        let targetNodes;
        if (request.nodeIds && request.nodeIds.length > 0) {
          const nodes = await Promise.all(request.nodeIds.map((id) => figma.getNodeByIdAsync(id)));
          targetNodes = nodes.filter((n) => n !== null && n.type !== "DOCUMENT" && n.type !== "PAGE");
        } else {
          targetNodes = figma.currentPage.selection.slice();
        }
        if (targetNodes.length === 0) throw new Error("No nodes to export. Select nodes or provide nodeIds.");
        const exports = await Promise.all(
          targetNodes.map(async (node) => {
            const settings =
              format === "SVG" ? { format: "SVG" }
              : format === "PDF" ? { format: "PDF" }
              : format === "JPG" ? { format: "JPG", constraint: { type: "SCALE", value: scale } }
              : { format: "PNG", constraint: { type: "SCALE", value: scale } };
            const bytes = await node.exportAsync(settings);
            const base64 = figma.base64Encode(bytes);
            return { nodeId: node.id, nodeName: node.name, format, base64, width: node.width, height: node.height };
          })
        );
        return { type: request.type, requestId: request.requestId, data: { exports } };
      }

      case "get_nodes_info": {
        if (!request.nodeIds || request.nodeIds.length === 0) throw new Error("nodeIds is required for get_nodes_info");
        const nodes = await Promise.all(request.nodeIds.map((id) => figma.getNodeByIdAsync(id)));
        return {
          type: request.type,
          requestId: request.requestId,
          data: nodes.filter((n) => n !== null && n.type !== "DOCUMENT").map((n) => serializeNode(n)),
        };
      }

      case "get_local_components": {
        const pages = figma.root.children;
        const allComponents = [];
        for (let i = 0; i < pages.length; i++) {
          const page = pages[i];
          await page.loadAsync();
          const pageComponents = page.findAllWithCriteria({ types: ["COMPONENT"] });
          for (const component of pageComponents) {
            allComponents.push({
              id: component.id,
              name: component.name,
              key: "key" in component ? component.key : null,
            });
          }
          figma.ui.postMessage({
            type: "progress_update",
            requestId: request.requestId,
            progress: Math.round(((i + 1) / pages.length) * 90) + 1,
            message: `Scanned ${page.name}: ${allComponents.length} components so far`,
          });
          await new Promise((r) => setTimeout(r, 0));
        }
        return { type: request.type, requestId: request.requestId, data: { count: allComponents.length, components: allComponents } };
      }

      case "get_annotations": {
        const nodeId = request.params && request.params.nodeId;
        const nodeAnnotations = (n) => {
          const anns = n.annotations;
          return Array.isArray(anns) ? anns : null;
        };
        if (nodeId) {
          const node = await figma.getNodeByIdAsync(nodeId);
          if (!node) throw new Error(`Node not found: ${nodeId}`);
          const mergedAnnotations = [];
          const collect = async (n) => {
            const anns = nodeAnnotations(n);
            if (anns) for (const a of anns) mergedAnnotations.push({ nodeId: n.id, annotation: a });
            if ("children" in n) for (const child of n.children) await collect(child);
          };
          await collect(node);
          return { type: request.type, requestId: request.requestId, data: { nodeId: node.id, name: node.name, annotations: mergedAnnotations } };
        } else {
          const annotated = [];
          const processNode = async (n) => {
            const anns = nodeAnnotations(n);
            if (anns && anns.length > 0) annotated.push({ nodeId: n.id, name: n.name, annotations: anns });
            if ("children" in n) for (const child of n.children) await processNode(child);
          };
          await processNode(figma.currentPage);
          return { type: request.type, requestId: request.requestId, data: { annotatedNodes: annotated } };
        }
      }

      case "scan_text_nodes": {
        const nodeId = request.params && request.params.nodeId;
        if (!nodeId) throw new Error("nodeId is required for scan_text_nodes");
        const root = await figma.getNodeByIdAsync(nodeId);
        if (!root) throw new Error(`Node not found: ${nodeId}`);
        const textNodes = [];
        const findText = async (n) => {
          if (n.type === "TEXT") {
            textNodes.push({ id: n.id, name: n.name, characters: n.characters, fontSize: n.fontSize, fontName: n.fontName });
          }
          if ("children" in n) for (const child of n.children) await findText(child);
        };
        figma.ui.postMessage({ type: "progress_update", requestId: request.requestId, progress: 10, message: "Scanning text nodes..." });
        await new Promise((r) => setTimeout(r, 0));
        await findText(root);
        return { type: request.type, requestId: request.requestId, data: { count: textNodes.length, textNodes } };
      }

      case "scan_nodes_by_types": {
        const nodeId = request.params && request.params.nodeId;
        const types = (request.params && request.params.types) ? request.params.types : [];
        if (!nodeId) throw new Error("nodeId is required for scan_nodes_by_types");
        if (types.length === 0) throw new Error("types must be a non-empty array");
        const root = await figma.getNodeByIdAsync(nodeId);
        if (!root) throw new Error(`Node not found: ${nodeId}`);
        const matchingNodes = [];
        const findByTypes = async (n) => {
          if ("visible" in n && !n.visible) return;
          if (types.includes(n.type)) {
            matchingNodes.push({
              id: n.id,
              name: n.name,
              type: n.type,
              bbox: { x: "x" in n ? n.x : 0, y: "y" in n ? n.y : 0, width: "width" in n ? n.width : 0, height: "height" in n ? n.height : 0 },
            });
          }
          if ("children" in n) for (const child of n.children) await findByTypes(child);
        };
        figma.ui.postMessage({ type: "progress_update", requestId: request.requestId, progress: 10, message: `Scanning for types: ${types.join(", ")}...` });
        await new Promise((r) => setTimeout(r, 0));
        await findByTypes(root);
        return { type: request.type, requestId: request.requestId, data: { count: matchingNodes.length, matchingNodes, searchedTypes: types } };
      }

      case "set_text": {
        const params = request.params || {};
        const nodeId = params.nodeId || (request.nodeIds && request.nodeIds[0]);
        if (!nodeId) throw new Error("nodeId is required for set_text");
        if (typeof params.text !== "string") throw new Error("text is required for set_text");
        const node = await figma.getNodeByIdAsync(nodeId);
        if (!node) throw new Error(`Node not found: ${nodeId}`);
        if (node.type !== "TEXT") throw new Error(`Node ${nodeId} is ${node.type}, not TEXT`);
        await loadFontsOf(node);
        node.characters = params.text;
        return { type: request.type, requestId: request.requestId, data: { id: node.id, name: node.name, characters: node.characters } };
      }

      case "find_replace_text": {
        const params = request.params || {};
        if (typeof params.find !== "string" || params.find === "") throw new Error("find is required for find_replace_text");
        const replace = typeof params.replace === "string" ? params.replace : "";
        const rootId = params.nodeId || (request.nodeIds && request.nodeIds[0]);
        const root = rootId ? await figma.getNodeByIdAsync(rootId) : figma.currentPage;
        if (!root) throw new Error(`Node not found: ${rootId}`);
        const pattern = params.useRegex
          ? new RegExp(params.find, params.regexFlags || "g")
          : new RegExp(params.find.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "g");
        const textNodes = root.type === "TEXT" ? [root] : root.findAllWithCriteria({ types: ["TEXT"] });
        const changed = [];
        for (const node of textNodes) {
          pattern.lastIndex = 0;
          if (!pattern.test(node.characters)) continue;
          pattern.lastIndex = 0;
          await loadFontsOf(node);
          const before = node.characters;
          node.characters = before.replace(pattern, replace);
          changed.push({ id: node.id, name: node.name, before, after: node.characters });
        }
        return { type: request.type, requestId: request.requestId, data: { count: changed.length, changed } };
      }

      case "import_image": {
        const params = request.params || {};
        const source = params.imageData;
        if (typeof source !== "string" || source === "") throw new Error("imageData is required for import_image");
        // imageData is base64, or an http://localhost URL to fetch: an inline base64 screenshot
        // is too large to pass through a tool call.
        let bytes;
        if (/^https?:\/\//.test(source)) {
          let res;
          try {
            res = await fetch(source);
          } catch (error) {
            throw new Error(`Could not fetch ${source}: ${describeError(error)}. The plugin fetches cross-origin, so the server must answer with Access-Control-Allow-Origin; or pass the file as imagePath instead.`);
          }
          if (!res.ok) throw new Error(`Fetch ${source} failed: ${res.status}`);
          bytes = new Uint8Array(await res.arrayBuffer());
        } else {
          bytes = figma.base64Decode(source.replace(/^data:[^,]*,/, ""));
        }
        const image = figma.createImage(bytes);
        const fill = { type: "IMAGE", imageHash: image.hash, scaleMode: params.scaleMode || "FILL" };
        const target = params.parentId ? await figma.getNodeByIdAsync(params.parentId) : figma.currentPage;
        if (!target) throw new Error(`Node not found: ${params.parentId}`);
        // A shape (not a container) as parentId means "put the image into this shape".
        if (!("appendChild" in target) && "fills" in target) {
          target.fills = [fill];
          return { type: request.type, requestId: request.requestId, data: { id: target.id, name: target.name, filled: true } };
        }
        const rect = figma.createRectangle();
        rect.name = params.name || "Image";
        rect.resize(params.width || 200, params.height || 200);
        rect.x = params.x || 0;
        rect.y = params.y || 0;
        rect.fills = [fill];
        target.appendChild(rect);
        return { type: request.type, requestId: request.requestId, data: { id: rect.id, name: rect.name } };
      }

      case "delete_nodes": {
        const params = request.params || {};
        const ids = Array.isArray(params.nodeIds) ? params.nodeIds : [];
        if (ids.length === 0) throw new Error("nodeIds is required for delete_nodes");

        // Check every input before deleting anything.
        const targets = [];
        for (const id of ids) {
          const node = await figma.getNodeByIdAsync(id);
          if (!node) throw new Error(`Node not found: ${id}`);
          if (node.type === "DOCUMENT" || node.type === "PAGE") throw new Error(`Node ${id} is a ${node.type} and cannot be deleted with delete_nodes`);
          if (isInsideInstance(node)) throw new Error(`Node ${id} is inside an instance and cannot be deleted`);
          targets.push(node);
        }

        const deleted = targets.map((node) => ({ id: node.id, name: node.name, type: node.type }));
        for (const node of targets) {
          if (!node.removed) node.remove(); // a node listed with its parent is already gone
        }
        figma.commitUndo();
        return { type: request.type, requestId: request.requestId, data: { count: deleted.length, deleted } };
      }

      case "set_text_style": {
        const params = request.params || {};
        const nodeId = params.nodeId;
        if (!nodeId) throw new Error("nodeId is required for set_text_style");
        const node = await figma.getNodeByIdAsync(nodeId);
        if (!node) throw new Error(`Node not found: ${nodeId}`);
        if (node.type !== "TEXT") throw new Error(`Node ${nodeId} is ${node.type}, not TEXT`);
        await loadFontsOf(node); // Figma refuses any text change until the current fonts are loaded

        const current = typeof node.fontName === "symbol" ? null : node.fontName;
        let font = null;
        if (params.fontFamily || params.fontStyle) {
          if (!params.fontFamily && !current) {
            throw new Error(`Node ${nodeId} mixes fonts; pass fontFamily as well as fontStyle`);
          }
          font = {
            family: params.fontFamily || current.family,
            style: params.fontStyle || (current ? current.style : "Regular"),
          };
          await loadFontOrExplain(font);
        }

        if (font) node.fontName = font;
        if (typeof params.fontSize === "number") node.fontSize = params.fontSize;
        figma.commitUndo();
        return {
          type: request.type,
          requestId: request.requestId,
          data: { id: node.id, name: node.name, fontName: node.fontName, fontSize: node.fontSize },
        };
      }

      case "duplicate_nodes": {
        const params = request.params || {};
        const ids = Array.isArray(params.nodeIds) ? params.nodeIds : [];
        if (ids.length === 0) throw new Error("nodeIds is required for duplicate_nodes");
        const offsetX = typeof params.offsetX === "number" ? params.offsetX : 0;
        const offsetY = typeof params.offsetY === "number" ? params.offsetY : 0;
        const moves = Boolean(params.parentId) || offsetX !== 0 || offsetY !== 0;

        // Check every input before copying anything.
        const sources = [];
        for (const id of ids) {
          const node = await figma.getNodeByIdAsync(id);
          if (!node) throw new Error(`Node not found: ${id}`);
          if (node.type === "DOCUMENT") throw new Error(`Node ${id} is the document and cannot be duplicated`);
          if (isInsideInstance(node)) throw new Error(`Node ${id} is inside an instance and cannot be duplicated`);
          if (node.type === "PAGE" && moves) throw new Error(`Node ${id} is a PAGE: parentId and offsets are not allowed`);
          sources.push(node);
        }
        const target = params.parentId ? await resolveTarget(params.parentId) : null;

        // Figma can still refuse a step (e.g. an instance placed inside its own component);
        // remove the copies made so far so the file is left as it was.
        const copies = [];
        try {
          for (const node of sources) {
            const copy = node.clone(); // placed in the same parent, just above the original
            copies.push(copy);
            if (target) target.appendChild(copy);
            if (offsetX !== 0) copy.x += offsetX;
            if (offsetY !== 0) copy.y += offsetY;
          }
        } catch (error) {
          for (const copy of copies) if (!copy.removed) copy.remove();
          throw error;
        }
        figma.commitUndo();

        const results = copies.map((copy, i) => ({
          sourceId: sources[i].id,
          id: copy.id,
          name: copy.name,
          type: copy.type,
          parentId: copy.parent ? copy.parent.id : null,
          x: copy.x,
          y: copy.y,
          width: copy.width,
          height: copy.height,
        }));
        return { type: request.type, requestId: request.requestId, data: { count: results.length, copies: results } };
      }

      case "create_section": {
        const params = request.params || {};
        const ids = Array.isArray(params.nodeIds) ? params.nodeIds : [];
        const num = (key) => (typeof params[key] === "number" ? params[key] : undefined);

        // Check every input before changing anything.
        const target = params.parentId ? await figma.getNodeByIdAsync(params.parentId) : figma.currentPage;
        if (!target) throw new Error(`Node not found: ${params.parentId}`);
        if (!SECTION_PARENT_TYPES.includes(target.type)) {
          throw new Error(`parentId ${params.parentId} is ${target.type}; a section can only go into ${SECTION_PARENT_TYPES.join(" or ")}`);
        }
        await loadPageOf(target);
        const nodes = [];
        for (const id of ids) {
          const node = await figma.getNodeByIdAsync(id);
          checkMovable(node, id);
          if (pageOf(node) !== pageOf(target)) throw new Error(`Node ${id} is on another page than the new section`);
          if (isSameOrAncestor(node, target)) throw new Error(`Node ${id} contains parentId ${target.id}`);
          nodes.push(node);
        }

        // Canvas bounds of the section: the nodes plus padding, overridden by explicit values.
        let bounds = { x: 0, y: 0, width: 400, height: 400 };
        if (nodes.length > 0) {
          const pad = num("padding") !== undefined ? num("padding") : 80;
          const boxes = nodes.map((n) => n.absoluteBoundingBox || { ...canvasXY(n), width: n.width, height: n.height });
          const minX = Math.min(...boxes.map((b) => b.x));
          const minY = Math.min(...boxes.map((b) => b.y));
          const maxX = Math.max(...boxes.map((b) => b.x + b.width));
          const maxY = Math.max(...boxes.map((b) => b.y + b.height));
          bounds = { x: minX - pad, y: minY - pad, width: maxX - minX + 2 * pad, height: maxY - minY + 2 * pad };
        }
        const origin = target.type === "PAGE" ? { x: 0, y: 0 } : canvasXY(target);

        const section = figma.createSection();
        const log = moveLog();
        try {
          section.name = typeof params.name === "string" && params.name !== "" ? params.name : "Section";
          if (target !== section.parent) target.appendChild(section);
          section.x = num("x") !== undefined ? num("x") : bounds.x - origin.x;
          section.y = num("y") !== undefined ? num("y") : bounds.y - origin.y;
          section.resizeWithoutConstraints(num("width") || Math.max(bounds.width, 1), num("height") || Math.max(bounds.height, 1));
          for (const node of nodes) {
            log.record(node);
            reparent(node, section);
          }
        } catch (error) {
          const failure = log.failed(error);
          if (!section.removed && section.children.length === 0) section.remove();
          throw failure;
        }
        figma.commitUndo();

        return {
          type: request.type,
          requestId: request.requestId,
          data: { ...placement(section), childIds: section.children.map((c) => c.id) },
        };
      }

      case "move_nodes": {
        const params = request.params || {};
        const ids = Array.isArray(params.nodeIds) ? params.nodeIds : [];
        if (ids.length === 0) throw new Error("nodeIds is required for move_nodes");
        const hasXY = typeof params.x === "number" || typeof params.y === "number";
        if (hasXY && ids.length !== 1) throw new Error("x and y need exactly one node in nodeIds");
        const offsetX = typeof params.offsetX === "number" ? params.offsetX : 0;
        const offsetY = typeof params.offsetY === "number" ? params.offsetY : 0;

        // Check every input before moving anything.
        const target = params.parentId ? await resolveTarget(params.parentId) : null;
        const nodes = [];
        for (const id of ids) {
          const node = await figma.getNodeByIdAsync(id);
          checkMovable(node, id);
          if (target) {
            if (isSameOrAncestor(node, target)) throw new Error(`Node ${id} cannot move into itself or its own child ${target.id}`);
            if (node.type === "SECTION" && !SECTION_PARENT_TYPES.includes(target.type)) {
              throw new Error(`Node ${id} is a SECTION; it can only move into ${SECTION_PARENT_TYPES.join(" or ")}, not ${target.type}`);
            }
          }
          nodes.push(node);
        }

        const log = moveLog();
        try {
          for (const node of nodes) {
            log.record(node);
            if (target && node.parent !== target) reparent(node, target);
            if (typeof params.x === "number") node.x = params.x;
            if (typeof params.y === "number") node.y = params.y;
            if (offsetX !== 0) node.x += offsetX;
            if (offsetY !== 0) node.y += offsetY;
          }
        } catch (error) {
          throw log.failed(error);
        }
        figma.commitUndo();

        const moved = nodes.map(placement);
        return { type: request.type, requestId: request.requestId, data: { count: moved.length, moved } };
      }

      case "create_frame": {
        const params = request.params || {};
        // Check and parse every input before creating anything.
        const size = requireSize(params);
        checkNumberInRange(params.cornerRadius, "cornerRadius", 0);
        if (params.clipsContent !== undefined && typeof params.clipsContent !== "boolean") throw new Error("clipsContent must be a boolean");
        const fills = params.fills === undefined ? undefined : buildPaints(params.fills, "fills", size);
        const target = await resolveParent(params.parentId);
        const { x, y } = positionOf(params);

        const frame = figma.createFrame();
        placeNew(frame, target, () => {
          frame.name = typeof params.name === "string" && params.name !== "" ? params.name : "Frame";
          frame.resize(size.width, size.height);
          frame.x = x;
          frame.y = y;
          if (fills) frame.fills = fills;
          if (params.cornerRadius !== undefined) frame.cornerRadius = params.cornerRadius;
          frame.clipsContent = params.clipsContent === undefined ? true : params.clipsContent;
        });
        figma.commitUndo();
        return { type: request.type, requestId: request.requestId, data: placement(frame) };
      }

      case "create_shape": {
        const params = request.params || {};
        if (params.shape !== "RECTANGLE" && params.shape !== "ELLIPSE") {
          throw new Error(`shape must be RECTANGLE or ELLIPSE, got: ${String(params.shape)}`);
        }
        const size = requireSize(params);
        if (params.cornerRadius !== undefined && params.shape !== "RECTANGLE") throw new Error("cornerRadius applies to RECTANGLE only");
        checkNumberInRange(params.cornerRadius, "cornerRadius", 0);
        if (params.strokeWeight !== undefined && params.strokes === undefined) throw new Error("strokeWeight needs strokes");
        checkNumberInRange(params.strokeWeight, "strokeWeight", 0);
        checkNumberInRange(params.opacity, "opacity", 0, 1);
        const fills = params.fills === undefined ? undefined : buildPaints(params.fills, "fills", size);
        const strokes = params.strokes === undefined ? undefined : buildPaints(params.strokes, "strokes", size);
        const effects = params.effects === undefined ? undefined : buildEffects(params.effects, "effects");
        const target = await resolveParent(params.parentId);
        const { x, y } = positionOf(params);

        const shape = params.shape === "RECTANGLE" ? figma.createRectangle() : figma.createEllipse();
        placeNew(shape, target, () => {
          shape.name = typeof params.name === "string" && params.name !== "" ? params.name : (params.shape === "RECTANGLE" ? "Rectangle" : "Ellipse");
          shape.resize(size.width, size.height);
          shape.x = x;
          shape.y = y;
          if (fills) shape.fills = fills;
          if (strokes) shape.strokes = strokes;
          if (params.strokeWeight !== undefined) shape.strokeWeight = params.strokeWeight;
          if (params.cornerRadius !== undefined) shape.cornerRadius = params.cornerRadius;
          if (params.opacity !== undefined) shape.opacity = params.opacity;
          if (effects) shape.effects = effects;
        });
        figma.commitUndo();
        return { type: request.type, requestId: request.requestId, data: placement(shape) };
      }

      case "create_text": {
        const params = request.params || {};
        if (typeof params.text !== "string") throw new Error("text is required for create_text");
        if (!(isNumber(params.fontSize) && params.fontSize > 0)) throw new Error("fontSize must be a number greater than 0");
        for (const key of ["fontFamily", "fontStyle"]) {
          if (params[key] !== undefined && (typeof params[key] !== "string" || params[key] === "")) throw new Error(`${key} must be a non-empty string`);
        }
        if (params.textAlignHorizontal !== undefined && !["LEFT", "CENTER", "RIGHT"].includes(params.textAlignHorizontal)) {
          throw new Error(`textAlignHorizontal must be LEFT, CENTER or RIGHT, got: ${String(params.textAlignHorizontal)}`);
        }
        for (const key of ["width", "lineHeight"]) {
          if (params[key] !== undefined && !(isNumber(params[key]) && params[key] > 0)) throw new Error(`${key} must be a number greater than 0`);
        }
        if (params.letterSpacing !== undefined && !isNumber(params.letterSpacing)) throw new Error("letterSpacing must be a number");
        const fills = buildPaints(params.fills === undefined ? [{ type: "SOLID", color: "#000000" }] : params.fills, "fills");
        const target = await resolveParent(params.parentId);
        const { x, y } = positionOf(params);

        // Figma refuses to set characters until the font is loaded; a missing font is
        // reported with the styles that are installed, before anything is created.
        const font = { family: params.fontFamily || "Inter", style: params.fontStyle || "Regular" };
        await loadFontOrExplain(font);

        const text = figma.createText();
        placeNew(text, target, () => {
          text.fontName = font;
          text.fontSize = params.fontSize;
          text.characters = params.text;
          if (typeof params.name === "string" && params.name !== "") text.name = params.name;
          if (params.textAlignHorizontal !== undefined) text.textAlignHorizontal = params.textAlignHorizontal;
          if (params.lineHeight !== undefined) text.lineHeight = { value: params.lineHeight, unit: "PIXELS" };
          if (params.letterSpacing !== undefined) text.letterSpacing = { value: params.letterSpacing, unit: "PIXELS" };
          text.fills = fills;
          if (params.width !== undefined) {
            // resize turns auto-resize off, so fix the width first and let the height follow the text.
            text.resize(params.width, Math.max(text.height, 1));
            text.textAutoResize = "HEIGHT";
          } else {
            text.textAutoResize = "WIDTH_AND_HEIGHT";
          }
          text.x = x;
          text.y = y;
        });
        figma.commitUndo();
        return { type: request.type, requestId: request.requestId, data: placement(text) };
      }

      case "update_node": {
        const params = request.params || {};
        if (!params.nodeId) throw new Error("nodeId is required for update_node");
        const node = await figma.getNodeByIdAsync(params.nodeId);
        if (!node) throw new Error(`Node not found: ${params.nodeId}`);
        if (node.type === "DOCUMENT" || node.type === "PAGE") throw new Error(`Node ${params.nodeId} is a ${node.type}; update_node changes layers`);

        // Check and parse every input before changing anything.
        const fields = UPDATE_FIELDS.filter((key) => params[key] !== undefined);
        if (fields.length === 0) throw new Error(`pass at least one of ${UPDATE_FIELDS.join(", ")}`);
        checkUpdateValues(params);
        const unsupported = fields.filter((key) => !UPDATE_SUPPORT[key](node));
        if (unsupported.length > 0) {
          throw new Error(`Node ${params.nodeId} is a ${node.type} and does not support ${unsupported.join(", ")}`);
        }
        // Gradients are shaped by the size the node will have.
        const size = params.scale !== undefined
          ? { width: node.width * params.scale, height: node.height * params.scale }
          : { width: params.width !== undefined ? params.width : node.width, height: params.height !== undefined ? params.height : node.height };
        const fills = params.fills === undefined ? undefined : buildPaints(params.fills, "fills", size);
        const strokes = params.strokes === undefined ? undefined : buildPaints(params.strokes, "strokes", size);
        const effects = params.effects === undefined ? undefined : buildEffects(params.effects, "effects");

        // Figma can still refuse a step; put back what was already changed so the call
        // applies all of its fields or none.
        const reverts = [];
        const setProp = (key, value) => {
          const before = node[key];
          node[key] = value;
          reverts.push(() => { node[key] = before; });
        };
        try {
          if (params.scale !== undefined) {
            node.rescale(params.scale);
            reverts.push(() => node.rescale(1 / params.scale));
          }
          if (params.width !== undefined || params.height !== undefined) {
            const before = { width: node.width, height: node.height, autoResize: node.textAutoResize };
            resizeNode(node, params.width !== undefined ? params.width : before.width, params.height !== undefined ? params.height : before.height);
            reverts.push(() => {
              resizeNode(node, before.width, before.height);
              if (before.autoResize !== undefined) node.textAutoResize = before.autoResize;
            });
            // resize fixes a text box in both directions; a width alone should still let the height follow.
            if (node.type === "TEXT" && params.height === undefined) node.textAutoResize = "HEIGHT";
          }
          if (params.rotation !== undefined) setProp("rotation", params.rotation);
          if (params.x !== undefined) setProp("x", params.x);
          if (params.y !== undefined) setProp("y", params.y);
          if (params.name !== undefined) setProp("name", params.name);
          if (fills) setProp("fills", fills);
          if (strokes) setProp("strokes", strokes);
          if (params.strokeWeight !== undefined) setProp("strokeWeight", params.strokeWeight);
          if (params.cornerRadius !== undefined) setProp("cornerRadius", params.cornerRadius);
          if (params.opacity !== undefined) setProp("opacity", params.opacity);
          if (effects) setProp("effects", effects);
          if (params.visible !== undefined) setProp("visible", params.visible);
        } catch (error) {
          for (const revert of reverts.reverse()) {
            try {
              revert();
            } catch (_) {
              // best effort: the original error is the one to report
            }
          }
          throw error;
        }
        figma.commitUndo();
        return { type: request.type, requestId: request.requestId, data: { ...placement(node), updated: fields } };
      }

      default:
        throw new Error(`Unknown request type: ${request.type}`);
    }
  } catch (error) {
    return {
      type: request.type,
      requestId: request.requestId,
      error: describeError(error),
    };
  }
};

figma.showUI(__html__, { width: 320, height: 180 });
sendStatus();

figma.on("selectionchange", () => {
  sendStatus();
});

// The pairing token is stored per user in clientStorage (only plugin main code
// can reach it) and handed to the UI, which presents it to the server.
const TOKEN_KEY = "pairingToken";

const sendToken = async () => {
  const token = await figma.clientStorage.getAsync(TOKEN_KEY);
  figma.ui.postMessage({ type: "token", token: typeof token === "string" ? token : "" });
};

figma.ui.onmessage = async (message) => {
  if (message.type === "ui-ready") {
    sendStatus();
    return;
  }
  if (message.type === "get-token") {
    await sendToken();
    return;
  }
  if (message.type === "save-token") {
    try {
      await figma.clientStorage.setAsync(TOKEN_KEY, String(message.token || ""));
    } catch (err) {
      figma.ui.postMessage({ type: "token", token: "", error: `Could not save the token: ${err instanceof Error ? err.message : String(err)}` });
      return;
    }
    await sendToken();
    return;
  }
  if (message.type === "server-request") {
    const response = await handleRequest(message.payload);
    try {
      figma.ui.postMessage(response);
    } catch (err) {
      figma.ui.postMessage({
        type: response.type,
        requestId: response.requestId,
        error: err instanceof Error ? err.message : String(err),
      });
    }
  }
};
