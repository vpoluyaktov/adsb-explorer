import { onMounted, ref, shallowRef } from 'vue';
import { fetchAirspace } from '../api.js';

// The map data outlives leaving the radar, so that switching back shows it at once. The
// browser revalidates it by its ETag when asked again.
let cached;

export function useAirspace(onUnauthorized) {
  const data = shallowRef(cached);
  const error = ref('');

  onMounted(async () => {
    try {
      const response = await fetchAirspace();
      if (response.status === 401) {
        onUnauthorized();
        return;
      }
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      cached = await response.json();
      data.value = cached;
    } catch (err) {
      console.warn('loading the airspace map failed:', err);
      error.value = `Map data unavailable: ${err.message}`;
    }
  });

  return { data, error };
}
