// The low-poly airliner, shaped like the 2D icon: nose towards +y, wings along x, two units
// long.
import {
  BufferGeometry, Float32BufferAttribute, IcosahedronGeometry, RingGeometry,
} from 'three';
import { LineSegmentsGeometry } from 'three/addons/lines/LineSegmentsGeometry.js';

const NOSE = [0, 1, 0];
const TAIL = [0, -1, 0];
// The radius of the fuselage, which is six-sided from the first ring to the second.
const R = 0.15;
const ring = (y) => Array.from({ length: 6 }, (_, i) => {
  const angle = (i * Math.PI) / 3;
  return [R * Math.sin(angle), y, R * Math.cos(angle)];
});
// From the top round to the right and down.
const SHADES = [0.95, 0.7, 0.45, 0.45, 0.75, 1];
const [FORE, AFT] = [ring(0.7), ring(-0.48)];
const fuselage = SHADES.flatMap((shade, i) => {
  const j = (i + 1) % 6;
  return [
    [shade, NOSE, FORE[i], FORE[j]],
    [shade, FORE[i], AFT[i], AFT[j]],
    [shade, FORE[i], AFT[j], FORE[j]],
    [shade, AFT[i], TAIL, AFT[j]],
  ];
});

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

// An engine under a wing, reaching ahead of it: three sides and the intake.
const engine = (x) => {
  const end = (y) => [[x, y, 0], [x + 0.09, y, -0.13], [x - 0.09, y, -0.13]];
  const [front, back] = [end(0.33), end(0.02)];
  return [
    [0.35, ...front],
    ...[0.7, 0.45, 0.7].flatMap((shade, i) => {
      const j = (i + 1) % 3;
      return [[shade, front[i], back[i], back[j]], [shade, front[i], back[j], front[j]]];
    }),
  ];
};

// [shade, a, b, c]: the shade stands in for lighting.
const FACES = [
  ...fuselage,
  ...plate(1, [0, 0.37], [0, -0.18], [0.96, -0.24, 0], [0.93, -0.37, 0], 0.07),
  ...plate(0.9, [0, 0.37], [0, -0.18], [-0.96, -0.24, 0], [-0.93, -0.37, 0], 0.07),
  ...engine(0.41),
  ...engine(-0.41),
  ...plate(0.85, [0, -0.62], [0, -0.88], [0.43, -0.88, 0], [0.4, -0.96, 0], 0.04),
  ...plate(0.8, [0, -0.62], [0, -0.88], [-0.43, -0.88, 0], [-0.4, -0.96, 0], 0.04),
  // The fin, a wedge.
  [0.65, [0.05, -0.55, 0.1], [0.03, -0.95, 0.05], [0, -1.02, 0.55]],
  [0.55, [-0.05, -0.55, 0.1], [-0.03, -0.95, 0.05], [0, -1.02, 0.55]],
  [0.75, [0.05, -0.55, 0.1], [-0.05, -0.55, 0.1], [0, -1.02, 0.55]],
];

// The right half from the nose back; the left one mirrors it.
const HALF = [
  [0.09, 0.93], [0.15, 0.72], [0.15, 0.27], [0.32, 0.16], [0.32, 0.27], [0.36, 0.33],
  [0.46, 0.33], [0.5, 0.27], [0.5, 0.05], [0.95, -0.23], [0.92, -0.37], [0.4, -0.2],
  [0.15, -0.18], [0.15, -0.48], [0.11, -0.69], [0.43, -0.88], [0.4, -0.95], [0.08, -0.88],
].map(([x, y]) => [x, y, 0]);
const OUTLINE = [NOSE, ...HALF, TAIL, ...HALF.map(([x, y]) => [-x, y, 0]).reverse()];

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

// For an aircraft whose direction is unknown: a low ball, which points nowhere.
const DOT = 0.42;

export function dotGeometry() {
  const geometry = new IcosahedronGeometry(DOT, 0);
  const corners = geometry.attributes.position.count;
  // One shade a face, standing in for lighting as on the airliner.
  geometry.setAttribute('color', new Float32BufferAttribute(Array.from(
    { length: corners }, (_, i) => Array(3).fill([1, 0.85, 0.7, 0.55, 0.45][Math.floor(i / 3) % 5]),
  ).flat(), 3));
  return geometry;
}

const circle = (radius, i) => [radius * Math.cos((i * Math.PI) / 8),
  radius * Math.sin((i * Math.PI) / 8), 0];

export function dotOutlineGeometry() {
  return new LineSegmentsGeometry().setPositions(Array.from(
    { length: 16 }, (_, i) => [...circle(DOT, i), ...circle(DOT, i + 1)],
  ).flat());
}

export const dotRimGeometry = (half) => new RingGeometry(DOT * 0.9, DOT + half, 16);
