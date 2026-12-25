import {
  computed, onBeforeUnmount, onMounted, ref, shallowRef, watch,
} from 'vue';
import { fetchOnline } from '../api.js';
import { onlineNote, received, refreshSeconds, stillFresh } from '../online.js';

// Asks for online aircraft while wanted() and the page is visible, one request at a time.
export function useOnline(wanted) {
  const aircraft = shallowRef([]);
  const note = ref('');
  const hidden = ref(document.hidden);
  const asking = computed(() => wanted() && !hidden.value);
  let timer;
  // Answers of an earlier round are dropped.
  let round = 0;
  let pending = false;

  const expire = () => {
    const fresh = stillFresh(aircraft.value, Date.now());
    if (fresh.length !== aircraft.value.length) aircraft.value = fresh;
  };

  async function ask() {
    clearTimeout(timer);
    // The answer on its way belongs to an earlier round, and asks again when it is in.
    if (pending || !asking.value) return;
    const mine = round;
    pending = true;
    let refresh;
    try {
      const response = await fetchOnline();
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const body = await response.json();
      if (mine === round) {
        refresh = body.refresh;
        note.value = onlineNote(body);
        aircraft.value = received(body.aircraft, Date.now());
      }
    } catch (err) {
      console.warn('loading online aircraft failed:', err);
      // The last list stays until it is too old.
      if (mine === round) expire();
    }
    pending = false;
    if (!asking.value) return;
    timer = setTimeout(ask, mine === round ? refreshSeconds(refresh) * 1000 : 0);
  }

  watch(asking, (on) => {
    round += 1;
    clearTimeout(timer);
    if (on) {
      expire();
      ask();
    }
  }, { immediate: true });

  const visibility = () => { hidden.value = document.hidden; };
  onMounted(() => document.addEventListener('visibilitychange', visibility));
  onBeforeUnmount(() => {
    document.removeEventListener('visibilitychange', visibility);
    round += 1;
    clearTimeout(timer);
  });

  function clear() {
    aircraft.value = [];
    note.value = '';
  }

  return { aircraft, note, clear };
}
