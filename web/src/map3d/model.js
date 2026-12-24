// The low-poly aircraft: nose towards +y, wings along x, two units long.
import { BufferGeometry, Float32BufferAttribute } from 'three';
import { LineSegmentsGeometry } from 'three/addons/lines/LineSegmentsGeometry.js';

const NOSE = [0, 1, 0];
const TAIL = [0, -1, 0];
const LEFT = [-0.14, 0.15, 0];
const RIGHT = [0.14, 0.15, 0];
const TOP = [0, 0.15, 0.17];
const BELLY = [0, 0.15, -0.12];

// [shade, a, b, c]: the shade stands in for lighting.
const FACES = [
  [1, NOSE, LEFT, TOP], [0.8, NOSE, TOP, RIGHT], [0.9, TOP, LEFT, TAIL], [0.7, TOP, TAIL, RIGHT],
  [0.45, NOSE, BELLY, LEFT], [0.45, NOSE, RIGHT, BELLY],
  [0.45, LEFT, BELLY, TAIL], [0.45, BELLY, RIGHT, TAIL],
  [1, [0, 0.34, 0], [1, -0.18, 0], [1, -0.34, 0]], [1, [0, 0.34, 0], [1, -0.34, 0], [0, -0.08, 0]],
  [0.9, [0, 0.34, 0], [-1, -0.34, 0], [-1, -0.18, 0]], [0.9, [0, 0.34, 0], [0, -0.08, 0], [-1, -0.34, 0]],
  [0.85, [0, -0.6, 0], [0.45, -1, 0], [0, -0.88, 0]], [0.8, [0, -0.6, 0], [0, -0.88, 0], [-0.45, -1, 0]],
  [0.6, [0, -0.55, 0], [0, -1, 0], [0, -1.02, 0.5]],
];

const OUTLINE = [
  NOSE, RIGHT, [1, -0.18, 0], [1, -0.34, 0], [0.09, -0.12, 0], [0.06, -0.66, 0], [0.45, -1, 0],
  [0, -0.88, 0], [-0.45, -1, 0], [-0.06, -0.66, 0], [-0.09, -0.12, 0], [-1, -0.34, 0],
  [-1, -0.18, 0], LEFT,
];

export function aircraftGeometry() {
  const geometry = new BufferGeometry();
  geometry.setAttribute('position', new Float32BufferAttribute(
    FACES.flatMap(([, ...corners]) => corners.flat()), 3,
  ));
  geometry.setAttribute('color', new Float32BufferAttribute(
    FACES.flatMap(([shade]) => Array(9).fill(shade)), 3,
  ));
  return geometry;
}

export function outlineGeometry() {
  const segments = OUTLINE.flatMap((point, i) => [...point, ...OUTLINE[(i + 1) % OUTLINE.length]]);
  return new LineSegmentsGeometry().setPositions(segments);
}
