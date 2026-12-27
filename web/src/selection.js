// Who selects an aircraft where there is no list of them, as on the phone in Radar and replay. adsbdb is only asked about what the
// user looks at, so there nothing is selected by itself.
import { watch } from 'vue';

// automatic tells whether selected was chosen by the page rather than by the user. Runs at
// once, before anything can look the selection up.
export function keepOwnChoice(listless, automatic, selected) {
  watch(listless, (on) => {
    if (on && automatic.value) selected.value = undefined;
  }, { flush: 'sync', immediate: true });
}

// replayed tells whether a replay's data is shown; started runs when one begins. What was
// chosen on one side of the edge is dropped.
export function forgetAtReplayEdges(replayed, selected, started) {
  watch(replayed, (on) => {
    selected.value = undefined;
    if (on) started();
  }, { flush: 'sync' });
}
