import { shallowRef } from 'vue';
import { knownZone } from '../zone.js';

// The receiver's time zone, as the history answers last told it.
export const receiverZone = shallowRef();

export function learnZone(body) {
  receiverZone.value = knownZone(body?.time_zone);
}
