// The messages the browser keeps, newest first, and what is shown of them. No DOM access.

export const MAX_MESSAGES = 1000;

export const emptyBuffer = () => ({
  messages: [],
  // While the list is held: what it showed when it was held.
  held: undefined,
});

// batch is oldest first. A reconnect sends recent messages again, which are left out; a
// restarted server counts from the start again, at a later time.
export function addMessages(buffer, batch) {
  const last = buffer.messages[0];
  const added = batch.filter((m) => !last || m.n > last.n || m.t > last.t).reverse();
  if (!added.length) return buffer;
  return { ...buffer, messages: added.concat(buffer.messages).slice(0, MAX_MESSAGES) };
}

export function hold(buffer, held) {
  if (held === Boolean(buffer.held)) return buffer;
  return { ...buffer, held: held ? buffer.messages : undefined };
}

// kind is one kind or ''; hex narrows to one aircraft when given.
export const matches = (message, { kind, hex }) => (
  (!kind || message.kind === kind) && (!hex || message.icao === hex)
);

export function shownMessages(buffer, filter) {
  const list = buffer.held ?? buffer.messages;
  return filter.kind || filter.hex ? list.filter((m) => matches(m, filter)) : list;
}

// How many matching messages arrived since the list was held.
export function newCount(buffer, filter) {
  if (!buffer.held) return 0;
  const newest = buffer.held[0];
  let count = 0;
  for (const message of buffer.messages) {
    if (message === newest) break;
    if (matches(message, filter)) count += 1;
  }
  return count;
}

// How many matching messages now stand above the one that was newest; 0 if none was shown.
export function addedAbove(messages, previous, filter) {
  const top = previous.find((m) => matches(m, filter));
  if (!top) return 0;
  let count = 0;
  for (const message of messages) {
    if (message === top) break;
    if (matches(message, filter)) count += 1;
  }
  return count;
}

// The rows to draw of a list of count rows of one height, with some spare on both sides.
export function visibleRange(count, rowHeight, scrollTop, height, spare = 4) {
  const first = Math.max(0, Math.min(count, Math.floor(scrollTop / rowHeight) - spare));
  const last = Math.min(count, Math.ceil((scrollTop + height) / rowHeight) + spare);
  return { first, last: Math.max(first, last) };
}

// A restarted server counts from the start again, so that the time comes first.
const isNewer = (a, b) => a.t > b.t || (a.t === b.t && a.n > b.n);

// The next older and next newer of the kept messages of current's sender, within kind.
// current itself may have been dropped from the buffer meanwhile. messages is newest first.
export function neighbours(messages, current, kind) {
  if (!current?.icao) return {};
  const filter = { kind, hex: current.icao };
  return {
    older: messages.find((m) => matches(m, filter) && isNewer(current, m)),
    newer: messages.findLast((m) => matches(m, filter) && isNewer(m, current)),
  };
}

// Where to scroll a list so that a row shows.
export function revealScroll(index, rowHeight, scrollTop, height) {
  const top = index * rowHeight;
  if (top < scrollTop) return top;
  return top + rowHeight > scrollTop + height ? top + rowHeight - height : scrollTop;
}
