// Whether the keyboard or a pointer was used last, which decides if focus rings show. The
// browser's own :focus-visible also matches focus moved by a script after a click, so menus
// and maps would be ringed for a mouse user, above all in Safari.

const MODIFIERS = new Set(['Shift', 'Control', 'Alt', 'AltGraph', 'Meta', 'CapsLock']);

// What an event makes of it. Shortcuts of the system or browser, such as taking a screen
// picture or zooming the page, are not using the page by keyboard.
export function modalityAfter(event, before) {
  if (event.type === 'pointerdown') return 'pointer';
  if (event.metaKey || event.ctrlKey || event.altKey || MODIFIERS.has(event.key)) return before;
  return 'keyboard';
}

// Keeps it on the root element, for style.css. Listens first, so that it is set before
// anything moves the focus.
export function watchModality(target, root) {
  const note = (event) => {
    const next = modalityAfter(event, root.dataset.input);
    if (next) root.dataset.input = next;
  };
  for (const type of ['keydown', 'pointerdown']) target.addEventListener(type, note, true);
}
