// What the page chose by itself during a replay must never be looked up: adsbdb is only asked
// about what live viewing would ask about.
import { computed, watch } from 'vue';

// automatic tells whether selected was chosen here rather than by the user.
export function replaySelection(replaying, automatic, selected) {
  // Before anything else reacts to the end of a replay, or the live page would look it up.
  watch(replaying, (on) => {
    if (!on && automatic.value) selected.value = undefined;
  }, { flush: 'sync' });
  // Whether the selected aircraft may be looked up.
  return computed(() => !(replaying.value && automatic.value));
}
