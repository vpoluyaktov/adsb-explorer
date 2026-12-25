// The low-poly aircraft: nose towards +y, wings along x, two units long.
import { BufferGeometry, Float32BufferAttribute } from 'three';
import { LineSegmentsGeometry } from 'three/addons/lines/LineSegmentsGeometry.js';

const NOSE = [0, 1, 0];
const TAIL = [0, -1, 0];
const LEFT = [-0.18, 0.15, 0];
const RIGHT = [0.18, 0.15, 0];
const TOP = [0, 0.15, 0.24];
const BELLY = [0, 0.15, -0.18];

// A wing or tail plane with some thickness, so that it still shows from the side: the root
// runs from front to back, raised and lowered by half, and the tip is flat.
const plate = (shade, front, back, tipFront, tipBack, half) => [
  ...[[half, shade], [-half, shade * 0.6]].flatMap(([z, s]) => {
    const [a, b] = [[front[0], front[1], z], [back[0], back[1], z]];
    return [[s, a, tipFront, tipBack], [s, a, tipBack, b]];
  }),
  [shade * 0.75, [front[0], front[1], half], [front[0], front[1], -half], tipFront],
  [shade * 0.75, [back[0], back[1], half], [back[0], back[1], -half], tipBack],
];

// [shade, a, b, c]: the shade stands in for lighting.
const FACES = [
  [1, NOSE, LEFT, TOP], [0.8, NOSE, TOP, RIGHT], [0.9, TOP, LEFT, TAIL], [0.7, TOP, TAIL, RIGHT],
  [0.45, NOSE, BELLY, LEFT], [0.45, NOSE, RIGHT, BELLY],
  [0.45, LEFT, BELLY, TAIL], [0.45, BELLY, RIGHT, TAIL],
  ...plate(1, [0, 0.34], [0, -0.08], [1, -0.18, 0], [1, -0.34, 0], 0.08),
  ...plate(0.9, [0, 0.34], [0, -0.08], [-1, -0.18, 0], [-1, -0.34, 0], 0.08),
  ...plate(0.85, [0, -0.6], [0, -0.88], [0.45, -0.94, 0], [0.45, -1, 0], 0.05),
  ...plate(0.8, [0, -0.6], [0, -0.88], [-0.45, -0.94, 0], [-0.45, -1, 0], 0.05),
  // The fin, a wedge.
  [0.65, [0.06, -0.52, 0], [0.04, -1, 0], [0, -1.04, 0.6]],
  [0.55, [-0.06, -0.52, 0], [-0.04, -1, 0], [0, -1.04, 0.6]],
  [0.75, [0.06, -0.52, 0], [-0.06, -0.52, 0], [0, -1.04, 0.6]],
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

// The outline as a flat band reaching half to each side, for the instanced meshes, which
// cannot carry wide lines. Drawn under a body, its outer half shows as an even rim. A body
// scaled up in its place shows as a second aircraft beside it.
export function rimGeometry(half) {
  const corners = OUTLINE.flatMap((a, i) => {
    const b = OUTLINE[(i + 1) % OUTLINE.length];
    const length = Math.hypot(b[0] - a[0], b[1] - a[1]);
    // Along and across the edge; reaching past its ends closes the corners.
    const [u, v] = [((b[0] - a[0]) / length) * half, ((b[1] - a[1]) / length) * half];
    const at = (p, along, across) => [p[0] + u * along - v * across, p[1] + v * along + u * across, 0];
    const [p, q, r, s] = [at(a, -1, 1), at(a, -1, -1), at(b, 1, -1), at(b, 1, 1)];
    return [p, q, r, p, r, s];
  });
  const geometry = new BufferGeometry();
  geometry.setAttribute('position', new Float32BufferAttribute(corners.flat(), 3));
  return geometry;
}
