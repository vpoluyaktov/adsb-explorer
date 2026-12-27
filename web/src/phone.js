// The two buttons of the phone layout: which rows each view gets and what is open. No DOM.

export const VIEWS = [['2d', '2D'], ['3d', '3D'], ['radar', 'Radar'], ['raw', 'Raw']];

export const SETTINGS_ROWS = {
  '2d': ['replay', 'street', 'proximity'],
  '3d': ['replay', 'street', 'curtain', 'height', 'proximity'],
  radar: ['replay', 'range', 'layers', 'filter', 'line', 'proximity', 'legend'],
  // Its filters are part of its page.
  raw: [],
};

export const CLOSED = Object.freeze({ open: '', page: '' });

// What is open after an action. open is '', 'view' or 'settings'; page is a longer group
// inside the settings panel.
export function nextMenu(menu, { type, name, stop }) {
  switch (type) {
    case 'toggle':
      return menu.open === name ? CLOSED : { open: name, page: '' };
    case 'page':
      return menu.open === 'settings' ? { open: 'settings', page: name } : menu;
    case 'sheet':
      return stop === 'peek' ? menu : CLOSED;
    default:
      // A tap outside, Escape or another view.
      return CLOSED;
  }
}
