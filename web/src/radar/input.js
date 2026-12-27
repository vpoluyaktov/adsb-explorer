// Zooming and moving the scope by wheel, trackpad and keyboard. No DOM access.

// The step of the + and - keys and of the range buttons in Settings.
export const STEP = 1.5;
export const DOUBLE_FACTOR = STEP;
// How far an arrow key moves the map, and which way it is dragged.
export const PAN_PX = 80;
export const PAN_KEYS = {
  ArrowLeft: [1, 0], ArrowRight: [-1, 0], ArrowUp: [0, 1], ArrowDown: [0, -1],
};

export const keyFactor = (key) => ({
  '+': STEP, '=': STEP, '-': 1 / STEP, _: 1 / STEP,
}[key]);

// Pixels for one step of a wheel that counts in lines or in pages.
const WHEEL_UNIT_PX = [1, 16, 800];

export function wheelFactor({ deltaY, deltaMode = 0, ctrlKey = false }) {
  // A pinch on a trackpad arrives as a wheel with Ctrl, in much smaller steps.
  const rate = ctrlKey ? 0.01 : 0.0015;
  return Math.exp(-deltaY * WHEEL_UNIT_PX[deltaMode] * rate);
}
