// Parts of the app that are loaded when first opened. After a release the files an open page
// asks for are gone, so a failed one reloads the page, once, to get the new version.

// Holds the part a reload was made for, until that part loads. While it is there, no other
// reload is made: so there is never a loop.
const RELOADED = 'adsb.reloaded';
// A screen to open again after a reload; the views of the map are remembered anyway.
const RESUME = 'adsb.resume';
const RESUMED = new Set(['users']);

const TYPED = new Set(['text', 'password', 'search', 'email', 'tel', 'url', 'textarea']);

// Whether a reload would lose something the user typed.
export const hasTypedText = (fields) => Array.from(fields).some((field) => TYPED.has(field.type)
  && !field.readOnly && field.value !== '' && field.value !== field.defaultValue);

export const reloadDecision = ({ online, reloaded, typed }) => (
  online && !reloaded && !typed ? 'reload' : 'message');

// Storage can be unavailable, for example in private mode; then nothing is reloaded, as
// there would be no telling whether it had been already.
function stored(action) {
  try {
    return action(window.sessionStorage);
  } catch (err) {
    console.warn('using the session storage failed:', err);
    return undefined;
  }
}

const page = {
  online: () => navigator.onLine,
  fields: () => document.querySelectorAll('input, textarea'),
  get: (key) => stored((storage) => storage.getItem(key)),
  set: (key, value) => stored((storage) => {
    storage.setItem(key, value);
    return true;
  }) === true,
  remove: (key) => stored((storage) => storage.removeItem(key)),
  reload: () => window.location.reload(),
};

// Reloads the page so that it comes back to the part.
export function reloadFor(part, env = page) {
  if (RESUMED.has(part)) env.set(RESUME, part);
  env.reload();
}

// load is the import() of the part.
export async function loadPart(part, load, env = page) {
  try {
    const module = await load();
    if (env.get(RELOADED) === part) env.remove(RELOADED);
    return module;
  } catch (err) {
    console.warn(`loading ${part} failed:`, err);
    const decision = reloadDecision({
      online: env.online(),
      reloaded: Boolean(env.get(RELOADED)),
      typed: hasTypedText(env.fields()),
    });
    if (decision !== 'reload' || !env.set(RELOADED, part)) throw err;
    reloadFor(part, env);
    // Nothing more to show: the page is going.
    return new Promise(() => {});
  }
}

// The screen to open again, once.
export function takeResume(env = page) {
  const part = env.get(RESUME);
  if (part) env.remove(RESUME);
  return part ?? '';
}
