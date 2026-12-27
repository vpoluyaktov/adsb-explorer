// The day and times a replay can be asked for, in the receiver's time zone. No DOM.
import { dayIn, wallClock } from '../zone.js';

const HOUR_MS = 3600000;

const utc = (text) => Date.parse(`${text.replace(' ', 'T')}:00Z`);

// The instant in milliseconds at which clocks of the zone show the day and time. A time
// shown twice gives the earlier instant, or the later one with later; a time that is
// skipped gives the instant as far after the change.
export function instant(day, time, zone, later = false) {
  const wanted = utc(`${day} ${time}`);
  const offset = (at) => utc(wallClock(new Date(at), zone)) - Math.floor(at / 60000) * 60000;
  // The offsets on either side of any change nearby.
  const found = [-24, 24].map((hours) => wanted - offset(wanted + hours * HOUR_MS));
  const right = found.filter((at) => utc(wallClock(new Date(at), zone)) === wanted);
  if (right.length) return later ? Math.max(...right) : Math.min(...right);
  return Math.max(...found);
}

export const nextDay = (day) => new Date(Date.parse(`${day}T00:00:00Z`) + 24 * HOUR_MS)
  .toISOString().slice(0, 10);

const minutes = (time) => Number(time.slice(0, 2)) * 60 + Number(time.slice(3));
// An earlier "to" this close behind midnight is taken as the next day.
const OVER_MIDNIGHT_MIN = 120;

// The range in Unix seconds, or undefined for an incomplete or empty one. A "to" of 00:00
// is the end of the day, and 23:30 to 00:30 runs into the next one.
export function rangeOf({ day, from, to }, zone) {
  if (!day || !from || !to) return undefined;
  const start = instant(day, from, zone);
  const over = to === '00:00' || minutes(to) + 1440 - minutes(from) <= OVER_MIDNIGHT_MIN;
  const end = instant(over ? nextDay(day) : day, to, zone, true);
  return end > start ? { from: start / 1000, to: end / 1000 } : undefined;
}

export const wholeDay = (day) => ({ day, from: '00:00', to: '00:00' });

const clock = (ms, zone) => wallClock(new Date(ms), zone).slice(11);

// The quick choices, as {name, day, from, to}; only those whose day has data.
export function quickChoices(days, zone, now = Date.now()) {
  const today = dayIn(new Date(now), zone);
  const yesterday = dayIn(new Date(now), zone, -1);
  const choices = [];
  const hourAgo = now - HOUR_MS;
  const day = dayIn(new Date(hourAgo), zone);
  if (days.includes(day)) {
    choices.push({
      name: 'Last hour', day, from: clock(hourAgo, zone), to: clock(now + 60000, zone),
    });
  }
  if (days.includes(today)) choices.push({ name: 'Today', ...wholeDay(today) });
  if (days.includes(yesterday)) choices.push({ name: 'Yesterday', ...wholeDay(yesterday) });
  return choices;
}
