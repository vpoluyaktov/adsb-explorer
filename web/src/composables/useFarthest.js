import { onBeforeUnmount, onMounted, ref } from 'vue';
import { fetchHistory } from '../api.js';
import { learnZone } from './receiverZone.js';

const REFRESH_MS = 60000;

// All-time farthest contact in nautical miles; undefined until there is a record.
export function useFarthest() {
  const farthestNm = ref();
  let timer;

  async function load() {
    try {
      const response = await fetchHistory();
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const body = await response.json();
      learnZone(body);
      farthestNm.value = body.farthest?.nm;
    } catch (err) {
      console.warn('loading the farthest contact failed:', err);
    }
  }

  onMounted(() => {
    load();
    timer = setInterval(load, REFRESH_MS);
  });
  onBeforeUnmount(() => clearInterval(timer));

  return farthestNm;
}
