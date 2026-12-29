// The three.js custom layer: aircraft, their vertical lines and trails.
import {
  BufferGeometry, Camera, CircleGeometry, Color, DoubleSide, Float32BufferAttribute, Group,
  InstancedBufferAttribute, InstancedMesh, Matrix4, Mesh, MeshBasicMaterial, NotEqualStencilFunc,
  Object3D, PlaneGeometry, ReplaceStencilOp, RingGeometry, Scene, ShaderMaterial, Vector3,
  WebGLRenderer,
} from 'three';
import { LineMaterial } from 'three/addons/lines/LineMaterial.js';
import { LineSegments2 } from 'three/addons/lines/LineSegments2.js';
import { LineSegmentsGeometry } from 'three/addons/lines/LineSegmentsGeometry.js';

import { EMERGENCY_COLOR, colorOf } from '../colors.js';
import { onlineLook, onlineRuns, ownLook, ownRuns, trailRuns } from '../join.js';
import {
  fitLabels, fitOwnLabels, symbolBox,
} from '../labels.js';
import { controlRects, labelSizer } from '../labelRoom.js';
import {
  distanceNm, fitRadiusNm, hasPosition,
} from '../lib.js';
import {
  flipsLeft, LABEL_MARGIN_PX, labelText, placeLabel,
} from '../labels.js';
import {
  gapAnchor, gapText, keepWithin, PROXIMITY_COLOR,
} from '../proximity.js';
import {
  AIRCRAFT_PX, GLIDE_MIN_MS, NM_TO_M, PHONE_SCALE, RING_SHARE, aircraftScale, climbPitch,
  curtainGeometry, fillAltitudes, glideDelay, heightMeters, horizonY, isMoving,
  modelScale, nextMotion, pickLabel, pickNearest, positionAt, quadFade, thinLabels, wallQuad,
} from './math.js';
import { fadeAlong } from './fade.js';
import {
  aircraftGeometry, dotGeometry, dotOutlineGeometry, dotRimGeometry, outlineGeometry, rimGeometry,
} from './model.js';
import { headingOf } from '../direction.js';

// Half the length of an aircraft in CSS pixels.
// The sky starts this far below the computed end of the ground, so that no edge shows.
const HORIZON_DROP_PX = 5;
// Where a curtain's foot may be, in shares of the map's height below the end of the drawn
// ground: nowhere in the first, where the haze hides the ground, and fading in up to the second.
const FOOT_GONE = 0.02;
const FOOT_CLEAR = 0.1;
const WALL_OPACITY = 0.25;
// A single curtain may show more than many over each other.
const ONLINE_WALL_OPACITY = { selected: 0.22, all: 0.09 };
const ONLINE_FOLD_OPACITY = { selected: 0.4, all: 0.22 };
// Folds of the curtain per fitted radius, and the radius without one.
const FOLDS_PER_RADIUS = 30;
const DEFAULT_RADIUS_NM = 25;
const PICK_RADIUS_PX = 30;
// Half the width of the online rim, in the model's units.
const RIM_HALF = 0.17;
const CONTROLS_MS = 500;
// How far the haze reaches below the horizon and fades into the sky above it, as shares
// of the view height.
const HAZE_DEPTH = 0.16;
// The sky turns blue within this share of what shows of it, and of the view at most.
const SKY_BLEND = 0.3;
const SKY_BLEND_VISIBLE = 0.7;
// Line widths in CSS pixels.
const WIDTHS = {
  trail: 3.5, onlineTrail: 1.5, edge: 6, stem: 1.5, outline: 2, fold: 1, pairEdge: 5, pair: 2.5,
};

export function createAircraftLayer({
  frame, labels, reducedMotion, dark, sky,
}) {
  const scene = new Scene();
  // The sky, and a haze over the far ground, drawn before the aircraft so that neither
  // covers them. MapLibre's own sky ignores the camera padding and would not meet the ground.
  const skyScene = new Scene();
  // As sRGB numbers: a custom shader gets no color space conversion.
  const srgb = (color) => new Vector3(...[1, 3, 5].map((i) => parseInt(color.slice(i, i + 2), 16) / 255));
  const skyMaterial = new ShaderMaterial({
    transparent: true,
    depthTest: false,
    depthWrite: false,
    uniforms: {
      zenith: { value: srgb(sky.top) },
      haze: { value: srgb(sky.horizon) },
      horizon: { value: 1 },
      depth: { value: HAZE_DEPTH * 2 },
      blend: { value: 1 },
    },
    vertexShader: `varying float y;
      void main() { y = position.y; gl_Position = vec4(position.xy, 0.0, 1.0); }`,
    fragmentShader: `uniform vec3 zenith; uniform vec3 haze; uniform float horizon;
      uniform float depth; uniform float blend; varying float y;
      void main() {
        if (y >= horizon) {
          float high = clamp((y - horizon) / blend, 0.0, 1.0);
          gl_FragColor = vec4(mix(haze, zenith, 1.0 - (1.0 - high) * (1.0 - high)), 1.0);
        } else {
          float near = 1.0 - clamp((horizon - y) / depth, 0.0, 1.0);
          gl_FragColor = vec4(haze, smoothstep(0.0, 1.0, near));
        }
      }`,
  });
  const skyMesh = new Mesh(new PlaneGeometry(2, 2), skyMaterial);
  skyMesh.frustumCulled = false;
  skyScene.add(skyMesh);
  const root = new Group();
  root.matrixAutoUpdate = false;
  scene.add(root);
  const camera = new Camera();
  const frameMatrix = new Matrix4()
    .makeTranslation(frame.origin.x, frame.origin.y, 0)
    .scale(new Vector3(frame.unit, -frame.unit, frame.unit));
  const projection = new Matrix4();
  const view = new Matrix4();
  const point = new Vector3();

  const shared = {
    body: aircraftGeometry(),
    outline: outlineGeometry(),
    rim: rimGeometry(RIM_HALF),
    // Without a direction.
    dot: dotGeometry(),
    dotOutline: dotOutlineGeometry(),
    dotRim: dotRimGeometry(RIM_HALF),
    stem: new LineSegmentsGeometry().setPositions([0, 0, 0, 0, 0, 1]),
    mark: new CircleGeometry(0.28, 20),
    pulse: new RingGeometry(1.25, 1.5, 32),
  };
  const lineMaterial = (options) => new LineMaterial({ transparent: true, ...options });
  // Above which height a foot shows nothing and how far below that it shows fully, in screen
  // units of -1 to 1; shared by all curtain materials.
  const ground = { groundEnd: { value: 1 }, groundFade: { value: 0.05 } };
  // A curtain whose foot is lost in the haze, or past the far plane that ends the ground,
  // would hang in the sky. So it goes by its foot: foot is its position in the vertex shader.
  function byFoot(material, foot) {
    material.onBeforeCompile = (shader) => {
      Object.assign(shader.uniforms, ground);
      shader.vertexShader = `varying vec4 vFoot;\n${shader.vertexShader.replace(/}\s*$/,
        `  vFoot = projectionMatrix * modelViewMatrix * vec4(${foot}, 0.0, 1.0);\n}`)}`;
      shader.fragmentShader = `varying vec4 vFoot; uniform float groundEnd; uniform float groundFade;\n${
        shader.fragmentShader.replace(/}\s*$/,
          '  gl_FragColor.a *= 1.0 - smoothstep(groundEnd - groundFade, groundEnd, vFoot.y / vFoot.w);\n}')}`;
    };
    // Compiled apart from the same kind of material without this.
    material.customProgramCacheKey = () => `foot ${foot}`;
    return material;
  }
  // Multiplies the opacity by a share given per vertex, or per end of a line's segment.
  function byFade(material, declaration, value) {
    const before = material.onBeforeCompile.bind(material);
    const key = material.customProgramCacheKey.call(material);
    material.onBeforeCompile = (shader) => {
      before(shader);
      shader.vertexShader = `${declaration}\nvarying float vFade;\n${
        shader.vertexShader.replace(/}\s*$/, `  vFade = ${value};\n}`)}`;
      shader.fragmentShader = `varying float vFade;\n${
        shader.fragmentShader.replace(/}\s*$/, '  gl_FragColor.a *= vFade;\n}')}`;
    };
    material.customProgramCacheKey = () => `${key} fade`;
    return material;
  }
  const fadedLine = (material) => byFade(material, 'attribute vec2 instanceFade;',
    'position.y < 0.5 ? instanceFade.x : instanceFade.y');
  const wallLook = (options) => byFade(byFoot(new MeshBasicMaterial({
    transparent: true, side: DoubleSide, depthWrite: false, ...options,
  }), 'position.xy'), 'attribute float fade;', 'fade');
  // Where the round ends of a line's segments overlap, a see-through line would show dark
  // dots. So a pixel takes each track once: it is marked in the stencil with the track's ref.
  const once = (material) => {
    material.stencilWrite = true;
    material.stencilFunc = NotEqualStencilFunc;
    material.stencilZPass = ReplaceStencilOp;
    material.depthWrite = false;
    return material;
  };
  // A fold is a vertical segment, so either end gives its foot.
  const foldLook = (options) => byFoot(lineMaterial({ depthWrite: false, ...options }),
    'instanceStart.xy');
  // A plane's foot mark lies on the ground, so each of its points is its own foot.
  shared.markMaterial = wallLook({ color: '#1f2937', opacity: 0.45 });
  const lines = {
    trail: once(fadedLine(lineMaterial({ vertexColors: true, opacity: 0.8 }))),
    edge: once(fadedLine(lineMaterial({ color: '#ffffff', opacity: 0.55 }))),
    // A stem is one segment up from its foot, placed by the object's position.
    stem: foldLook({ color: '#6b7280', opacity: 0.75, depthWrite: true }),
    onlineTrail: once(fadedLine(lineMaterial({ vertexColors: true, opacity: 0.75 }))),
    onlineFold: fadedLine(foldLook({ vertexColors: true })),
    // Drawn before the bodies and without depth: they cover it, leaving a rim around them.
    outline: lineMaterial({ color: '#ffffff', transparent: false, depthWrite: false }),
    pairEdge: lineMaterial({ color: '#2a1200', depthWrite: false }),
    pair: lineMaterial({ color: PROXIMITY_COLOR, depthWrite: false }),
  };

  // HTML, so it is a true circle facing the viewer at any tilt. Below the labels.
  const ring = document.createElement('div');
  ring.className = 'ring3d';
  labels.prepend(ring);
  const planes = new Map();
  const trails = new Map();
  // Stencil marks: 1 for the online lines, two for each own track (casing and line).
  const ONLINE_REF = 1;
  let tracks = 0;
  const walls = new Map();
  // The start and end marks of a past flight.
  let ends = [];
  // Close pairs by key: a line at the true heights and a label.
  const links = new Map();
  let endsKey = '';
  let renderer;
  let map;
  let state = { view: { aircraft: [], trails: new Map() }, selected: undefined, exaggeration: 3 };
  let screen = [];
  let enlarged = 1;
  let labelBoxes = [];
  let dirty = false;
  // The one pending frame of the gliding.
  let glide;

  function addLines(geometry, material, order = 0) {
    const object = new LineSegments2(geometry, material);
    object.frustumCulled = false;
    object.renderOrder = order;
    root.add(object);
    return object;
  }

  function addMesh(geometry, material) {
    const mesh = new Mesh(geometry, material);
    mesh.frustumCulled = false;
    root.add(mesh);
    return mesh;
  }

  function createPlane() {
    const material = new MeshBasicMaterial({ vertexColors: true, side: DoubleSide });
    const element = document.createElement('div');
    element.className = 'plane-label';
    labels.append(element);
    const body = addMesh(shared.body, material);
    body.rotation.order = 'ZXY';
    const outline = new LineSegments2(shared.outline, lines.outline);
    outline.frustumCulled = false;
    outline.renderOrder = -1;
    body.add(outline);
    const pulse = addMesh(shared.pulse, new MeshBasicMaterial({
      color: EMERGENCY_COLOR, transparent: true, side: DoubleSide, depthWrite: false,
    }));
    return {
      body,
      outline,
      material,
      pulse,
      element,
      stem: addLines(shared.stem, lines.stem),
      mark: addMesh(shared.mark, shared.markMaterial),
      motion: undefined,
      size: { width: 0, height: 0 },
    };
  }

  function removeLink(link) {
    root.remove(...link.lines);
    link.geometry.dispose();
    link.element.remove();
  }

  function updateLinks() {
    const present = new Set();
    const paired = new Set();
    for (const pair of state.pairs ?? []) {
      const a = planes.get(pair.a.hex);
      const b = planes.get(pair.b.hex);
      if (!a || !b) continue;
      present.add(pair.key);
      paired.add(a).add(b);
      if (!links.has(pair.key)) {
        const geometry = new LineSegmentsGeometry().setPositions([0, 0, 0, 0, 0, 0]);
        const element = document.createElement('div');
        element.className = 'near-label near-label3d';
        labels.append(element);
        links.set(pair.key, {
          geometry,
          element,
          lines: [addLines(geometry, lines.pairEdge, 2), addLines(geometry, lines.pair, 3)],
          size: { width: 0, height: 0 },
          box: {
            hex: pair.key, x: 0, y: 0, width: 0, height: 0,
          },
          at: { x: 0, y: 0 },
          shown: false,
        });
      }
      const link = links.get(pair.key);
      link.ends = [a, b];
      const text = gapText(pair);
      if (link.element.textContent !== text) {
        link.element.textContent = text;
        link.size.width = 0;
      }
    }
    for (const [key, link] of links) {
      if (!present.has(key)) {
        removeLink(link);
        links.delete(key);
      }
    }
    for (const plane of planes.values()) {
      // The emergency mark wins over the proximity ring.
      const near = paired.has(plane) && !plane.item.emergency;
      if (near && !plane.near) {
        plane.near = document.createElement('div');
        plane.near.className = 'near3d';
        labels.prepend(plane.near);
      } else if (!near && plane.near) {
        plane.near.remove();
        plane.near = undefined;
      }
    }
  }

  // Writes into the buffers that exist, as this runs on every frame.
  function placeLinkLines() {
    for (const { geometry, ends: [a, b] } of links.values()) {
      const { data } = geometry.attributes.instanceStart;
      data.array[0] = a.body.position.x;
      data.array[1] = a.body.position.y;
      data.array[2] = a.body.position.z;
      data.array[3] = b.body.position.x;
      data.array[4] = b.body.position.y;
      data.array[5] = b.body.position.z;
      data.needsUpdate = true;
    }
  }

  function placeNearRings() {
    const radius = (RING_SHARE + 0.45) * AIRCRAFT_PX * enlarged;
    for (const plane of planes.values()) {
      if (!plane.near) continue;
      const { style } = plane.near;
      style.visibility = plane.screen ? 'visible' : 'hidden';
      if (!plane.screen) continue;
      style.width = `${2 * radius}px`;
      style.height = `${2 * radius}px`;
      style.transform = `translate(${plane.screen.x - radius}px, ${plane.screen.y - radius}px)`;
    }
  }

  function placeGaps(boxes, width) {
    for (const link of links.values()) {
      const [a, b] = link.ends;
      link.shown = Boolean(a.screen && b.screen);
      link.element.style.visibility = link.shown ? 'visible' : 'hidden';
      if (!link.shown) continue;
      if (!link.size.width) {
        link.size.width = link.element.offsetWidth;
        link.size.height = link.element.offsetHeight;
      }
      gapAnchor(a.screen, b.screen, link.at);
      const { box } = link;
      link.at.x = keepWithin(link.at.x, link.size.width, width);
      box.x = link.at.x - link.size.width / 2;
      box.y = link.at.y;
      box.width = link.size.width;
      box.height = link.size.height;
      link.element.style.transform = `translate(${box.x}px, ${box.y}px)`;
      boxes.push(box);
    }
  }

  // The trails, curtains and folds of all online aircraft: one object each.
  let onlinePaths = { key: [], objects: [] };
  const onlineWall = wallLook({ vertexColors: true });

  function removeOnlinePaths() {
    for (const object of onlinePaths.objects) {
      root.remove(object);
      object.geometry.dispose();
    }

    onlinePaths = { key: [], objects: [] };
  }

  function fadedSegments(object, shares) {
    object.geometry.setAttribute('instanceFade',
      new InstancedBufferAttribute(new Float32Array(shares), 2));
    return object;
  }

  function marked(object, ref) {
    object.onBeforeRender = (...args) => {
      // LineSegments2 sets the resolution here.
      Object.getPrototypeOf(object).onBeforeRender.apply(object, args);
      object.material.stencilRef = ref;
    };
    return object;
  }

  // Where the points of a drawn trail are. Heights are filled in over the whole trail, so
  // that both sources meet. An estimated point is marked by a fourth element.
  function placed(trail) {
    const points = trailRuns(trail).flatMap((run) => run.points);
    const feet = fillAltitudes(points);
    const heights = new Map(points.map((p, i) => [p, feet[i]]));
    // One fade over the whole track, whichever source its parts are from.
    const fades = fadeAlong(points.map((p) => frame.toLocal(p.lon, p.lat, 0)));
    const shares = new Map(points.map((p, i) => [p, fades[i]]));
    const local = (p) => {
      const at = frame.toLocal(p.lon, p.lat,
        heightMeters(heights.get(p), false, state.exaggeration));
      return [...at, Boolean(p.estimated), shares.get(p)];
    };
    return { feet, local };
  }

  // Changes when another part of a trail turns out to be online.
  const sources = (points) => [points.filter((point) => point.online).length,
    Boolean(points.at(-1)?.online)];

  function updateOnlinePaths() {
    const items = state.flight ? []
      : onlineLook(state.view.trails, state.view.aircraft, state.online ?? []);
    const radius = fitRadiusNm(state.farthestNm) || DEFAULT_RADIUS_NM;
    const gap = (radius * NM_TO_M) / FOLDS_PER_RADIUS;
    const curtained = (item) => state.curtain === 'all'
      || (state.curtain === 'selected' && item.hex === state.selected);
    const colors = items.map((item) => colorOf(state.view.colors, item));
    const key = [state.exaggeration, gap, state.curtain,
      state.curtain === 'selected' ? state.selected : '', ...colors,
      ...items.map((item) => item.trail)];
    if (key.length === onlinePaths.key.length && key.every((part, i) => part === onlinePaths.key[i])) {
      return;
    }
    removeOnlinePaths();
    onlinePaths.key = key;
    // All in one object each, told apart by the color of each vertex.
    const segments = [];
    const walls3d = [];
    const folds = [];
    const wallFades = [];
    const foldFades = [];
    const wallColors = [];
    const foldColors = [];
    const paint = (into, count, { r, g, b }) => {
      for (let i = 0; i < count; i += 1) into.push(r, g, b);
    };
    items.forEach((item, index) => {
      const color = new Color(colors[index]);
      const { feet, local } = placed(item.trail);
      // The newest first, so that it stays on top where a track crosses itself.
      for (const run of [...onlineRuns(item.trail)].reverse()) {
        const at = run.points.map(local);
        for (let i = at.length - 1; i > 0; i -= 1) {
          segments.push({ ends: [at[i - 1], at[i]], color });
        }
        if (feet[0] === null || !curtained(item)) continue;
        const {
          wall, posts, wallFade = [], postFade = [],
        } = curtainGeometry(at, gap);
        for (const value of wall) walls3d.push(value);
        for (const value of posts) folds.push(value);
        for (const value of wallFade) wallFades.push(value);
        for (const value of postFade) foldFades.push(value);
        paint(wallColors, wall.length / 3, color);
        paint(foldColors, posts.length / 3, color);
      }
    });
    // A pixel takes only one of the online tracks, so the less faded ones are drawn first:
    // where two cross, the faint end of one does not cut into the other.
    const strength = ({ ends: [a, b] }) => a[4] + b[4];
    segments.sort((a, b) => strength(b) - strength(a));
    const objects = [];
    const lineObject = (positions, shares, material, order) => {
      const object = fadedSegments(
        addLines(new LineSegmentsGeometry().setPositions(positions), material, order), shares,
      );
      objects.push(object);
      return object;
    };
    // Before the aircraft, so that a trail never covers the one it ends at.
    if (segments.length) {
      const track = lineObject(segments.flatMap(({ ends: [a, b] }) => [
        ...a.slice(0, 3), ...b.slice(0, 3)]), segments.flatMap(({ ends: [a, b] }) => [a[4], b[4]]),
      lines.onlineTrail, -2.1);
      const tints = [];
      for (const { color } of segments) paint(tints, 2, color);
      track.geometry.setColors(tints);
      marked(track, ONLINE_REF);
    }
    if (folds.length) {
      lines.onlineFold.opacity = ONLINE_FOLD_OPACITY[state.curtain];
      lineObject(folds, foldFades, lines.onlineFold, -2.6).geometry.setColors(foldColors);
    }
    if (walls3d.length) {
      onlineWall.opacity = ONLINE_WALL_OPACITY[state.curtain];
      const mesh = wallMesh(walls3d, wallFades, onlineWall);
      mesh.geometry.setAttribute('color', new Float32BufferAttribute(wallColors, 3));
      mesh.renderOrder = -2.5;
      objects.push(mesh);
    }
    onlinePaths.objects = objects;
  }

  // Two instanced meshes, a rim and the bodies, however many aircraft there are.
  const online = {
    items: [], meshes: undefined, capacity: 0, screen: [], tags: new Map(), hovered: undefined,
    boxes: [], memory: new Map(),
  };
  const sizeOfLabel = labelSizer();
  // Read from the page now and then only: the controls seldom move.
  let controls = { boxes: [], at: -Infinity };
  let ownMemory = new Map();
  const dummy = new Object3D();
  dummy.rotation.order = 'ZXY';
  const tint = new Color();

  function removeOnlineMeshes() {
    for (const mesh of online.meshes ?? []) {
      root.remove(mesh);
      mesh.material.dispose();
      mesh.dispose();
    }
    online.meshes = undefined;
    online.capacity = 0;
  }

  function createOnlineMeshes(capacity) {
    removeOnlineMeshes();
    online.capacity = capacity;
    const options = { side: DoubleSide, transparent: true, depthWrite: false };
    // Rim and body of the airliner, then of the dot; each aircraft shows one pair.
    online.meshes = [shared.rim, shared.body, shared.dotRim, shared.dot].map((geometry, i) => {
      const material = new MeshBasicMaterial(i % 2
        ? { ...options, vertexColors: true } : { ...options, color: '#ffffff' });
      const mesh = new InstancedMesh(geometry, material, capacity);
      mesh.frustumCulled = false;
      // Before everything else that is transparent, so that own aircraft stay on top.
      mesh.renderOrder = -1.5 + (i % 2) * 0.1;
      root.add(mesh);
      return mesh;
    });
  }

  function updateOnline() {
    const items = state.flight ? [] : state.online ?? [];
    online.items = items.map((item) => ({
      item,
      local: frame.toLocal(item.lon, item.lat,
        heightMeters(item.altitude, item.on_ground, state.exaggeration)),
    }));
    if (items.length > online.capacity) createOnlineMeshes(Math.max(64, items.length * 2));
    if (!online.meshes) return;
    for (const mesh of online.meshes) mesh.count = items.length;
    for (const bodies of [online.meshes[1], online.meshes[3]]) {
      items.forEach((item, i) => bodies.setColorAt(i, tint.set(colorOf(state.view.colors, item))));
      if (bodies.instanceColor) bodies.instanceColor.needsUpdate = true;
    }
  }

  // Their size on screen depends on the camera; where they are only on the data.
  function placeOnline(viewport, ratio, focal, unitLength) {
    online.screen = [];
    if (!online.meshes) return;
    online.items.forEach(({ item, local }, i) => {
      point.set(...local).applyMatrix4(view);
      const depth = -point.z;
      const size = depth > 0 ? modelScale(AIRCRAFT_PX * enlarged * ratio, depth,
        focal, viewport.height, unitLength) : 0;
      dummy.position.set(...local);
      const heading = headingOf(item);
      dummy.rotation.set(0, 0, (-(heading ?? 0) * Math.PI) / 180);
      // The first two meshes are the airliner, the others the dot.
      online.meshes.forEach((mesh, part) => {
        dummy.scale.setScalar((part > 1) === (heading === undefined) ? size : 0);
        dummy.updateMatrix();
        mesh.setMatrixAt(i, dummy.matrix);
      });
      if (depth <= 0) return;
      point.applyMatrix4(projection);
      online.screen.push({
        hex: item.hex,
        item,
        x: ((point.x + 1) / 2) * (viewport.width / ratio),
        y: ((1 - point.y) / 2) * (viewport.height / ratio),
      });
    });
    for (const mesh of online.meshes) mesh.instanceMatrix.needsUpdate = true;
  }

  function onlineTag(hex, item) {
    if (!online.tags.has(hex)) {
      const element = document.createElement('div');
      element.className = 'plane-label online';
      labels.append(element);
      online.tags.set(hex, { element, words: '', transform: '' });
    }
    const tag = online.tags.get(hex);
    const words = labelText(item);
    if (tag.words !== words) {
      tag.words = words;
      tag.element.textContent = words;
    }
    tag.element.classList.toggle('selected', hex === state.selected);
    tag.element.classList.toggle('emergency', Boolean(item.emergency));
    return tag;
  }

  function showTag(tag, box) {
    const transform = `translate(${Math.round(box.x)}px, ${Math.round(box.y)}px)`;
    if (tag.transform !== transform) {
      tag.transform = transform;
      tag.element.style.transform = transform;
      tag.element.style.visibility = 'visible';
    }
  }

  // The selected one, and one pointed at that has no label, go with the own labels.
  function onlineForced(width, boxes) {
    const wanted = new Set([state.selected]);
    if (!online.memory.get(online.hovered)?.shown) wanted.add(online.hovered);
    for (const { hex, item, ...at } of online.screen.filter((entry) => wanted.has(entry.hex))) {
      const box = placeLabel(at, sizeOfLabel(labelText(item)), width, AIRCRAFT_PX * enlarged);
      showTag(onlineTag(hex, item), box);
      boxes.push({ hex, ...box, forced: true });
    }
    return wanted;
  }

  // How much of the map's lower edge the sheet covers.
  const bottomInset = () => parseFloat(labels.parentElement.style.getPropertyValue('--inset')) || 0;

  function readControls() {
    const now = performance.now();
    if (now - controls.at > CONTROLS_MS) {
      controls = { boxes: controlRects(labels, '.maplibregl-ctrl'), at: now };
    }
    return controls.boxes;
  }

  function receiverBoxes(width, height) {
    const { receiver } = state.view;
    if (!receiver) return [];
    point.set(...frame.toLocal(receiver.lon, receiver.lat, 0)).applyMatrix4(view);
    if (point.z >= 0) return [];
    point.applyMatrix4(projection);
    return [symbolBox({ x: ((point.x + 1) / 2) * width, y: ((1 - point.y) / 2) * height }, 10)];
  }

  // The own labels that are not forced, in the room the forced and gap labels leave. Adds
  // those shown to shown, and their boxes to boxes.
  function fitOwn(width, boxes, others, shown) {
    const height = labels.clientHeight;
    const taken = [...readControls(), ...receiverBoxes(width, height)];
    for (const plane of planes.values()) {
      if (plane.screen) taken.push(symbolBox(plane.screen, AIRCRAFT_PX * enlarged));
    }
    for (const at of online.screen) {
      taken.push(symbolBox(at, AIRCRAFT_PX * enlarged));
    }
    const fitted = fitOwnLabels(others, {
      width,
      height: height - bottomInset(),
      taken,
      fixed: boxes.filter((box) => shown.has(box.hex)),
    }, ownMemory, performance.now());
    ownMemory = fitted.memory;
    for (const { hex, home } of others) {
      const box = fitted.boxes.get(hex);
      if (box) shown.add(hex);
      // A hidden one waits at home, to be shown from there.
      boxes.push({ hex, ...(box ?? home) });
    }
  }

  // The others in the room that is left, nearest to the receiver first.
  function onlineFitted(width, taken, forced) {
    if (!online.screen.length && !online.tags.size) {
      online.boxes = [];
      return;
    }
    const height = labels.clientHeight;
    const { receiver } = state.view;
    const now = performance.now();
    const inset = bottomInset();
    const items = [];
    for (const { hex, item, ...anchor } of online.screen) {
      if (anchor.x < 0 || anchor.x > width || anchor.y < 0 || anchor.y > height) continue;
      taken.push(symbolBox(anchor, AIRCRAFT_PX * enlarged));
      if (forced.has(hex)) continue;
      items.push({
        hex,
        item,
        anchor,
        size: sizeOfLabel(labelText(item)),
        clear: AIRCRAFT_PX * enlarged + 3,
        rank: item.emergency ? -1 : (receiver ? distanceNm(receiver, item) : 0),
      });
    }
    for (const plane of planes.values()) {
      if (plane.screen) taken.push(symbolBox(plane.screen, AIRCRAFT_PX * enlarged));
    }
    taken.push(...receiverBoxes(width, height));
    const fitted = fitLabels(items, {
      width, height: height - inset, taken: [...taken, ...controls.boxes],
    }, online.memory, now);
    online.memory = fitted.memory;
    online.boxes = [];
    for (const { hex, item } of items) {
      const box = fitted.boxes.get(hex);
      if (!box) continue;
      showTag(onlineTag(hex, item), box);
      online.boxes.push({ hex, ...box });
    }
    for (const [hex, tag] of online.tags) {
      if (!forced.has(hex) && !fitted.boxes.has(hex)) {
        tag.element.remove();
        online.tags.delete(hex);
      }
    }
    // A selected or pointed at one that has left the picture.
    for (const [hex, tag] of online.tags) {
      if (forced.has(hex) && !online.screen.some((entry) => entry.hex === hex)) {
        tag.element.remove();
        online.tags.delete(hex);
      }
    }
  }

  function removePlane(plane) {
    plane.near?.remove();
    root.remove(plane.body, plane.pulse, plane.stem, plane.mark);
    plane.material.dispose();
    plane.pulse.material.dispose();
    plane.element.remove();
  }

  function updatePlanes(jump) {
    const now = performance.now();
    const present = new Set();
    for (const item of state.view.aircraft.filter(hasPosition)) {
      present.add(item.hex);
      if (!planes.has(item.hex)) planes.set(item.hex, createPlane());
      const plane = planes.get(item.hex);
      plane.item = item;
      const meters = heightMeters(item.altitude, item.on_ground, state.exaggeration);
      plane.motion = nextMotion(plane.motion, frame.toLocal(item.lon, item.lat, meters), now,
        jump || reducedMotion || Boolean(state.view.replay));
      plane.material.color.set(colorOf(state.view.colors, item));
      const heading = headingOf(item);
      const known = heading !== undefined;
      plane.body.geometry = known ? shared.body : shared.dot;
      plane.outline.geometry = known ? shared.outline : shared.dotOutline;
      // A dot has neither nose nor pitch.
      plane.body.rotation.set(
        known ? climbPitch(item.vert_rate, item.speed, state.exaggeration) : 0, 0,
        known ? (-heading * Math.PI) / 180 : 0);
      const text = labelText(item);
      if (plane.element.textContent !== text) {
        plane.element.textContent = text;
        plane.size = { width: 0, height: 0 };
      }
      plane.element.classList.toggle('selected', item.hex === state.selected);
      plane.element.classList.toggle('emergency', Boolean(item.emergency));
    }
    for (const [hex, plane] of planes) {
      if (!present.has(hex)) {
        removePlane(plane);
        planes.delete(hex);
      }
    }
  }

  function removeTrail(trail) {
    for (const object of trail.objects) {
      root.remove(object);
      object.geometry.dispose();
    }
    trail.objects = [];
  }

  function buildTrail(received, color, ref) {
    const { local } = placed(received);
    const positions = [];
    const colors = [];
    const shares = [];
    const { r, g, b } = new Color(color);
    for (const run of [...ownRuns(received)].reverse()) {
      const at = run.points.map(local);
      for (let i = at.length - 1; i > 0; i -= 1) {
        positions.push(...at[i - 1].slice(0, 3), ...at[i].slice(0, 3));
        colors.push(r, g, b, r, g, b);
        shares.push(at[i - 1][4], at[i][4]);
      }
    }
    if (!positions.length) return [];
    const geometry = () => new LineSegmentsGeometry().setPositions(positions);
    const faded = (object, mark) => marked(fadedSegments(object, shares), mark);
    const main = faded(addLines(geometry().setColors(colors), lines.trail, 1), ref + 1);
    // A white casing sets the trails off from a dark ground.
    return dark ? [faded(addLines(geometry(), lines.edge, 0), ref), main] : [main];
  }

  // What has a trail now: the live aircraft, or the past flight being shown.
  function drawnTrails() {
    const { flight } = state;
    if (flight) {
      return new Map(flight.points.length
        ? [[`past-${flight.id}`, { points: flight.points, color: flight.color }]] : []);
    }
    return new Map(Array.from(ownLook(state.view.trails, state.view.aircraft, state.online ?? []),
      ([hex, { points, item }]) => [hex, { points, color: colorOf(state.view.colors, item) }]));
  }

  function removeEnds() {
    for (const end of ends) {
      end.dot.remove();
      end.element.remove();
    }
    ends = [];
  }

  function updateEnds() {
    const { flight } = state;
    const key = flight ? [flight.id, flight.points.length, state.exaggeration].join() : '';
    if (key === endsKey) return;
    endsKey = key;
    removeEnds();
    if (!flight?.points.length) return;
    const feet = fillAltitudes(flight.points);
    ends = flight.ends.map(({ kind, text, point: at }) => {
      const dot = document.createElement('div');
      dot.className = `past-dot ${kind}`;
      dot.style.setProperty('--c', flight.color);
      const element = document.createElement('span');
      element.className = `plane-label past-label ${kind}`;
      element.textContent = text;
      labels.append(dot, element);
      const height = heightMeters(feet[kind === 'start' ? 0 : feet.length - 1], false,
        state.exaggeration);
      return {
        dot, element, local: frame.toLocal(at.lon, at.lat, height),
      };
    });
  }

  function placeEnds(viewport) {
    const ratio = map.getPixelRatio();
    for (const { dot, element, local } of ends) {
      point.set(...local).applyMatrix4(view);
      const shown = -point.z > 0;
      point.applyMatrix4(projection);
      const x = ((point.x + 1) / 2) * (viewport.width / ratio);
      const y = ((1 - point.y) / 2) * (viewport.height / ratio);
      for (const node of [dot, element]) node.style.display = shown ? '' : 'none';
      dot.style.transform = `translate(${x}px, ${y}px)`;
      element.style.left = `${x}px`;
      element.style.top = `${y}px`;
      const size = { width: element.offsetWidth, height: element.offsetHeight };
      element.classList.toggle('flip', flipsLeft({ x, y }, size, viewport.width / ratio, 9));
    }
  }

  function updateTrails() {
    const visible = drawnTrails();
    for (const [hex, { points, color }] of visible) {
      if (!trails.has(hex)) {
        trails.set(hex, { key: '', objects: [], ref: 2 + 2 * (tracks % 126) });
        tracks += 1;
      }
      const trail = trails.get(hex);
      const key = [points.length, points[0]?.t, points[points.length - 1]?.t, color,
        state.exaggeration, sources(points)].join();
      if (trail.key === key) continue;
      trail.key = key;
      removeTrail(trail);
      if (points.length > 1) trail.objects = buildTrail(points, color, trail.ref);
    }
    for (const [hex, trail] of trails) {
      if (!visible.has(hex)) {
        removeTrail(trail);
        trails.delete(hex);
      }
    }
  }

  function placeSky(height) {
    const horizon = 1 - (2 * (api.horizon(height) + HORIZON_DROP_PX)) / height;
    skyMaterial.uniforms.horizon.value = horizon;
    ground.groundEnd.value = 1 - (2 * api.horizon(height)) / height - 2 * FOOT_GONE;
    ground.groundFade.value = 2 * (FOOT_CLEAR - FOOT_GONE);
    // In screen units of -1 to 1.
    skyMaterial.uniforms.blend.value = Math.max(0.03,
      Math.min(SKY_BLEND * 2, (1 - horizon) * SKY_BLEND_VISIBLE));
  }

  function removeWall(hex) {
    const wall = walls.get(hex);
    if (!wall) return;
    for (const object of wall.objects) {
      root.remove(object);
      object.geometry.dispose();
      object.material.dispose();
      delete lines[wall.fold];
    }
    walls.delete(hex);
  }

  const wallMesh = (positions, shares, material) => {
    const geometry = new BufferGeometry();
    geometry.setAttribute('position', new Float32BufferAttribute(positions, 3));
    geometry.setAttribute('fade', new Float32BufferAttribute(shares, 1));
    const mesh = addMesh(geometry, material);
    // Before the trails and everything else transparent, which then stay on top.
    mesh.renderOrder = -2;
    return mesh;
  };

  // Walls do not write depth: they hide nothing and cannot flicker where they cross.
  function buildWall(hex, received, color, gap) {
    const { feet, local } = placed(received);
    const runs = trailRuns(received);
    if (feet[0] === null) return { objects: [] };
    const material = wallLook({ color, opacity: WALL_OPACITY });
    const wall = [];
    const posts = [];
    const wallFades = [];
    const postFades = [];
    const objects = [];
    let head;
    let from;
    for (const run of runs) {
      if (run.online) continue;
      let at = run.points.map(local);
      // The last stretch follows the aircraft as it is drawn, so it is a mesh of its own,
      // if the trail ends in an own part.
      if (run === runs.at(-1)) {
        from = at[at.length - 2];
        // The aircraft end of it stays whole: it goes where the aircraft is drawn.
        head = wallMesh(wallQuad(from, at[at.length - 1]), quadFade(from[4], 1), material);
        objects.push(head);
        at = at.slice(0, -1);
      }
      const geometry = curtainGeometry(at, gap);
      for (const value of geometry.wall) wall.push(value);
      for (const value of geometry.posts) posts.push(value);
      for (const value of geometry.wallFade ?? []) wallFades.push(value);
      for (const value of geometry.postFade ?? []) postFades.push(value);
    }
    if (wall.length) objects.push(wallMesh(wall, wallFades, material));
    const fold = `fold-${hex}`;
    if (posts.length) {
      lines[fold] = fadedLine(foldLook({ color, opacity: 0.45 }));
      objects.push(fadedSegments(
        addLines(new LineSegmentsGeometry().setPositions(posts), lines[fold], -1), postFades,
      ));
    }
    return {
      objects, head, from, fold,
    };
  }

  function updateWalls() {
    // Whatever has no wall any more is removed below, which frees its buffers.
    // A past flight is the chosen one, so "selected" shows its wall too.
    const visible = new Map([...drawnTrails()].filter(([hex]) => (
      state.curtain === 'all'
      || (state.curtain === 'selected' && (Boolean(state.flight) || hex === state.selected))
    )));
    const radius = fitRadiusNm(state.farthestNm) || DEFAULT_RADIUS_NM;
    const gap = (radius * NM_TO_M) / FOLDS_PER_RADIUS;
    for (const [hex, { points, color }] of visible) {
      if (points.length < 2) continue;
      const key = [points.length, points[0].t, points[points.length - 1].t, color,
        state.exaggeration, gap, sources(points)].join();
      if (walls.get(hex)?.key !== key) {
        removeWall(hex);
        walls.set(hex, { key, ...buildWall(hex, points, color, gap) });
      }
    }
    for (const hex of walls.keys()) {
      if (!visible.has(hex) || visible.get(hex).points.length < 2) removeWall(hex);
    }
  }

  // Ends a wall below the aircraft where it is drawn, rather than where it is heading.
  function placeWallHead(hex, to) {
    const wall = walls.get(hex);
    if (!wall?.head) return;
    const { position } = wall.head.geometry.attributes;
    position.array.set(wallQuad(wall.from, to));
    position.needsUpdate = true;
  }

  // Where a position of the local frame is on screen, in CSS pixels; undefined behind the eye.
  function onScreen(local, width, height) {
    point.set(...local).applyMatrix4(view);
    if (point.z >= 0) return undefined;
    point.applyMatrix4(projection);
    return { x: ((point.x + 1) / 2) * width, y: ((1 - point.y) / 2) * height };
  }

  // What is left of a plane's movement as seen, or undefined if none of it is in sight.
  function glideOf(motion, now, at, width, height) {
    const seen = (p) => p && p.x >= 0 && p.x <= width && p.y >= 0 && p.y <= height;
    const from = onScreen(motion.from, width, height);
    const to = onScreen(motion.to, width, height);
    if (!at || !from || !to || !(seen(at) || seen(to))) return undefined;
    return {
      total: Math.hypot(to.x - from.x, to.y - from.y),
      left: Math.hypot(to.x - at.x, to.y - at.y),
      ms: motion.start + motion.duration - now,
    };
  }

  // Positions everything for this frame and returns how long until the next one is due.
  function placePlanes(viewport) {
    const now = performance.now();
    const ratio = map.getPixelRatio();
    const focal = projection.elements[5];
    const unitLength = Math.hypot(...view.elements.slice(0, 3));
    const moving = [];
    let beating = false;
    screen = [];
    enlarged = aircraftScale(viewport.width / ratio, viewport.height / ratio)
      * (state.phone ? PHONE_SCALE : 1);
    for (const [hex, plane] of planes) {
      const [x, y, z] = positionAt(plane.motion, now);
      point.set(x, y, z).applyMatrix4(view);
      const depth = -point.z;
      const size = depth > 0
        ? modelScale(AIRCRAFT_PX * enlarged * ratio, depth, focal, viewport.height, unitLength) : 0;
      const emergency = Boolean(plane.item.emergency);
      // A replay draws only what moved, so nothing pulses in it.
      const pulsing = emergency && !reducedMotion && !state.view.replay;
      const beat = pulsing ? (now % 1200) / 1200 : 0;
      const emphasis = emergency ? 1.35 : 1;
      placeWallHead(hex, [x, y, z]);
      plane.body.position.set(x, y, z);
      plane.body.scale.setScalar(size * emphasis);
      plane.pulse.visible = emergency;
      plane.pulse.position.set(x, y, z);
      plane.pulse.scale.setScalar(size * (1 + beat));
      plane.pulse.material.opacity = 1 - beat * 0.8;
      plane.mark.position.set(x, y, 0);
      plane.mark.scale.setScalar(size);
      plane.stem.position.set(x, y, 0);
      plane.stem.scale.set(1, 1, Math.max(z, 0.01));
      const [width, height] = [viewport.width / ratio, viewport.height / ratio];
      plane.screen = onScreen([x, y, z], width, height);
      if (plane.screen) screen.push({ hex, ...plane.screen });
      if (isMoving(plane.motion, now)) {
        const left = glideOf(plane.motion, now, plane.screen, width, height);
        if (left) moving.push(left);
      }
      // The pulse of an emergency is drawn at the fastest pace of the gliding.
      beating ||= pulsing && Boolean(plane.screen)
        && plane.screen.x >= 0 && plane.screen.x <= width
        && plane.screen.y >= 0 && plane.screen.y <= height;
    }
    placeOnline(viewport, ratio, focal, unitLength);
    return beating ? GLIDE_MIN_MS : glideDelay(moving);
  }

  // Every frame, also one of a gesture or of new data, sets the next one anew.
  function pause() {
    clearTimeout(glide);
  }

  // An emergency aircraft keeps only its red ring.
  const ringed = (hex, plane) => hex === state.selected && !plane.item.emergency;

  function placeRing() {
    const plane = planes.get(state.selected);
    const other = plane ? undefined : online.screen.find(({ hex }) => hex === state.selected);
    const at = plane ? plane.screen : other;
    const shown = Boolean(at) && (other ? !other.item.emergency : ringed(state.selected, plane));
    ring.style.visibility = shown ? 'visible' : 'hidden';
    if (!shown) return;
    const radius = RING_SHARE * AIRCRAFT_PX * enlarged;
    ring.style.width = `${2 * radius}px`;
    ring.style.height = `${2 * radius}px`;
    ring.style.color = colorOf(state.view.colors, plane ? plane.item : other.item);
    ring.style.transform = `translate(${at.x - radius}px, ${at.y - radius}px)`;
  }

  function placeLabels(width) {
    const boxes = [];
    const others = [];
    placeGaps(boxes, width);
    for (const [hex, plane] of planes) {
      if (!plane.screen) continue;
      // Measured once per text; a hidden element would measure as zero.
      if (!plane.size.width) {
        plane.size = { width: plane.element.offsetWidth, height: plane.element.offsetHeight };
      }
      const clear = AIRCRAFT_PX * enlarged * (ringed(hex, plane) ? RING_SHARE + 0.1 : 1);
      const home = placeLabel(plane.screen, plane.size, width, clear);
      if (hex === state.selected || plane.item.emergency) boxes.push({ hex, ...home, forced: true });
      else {
        others.push({
          hex, anchor: plane.screen, size: plane.size, clear, home,
        });
      }
    }
    const forced = onlineForced(width, boxes);
    const shown = thinLabels(boxes);
    fitOwn(width, boxes, others, shown);
    // In the order of the elements, so a later one is on top.
    const order = [...planes.keys()];
    boxes.sort((a, b) => order.indexOf(a.hex) - order.indexOf(b.hex));
    labelBoxes = boxes.filter((box) => shown.has(box.hex)
      && (planes.has(box.hex) || forced.has(box.hex)));
    for (const [key, link] of links) {
      if (link.shown && !shown.has(key)) link.element.style.visibility = 'hidden';
    }
    const places = new Map(boxes.map((box) => [box.hex, box]));
    for (const [hex, plane] of planes) {
      plane.element.style.visibility = shown.has(hex) ? 'visible' : 'hidden';
      const box = places.get(hex);
      if (box) plane.element.style.transform = `translate(${box.x}px, ${box.y}px)`;
    }
    // Gap labels and own labels that are shown.
    onlineFitted(width, boxes.filter((box) => shown.has(box.hex)), forced);
  }

  function dispose() {
    pause();
    ring.remove();
    removeEnds();
    for (const link of links.values()) removeLink(link);
    links.clear();
    skyMesh.geometry.dispose();
    skyMaterial.dispose();
    for (const plane of planes.values()) removePlane(plane);
    planes.clear();
    removeOnlineMeshes();
    removeOnlinePaths();
    onlineWall.dispose();
    for (const { element } of online.tags.values()) element.remove();
    online.tags.clear();
    for (const hex of walls.keys()) removeWall(hex);
    for (const trail of trails.values()) removeTrail(trail);
    trails.clear();
    if (!renderer) return;
    Object.values(shared).forEach((resource) => resource.dispose());
    Object.values(lines).forEach((material) => material.dispose());
    renderer.dispose();
    renderer = undefined;
  }

  const api = {
    id: 'aircraft',
    type: 'custom',
    renderingMode: '3d',

    onAdd(owner, gl) {
      map = owner;
      renderer = new WebGLRenderer({ canvas: map.getCanvas(), context: gl });
      renderer.autoClear = false;
      dirty = true;
    },

    onRemove: dispose,

    // Where the sky ends on screen, in CSS pixels from the top.
    horizon: (height) => {
      const { top = 0, bottom = 0 } = map.getPadding();
      return horizonY((top + height - bottom) / 2, height, map.getVerticalFieldOfView(),
        map.getPitch());
    },

    render(gl, args) {
      if (!renderer) return;
      if (dirty) {
        dirty = false;
        updatePlanes(false);
        updateOnline();
        updateOnlinePaths();
        updateLinks();
        updateTrails();
        updateWalls();
        updateEnds();
      }
      const viewport = { width: gl.drawingBufferWidth, height: gl.drawingBufferHeight };
      // view = inverse(P) * (mercator to clip) * (local to mercator), so that three.js, and
      // its wide lines in particular, sees a true perspective projection.
      projection.fromArray(args.projectionMatrix);
      view.fromArray(args.defaultProjectionData.mainMatrix).multiply(frameMatrix)
        .premultiply(camera.projectionMatrixInverse.copy(projection).invert());
      camera.projectionMatrix.copy(projection);
      root.matrix.copy(view);
      root.matrixWorldNeedsUpdate = true;

      const ratio = map.getPixelRatio();
      for (const [name, material] of Object.entries(lines)) material.linewidth = (WIDTHS[name] ?? WIDTHS.fold) * ratio;
      const due = placePlanes(viewport);
      placeLinkLines();

      renderer.resetState();
      // MapLibre leaves its own marks there, which could hide parts of the tracks.
      gl.stencilMask(0xff);
      gl.clearStencil(0);
      gl.clear(gl.STENCIL_BUFFER_BIT);
      renderer.setViewport(0, 0, viewport.width, viewport.height);
      placeSky(viewport.height / ratio);
      renderer.render(skyScene, camera);
      renderer.render(scene, camera);
      placeRing();
      placeNearRings();
      placeLabels(viewport.width / ratio);
      placeEnds(viewport);
      pause();
      if (due !== undefined && !document.hidden) glide = setTimeout(() => map.triggerRepaint(), due);
    },

    // New data is applied at the next frame, when the layer is certainly ready.
    update(next) {
      const rescaled = next.exaggeration !== state.exaggeration;
      const moved = rescaled || next.online !== state.online || next.flight !== state.flight
        || next.view.colors !== state.view.colors;
      state = next;
      if (renderer) {
        updatePlanes(rescaled);
        if (moved) updateOnline();
        updateOnlinePaths();
        updateLinks();
        updateTrails();
        updateWalls();
        updateEnds();
        map.triggerRepaint();
      } else {
        dirty = true;
      }
    },

    // A label wins over an aircraft behind it, and an own aircraft over an online one.
    pick: (at) => pickLabel(labelBoxes, at, LABEL_MARGIN_PX)
      ?? pickLabel(online.boxes, at, 0)
      ?? pickNearest(screen, at, PICK_RADIUS_PX * enlarged)
      ?? pickLabel(online.boxes, at, LABEL_MARGIN_PX)
      ?? pickNearest(online.screen, at, PICK_RADIUS_PX * enlarged),
    hover(hex) {
      const next = online.items.some(({ item }) => item.hex === hex) ? hex : undefined;
      if (next === online.hovered) return;
      online.hovered = next;
      map?.triggerRepaint();
    },
    pause,
    dispose,
  };
  return api;
}
