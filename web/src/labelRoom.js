// What the labels of online aircraft need from the page.

const CONTROLS = '.map-controls .button-row, .map-controls .mode-stack, '
  + '.map-controls .slider-stack, .phone-buttons, .recenter, .near-notice, .view-menu, '
  + '.leaflet-control';

// Where the controls lie over the map in root, in its own coordinates. Reads layout.
// The 3D map names its own, so that nothing of it is in the first bundle.
export function controlRects(root, more = '') {
  const origin = root.getBoundingClientRect();
  return [...document.querySelectorAll(more ? `${CONTROLS}, ${more}` : CONTROLS)].flatMap((element) => {
    const box = element.getBoundingClientRect();
    return box.width && box.height ? [{
      x: box.left - origin.left, y: box.top - origin.top, width: box.width, height: box.height,
    }] : [];
  });
}

// The size of an online aircraft's label from its words. One hidden label is measured once;
// after that the text alone is, so that no label needs the page laid out.
export function labelSizer() {
  let measure;
  const sizes = new Map();
  return (words) => {
    if (!measure) {
      const probe = document.createElement('span');
      probe.className = 'plane-label online';
      probe.textContent = words;
      document.body.append(probe);
      const style = getComputedStyle(probe);
      const context = document.createElement('canvas').getContext('2d');
      context.font = `${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
      const extra = probe.offsetWidth - context.measureText(words).width;
      const height = probe.offsetHeight;
      probe.remove();
      measure = (text) => ({ width: Math.ceil(context.measureText(text).width + extra), height });
    }
    if (!sizes.has(words)) {
      if (sizes.size > 2000) sizes.clear();
      sizes.set(words, measure(words));
    }
    return sizes.get(words);
  };
}
