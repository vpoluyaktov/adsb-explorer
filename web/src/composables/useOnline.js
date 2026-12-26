import {
  computed, onBeforeUnmount, onMounted, ref, shallowRef, watch,
} from 'vue';
import { fetchOnline, fetchOnlineTrails } from '../api.js';
import {
  extendOnlineTrails, mergeOnlineTrails, onlineNote, onlineQuota, received, refreshSeconds, stillFresh,
} from '../online.js';

// Asks for online aircraft while wanted() and the page is visible, one request at a time.
export function useOnline(wanted) {
  const aircraft = shallowRef([]);
  const note = ref('');
  const quota = ref('');
  // The service the last answer came from.
  const source = ref();
  // The server's time at the last answer.
  const now = ref();
  const hidden = ref(document.hidden);
  const asking = computed(() => wanted() && !hidden.value);
  let timer;
  // Answers of an earlier round are dropped.
  let round = 0;
  let pending = false;
  let trails = new Map();
  // The server's clock at the last answer, and ours then.
  let clock;

  async function loadTrails() {
    const mine = round;
    try {
      const response = await fetchOnlineTrails();
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const body = await response.json();
      if (mine !== round) return;
      const time = clock ? clock.server + (Date.now() - clock.local) / 1000
        : Math.max(0, ...Object.values(body.trails ?? {}).map((points) => points.at(-1)?.t ?? 0));
      trails = mergeOnlineTrails(body.trails, trails, time);
      // So that the trails are joined anew.
      aircraft.value = [...aircraft.value];
    } catch (err) {
      // Trails then start with what comes in from now on.
      console.warn('loading online trails failed:', err);
    }
  }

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
        source.value = body.source || 'adsb.lol';
        note.value = onlineNote(body);
        quota.value = onlineQuota(body);
        const at = Date.now();
        const time = Date.parse(body.time) / 1000;
        clock = { server: Number.isFinite(time) ? time : at / 1000, local: at };
        const items = received(body.aircraft, at, clock.server);
        extendOnlineTrails(trails, items, clock.server);
        now.value = clock.server;
        aircraft.value = items;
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
      loadTrails();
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
    quota.value = '';
    source.value = undefined;
    trails = new Map();
    clock = undefined;
    now.value = undefined;
  }

  return {
    aircraft, note, quota, source, now, clear,
    // The points of the online trails by hex; it changes along with aircraft.
    history: () => trails,
  };
}
