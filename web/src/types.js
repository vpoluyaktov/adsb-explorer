import { shallowReactive } from 'vue';

// Aircraft types learned from lookups made for the details, for the radar's data blocks.
// Nothing is looked up for the radar itself.
export const knownTypes = new Map();

// Registrations from the same lookups, naming aircraft without a callsign. Reactive, so that
// every place that shows a name follows.
export const knownRegistrations = shallowReactive(new Map());
export const registrationOf = (item) => item.registration || knownRegistrations.get(item.hex);
