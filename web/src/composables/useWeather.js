import { onBeforeUnmount, onMounted, shallowRef } from 'vue';
import { fetchWeather } from '../api.js';
import { poller } from '../radar/poll.js';

// The pressure report of the primary airport. A failure only takes the pressure away.
export function useWeather(onUnauthorized) {
  const weather = shallowRef();

  async function ask() {
    try {
      const response = await fetchWeather();
      if (response.status === 401) {
        onUnauthorized();
        return;
      }
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      weather.value = await response.json();
    } catch (err) {
      console.warn('loading the weather report failed:', err);
      weather.value = undefined;
    }
  }

  const poll = poller(ask);
  const follow = () => (document.hidden ? poll.stop() : poll.start());

  onMounted(() => {
    follow();
    document.addEventListener('visibilitychange', follow);
  });
  onBeforeUnmount(() => {
    poll.stop();
    document.removeEventListener('visibilitychange', follow);
  });

  return { weather };
}
