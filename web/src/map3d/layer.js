// The three.js custom layer: aircraft, their vertical lines and trails.
import {
  Camera, CircleGeometry, Color, DoubleSide, Group, Matrix4, Mesh, MeshBasicMaterial,
  RingGeometry, Scene, Vector3, WebGLRenderer,
} from 'three';
import { LineMaterial } from 'three/addons/lines/LineMaterial.js';
import { LineSegments2 } from 'three/addons/lines/LineSegments2.js';
import { LineSegmentsGeometry } from 'three/addons/lines/LineSegmentsGeometry.js';

import { EMERGENCY_COLOR, aircraftColor, altitudeColor } from '../altitude.js';
import { formatAltitude, hasPosition, label, visibleTrails } from '../lib.js';
import {
  climbPitch, fillAltitudes, heightMeters, isMoving, modelScale, nextMotion, pickNearest,
  positionAt, thinLabels,
} from './math.js';
import { aircraftGeometry, outlineGeometry } from './model.js';

// Half the length of an aircraft in CSS pixels.
const AIRCRAFT_PX = 17;
const PICK_RADIUS_PX = 30;
// Line widths in CSS pixels.
const WIDTHS = {
  trail: 3.5, selected: 6, casing: 10, stem: 1.5, outline: 1.5,
};

export function createAircraftLayer({ frame, labels, reducedMotion }) {
  const scene = new Scene();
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
    stem: new LineSegmentsGeometry().setPositions([0, 0, 0, 0, 0, 1]),
    mark: new CircleGeometry(0.28, 20),
    pulse: new RingGeometry(1.25, 1.5, 32),
    markMaterial: new MeshBasicMaterial({
      color: '#1c1a33', opacity: 0.45, transparent: true, side: DoubleSide, depthWrite: false,
    }),
  };
  const lineMaterial = (options) => new LineMaterial({ transparent: true, ...options });
  const lines = {
    trail: lineMaterial({ vertexColors: true, opacity: 0.8 }),
    selected: lineMaterial({ vertexColors: true }),
    casing: lineMaterial({ color: '#ffffff', depthWrite: false }),
    stem: lineMaterial({ color: '#6b6890', opacity: 0.75 }),
    outline: lineMaterial({ color: '#ffffff' }),
  };

  const planes = new Map();
  const trails = new Map();
  let renderer;
  let map;
  let state = { view: { aircraft: [], trails: new Map() }, selected: undefined, exaggeration: 3 };
  let screen = [];
  let dirty = false;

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
    element.className = 'label3d';
    labels.append(element);
    const body = addMesh(shared.body, material);
    body.rotation.order = 'ZXY';
    const outline = new LineSegments2(shared.outline, lines.outline);
    outline.frustumCulled = false;
    body.add(outline);
    const pulse = addMesh(shared.pulse, new MeshBasicMaterial({
      color: EMERGENCY_COLOR, transparent: true, side: DoubleSide, depthWrite: false,
    }));
    return {
      body,
      material,
      pulse,
      element,
      stem: addLines(shared.stem, lines.stem),
      mark: addMesh(shared.mark, shared.markMaterial),
      motion: undefined,
      size: { width: 0, height: 0 },
    };
  }

  function removePlane(plane) {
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
        jump || reducedMotion);
      plane.material.color.set(aircraftColor(item));
      plane.body.rotation.set(climbPitch(item.vert_rate, item.speed, state.exaggeration), 0,
        (-(item.track ?? 0) * Math.PI) / 180);
      const text = `${label(item)} · ${formatAltitude(item)}`;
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

  function buildTrail(points, selected, emergency) {
    const feet = fillAltitudes(points);
    const at = points.map((p, i) => frame.toLocal(p.lon, p.lat,
      heightMeters(feet[i], false, state.exaggeration)));
    const positions = [];
    const colors = [];
    const color = new Color();
    for (let i = 1; i < points.length; i += 1) {
      positions.push(...at[i - 1], ...at[i]);
      color.set(emergency ? EMERGENCY_COLOR : altitudeColor(feet[i]));
      colors.push(color.r, color.g, color.b, color.r, color.g, color.b);
    }
    const geometry = () => new LineSegmentsGeometry().setPositions(positions);
    const main = addLines(geometry().setColors(colors), selected ? lines.selected : lines.trail,
      selected ? 2 : 0);
    return selected ? [addLines(geometry(), lines.casing, 1), main] : [main];
  }

  function updateTrails() {
    const visible = visibleTrails(state.view.trails, state.view.aircraft);
    for (const [hex, points] of visible) {
      if (!trails.has(hex)) trails.set(hex, { key: '', objects: [] });
      const trail = trails.get(hex);
      const selected = hex === state.selected;
      const emergency = Boolean(planes.get(hex)?.item.emergency);
      const key = [points.length, points[0]?.t, points[points.length - 1]?.t, selected, emergency,
        state.exaggeration].join();
      if (trail.key === key) continue;
      trail.key = key;
      removeTrail(trail);
      if (points.length > 1) trail.objects = buildTrail(points, selected, emergency);
    }
    for (const [hex, trail] of trails) {
      if (!visible.has(hex)) {
        removeTrail(trail);
        trails.delete(hex);
      }
    }
  }

  // Positions everything for this frame and returns whether another one is needed.
  function placePlanes(viewport) {
    const now = performance.now();
    const ratio = map.getPixelRatio();
    const focal = projection.elements[5];
    const unitLength = Math.hypot(...view.elements.slice(0, 3));
    let animating = false;
    screen = [];
    for (const [hex, plane] of planes) {
      const [x, y, z] = positionAt(plane.motion, now);
      animating ||= isMoving(plane.motion, now);
      point.set(x, y, z).applyMatrix4(view);
      const depth = -point.z;
      const size = depth > 0
        ? modelScale(AIRCRAFT_PX * ratio, depth, focal, viewport.height, unitLength) : 0;
      const emergency = Boolean(plane.item.emergency);
      const beat = emergency && !reducedMotion ? (now % 1200) / 1200 : 0;
      animating ||= emergency && !reducedMotion;
      const emphasis = hex === state.selected || emergency ? 1.35 : 1;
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
      point.applyMatrix4(projection);
      plane.screen = depth > 0 ? {
        x: ((point.x + 1) / 2) * (viewport.width / ratio),
        y: ((1 - point.y) / 2) * (viewport.height / ratio),
      } : undefined;
      if (plane.screen) screen.push({ hex, ...plane.screen });
    }
    return animating;
  }

  function placeLabels(width) {
    const boxes = [];
    for (const [hex, plane] of planes) {
      if (!plane.screen) continue;
      // Measured once per text; a hidden element would measure as zero.
      if (!plane.size.width) {
        plane.size = { width: plane.element.offsetWidth, height: plane.element.offsetHeight };
      }
      // To the left of the aircraft where the right side has no room.
      const right = plane.screen.x + AIRCRAFT_PX;
      const x = right + plane.size.width <= width - 4
        ? right : Math.max(4, plane.screen.x - AIRCRAFT_PX - plane.size.width);
      boxes.push({
        hex,
        x,
        y: plane.screen.y - plane.size.height,
        ...plane.size,
        forced: hex === state.selected || Boolean(plane.item.emergency),
      });
    }
    const shown = thinLabels(boxes);
    const places = new Map(boxes.map((box) => [box.hex, box]));
    for (const [hex, plane] of planes) {
      plane.element.style.visibility = shown.has(hex) ? 'visible' : 'hidden';
      const box = places.get(hex);
      if (box) plane.element.style.transform = `translate(${box.x}px, ${box.y}px)`;
    }
  }

  function dispose() {
    for (const plane of planes.values()) removePlane(plane);
    planes.clear();
    for (const trail of trails.values()) removeTrail(trail);
    trails.clear();
    if (!renderer) return;
    Object.values(shared).forEach((resource) => resource.dispose());
    Object.values(lines).forEach((material) => material.dispose());
    renderer.dispose();
    renderer = undefined;
  }

  return {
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

    render(gl, args) {
      if (!renderer) return;
      if (dirty) {
        dirty = false;
        updatePlanes(false);
        updateTrails();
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
      for (const [name, material] of Object.entries(lines)) material.linewidth = WIDTHS[name] * ratio;
      const animating = placePlanes(viewport);

      renderer.resetState();
      renderer.setViewport(0, 0, viewport.width, viewport.height);
      renderer.render(scene, camera);
      placeLabels(viewport.width / ratio);
      if (animating && !document.hidden) map.triggerRepaint();
    },

    // New data is applied at the next frame, when the layer is certainly ready.
    update(next) {
      const rescaled = next.exaggeration !== state.exaggeration;
      state = next;
      if (renderer) {
        updatePlanes(rescaled);
        updateTrails();
        map.triggerRepaint();
      } else {
        dirty = true;
      }
    },

    pick: (at) => pickNearest(screen, at, PICK_RADIUS_PX),
    dispose,
  };
}
