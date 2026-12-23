// Bottom sheet geometry.
export const STOPS = ['peek', 'half', 'full'];
const PEEK_PX = 156;
const FLICK_PX_PER_MS = 0.5;

export function stopHeights(available, safeBottom = 0) {
  const full = Math.max(0, available - 8);
  // Low on a phone on its side, so that half stays a distinct stop.
  const peek = Math.min(full, PEEK_PX + safeBottom, Math.max(100, Math.round(available * 0.36)));
  return { peek, half: Math.min(full, Math.max(peek, Math.round(available * 0.52))), full };
}

export const nextStop = (stop) => STOPS[(STOPS.indexOf(stop) + 1) % STOPS.length];

// velocity is in px/ms, positive when the sheet grows.
export function settleStop(height, velocity, heights) {
  if (velocity > FLICK_PX_PER_MS) return STOPS.find((s) => heights[s] > height) || 'full';
  if (velocity < -FLICK_PX_PER_MS) {
    return [...STOPS].reverse().find((s) => heights[s] < height) || 'peek';
  }
  return STOPS.reduce((best, s) => (
    Math.abs(heights[s] - height) < Math.abs(heights[best] - height) ? s : best
  ));
}
