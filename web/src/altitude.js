// Altitude colour bands. Red is reserved for emergencies.
export const BANDS = [
  { below: 2000, color: '#f07c12', label: '0' },
  { below: 5000, color: '#d6a400', label: '2k' },
  { below: 10000, color: '#53a81f', label: '5k' },
  { below: 20000, color: '#0ea58a', label: '10k' },
  { below: 30000, color: '#148fd6', label: '20k' },
  { below: 40000, color: '#4c5fe8', label: '30k' },
  { below: Infinity, color: '#a43fd8', label: '40k' },
];
export const GROUND_COLOR = '#8d7460';
export const UNKNOWN_COLOR = '#6b7688';
export const EMERGENCY_COLOR = '#e5132d';

// feet is 0 on the ground in trail points.
export function altitudeColor(feet, onGround = false) {
  if (onGround || feet === 0) return GROUND_COLOR;
  if (feet === undefined || feet === null) return UNKNOWN_COLOR;
  return BANDS.find((band) => feet < band.below).color;
}

export const aircraftColor = (item) => (
  item.emergency ? EMERGENCY_COLOR : altitudeColor(item.altitude, item.on_ground)
);

// Splits a trail into runs of one colour; adjacent runs share their end point.
export function trailSegments(points) {
  const segments = [];
  for (let i = 1; i < points.length; i += 1) {
    const color = altitudeColor(points[i].alt);
    const end = [points[i].lat, points[i].lon];
    const last = segments[segments.length - 1];
    if (last && last.color === color) last.latlngs.push(end);
    else segments.push({ color, latlngs: [[points[i - 1].lat, points[i - 1].lon], end] });
  }
  return segments;
}
