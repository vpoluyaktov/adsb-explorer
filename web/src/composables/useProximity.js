import { provide, ref, shallowRef, watch } from 'vue';
import { load, save } from '../prefs.js';
import { closePairs, parseSettings } from '../proximity.js';

// The close pairs, worked out once per snapshot for all views.
export function useProximity(view, hidden) {
  const settings = ref(parseSettings(load('proximity')));
  const pairs = shallowRef([]);
  provide('proximity', {
    settings,
    set(changes) {
      settings.value = { ...settings.value, ...changes };
      save('proximity', JSON.stringify(settings.value));
    },
  });
  let applied;
  watch(() => [view.value, settings.value, hidden()], ([next, chosen, off]) => {
    // A feed that is not current says nothing about where aircraft are now.
    const current = next.connection === 'live' && next.decoder?.ok && !off;
    // Pairs of other limits get no allowance under these.
    const previous = new Set(chosen === applied ? pairs.value.map((pair) => pair.key) : []);
    applied = chosen;
    const found = current ? closePairs(next.aircraft, chosen, previous) : [];
    // None stays none, so that nothing is drawn again for it.
    if (found.length || pairs.value.length) pairs.value = found;
  }, { immediate: true });
  return pairs;
}
