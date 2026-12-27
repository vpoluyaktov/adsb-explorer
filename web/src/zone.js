// Dates and times in the receiver's time zone. A zone is an IANA name; undefined stands for
// this device's zone. No DOM access.

// The name if this browser knows it, or undefined.
export function knownZone(name) {
  if (typeof name !== 'string' || !name) return undefined;
  try {
    new Intl.DateTimeFormat('en-US', { timeZone: name });
    return name;
  } catch (err) {
    console.warn('unknown time zone:', name, err);
    return undefined;
  }
}

// The date and time of an instant in a zone, as "2026-01-31 23:59".
export function wallClock(date, zone) {
  const parts = Object.fromEntries(new Intl.DateTimeFormat('en-US', {
    timeZone: zone,
    hourCycle: 'h23',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  }).formatToParts(date).map(({ type, value }) => [type, value]));
  return `${parts.year}-${parts.month}-${parts.day} ${parts.hour}:${parts.minute}`;
}

// The calendar day of an instant in a zone, as YYYY-MM-DD, moved by whole days.
export function dayIn(date, zone, offset = 0) {
  const [year, month, day] = wallClock(date, zone).slice(0, 10).split('-').map(Number);
  // Counted in UTC, where every day has 24 hours.
  return new Date(Date.UTC(year, month - 1, day + offset)).toISOString().slice(0, 10);
}

// What to say about the zone: nothing when this device's clock shows the same time.
export function zoneNote(zone, now = new Date()) {
  if (!zone || wallClock(now, zone) === wallClock(now, undefined)) return '';
  let name = zone;
  try {
    name = new Intl.DateTimeFormat('en-US', { timeZone: zone, timeZoneName: 'longGeneric' })
      .formatToParts(now).find((part) => part.type === 'timeZoneName').value;
  } catch (err) {
    // An older browser has no generic names; the zone's own name says it too.
    console.warn('naming the time zone failed:', err);
  }
  return `Times are ${name}`;
}
