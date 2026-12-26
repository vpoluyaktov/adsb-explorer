// What the legend explains. The tests compare this with all that the scope can draw.

export const SAMPLE = {
  hex: 'a00000', flight: 'SWA1234', altitude: 11200, speed: 250, squawk: '4521',
};
export const SAMPLE_TYPE = 'B738';

// The numbered parts of the large sample.
export const PARTS = [
  ['callsign', 'SWA1234 is the callsign, usually airline and flight number. Without one, you see the aircraft’s 6 character address.'],
  ['altitude', '112 is the altitude in hundreds of feet: 11,200 ft.'],
  ['speed', `25 is the speed over the ground in tens of knots: 250 kt (about 290 mph). Every few seconds the aircraft type (${SAMPLE_TYPE}) takes its place, if it is known.`],
  ['dots', 'Blue dots: where it was, about 5 seconds apart. The brightest is the newest.'],
  ['ahead', 'White line: where it will be in 1 or 2 minutes if it keeps going like this.'],
  ['leader', 'The thin line joins the text to its airplane.'],
];

// Other things the two lines can say, each as the scope would write it.
export const TAG_FORMS = [
  { item: { ...SAMPLE, altitude: undefined }, text: 'XXX: the altitude is not known.' },
  { item: { ...SAMPLE, on_ground: true, speed: 20 }, text: 'GND: it is on the ground.' },
  { item: { ...SAMPLE, speed: undefined }, text: 'XX: the speed is not known.' },
  { item: { ...SAMPLE, altitude: -200 }, text: '-02: 200 ft below sea level.' },
  {
    item: SAMPLE,
    near: true,
    text: 'CA in red after the name: this airplane is close to another. An orange line joins the two, with the distance and height between them. The limits are under the Proximity button, or in Settings on a phone.',
  },
  {
    item: { ...SAMPLE, flight: undefined, squawk: '1200' },
    text: 'Numbers only: a plane flying by sight (squawk 1200). Its name is left out unless you select it.',
  },
];

export const SYMBOLS = [
  { symbol: '*', text: 'An airplane that sends a squawk, the four digit code given by air traffic control.' },
  { symbol: 'V', text: 'Squawk 1200: flying by sight, without a flight plan from control.' },
  { symbol: '+', text: 'No squawk code received.' },
  { symbol: 'square', text: 'The airplane you selected. It turns white.' },
];

export const EMERGENCIES = [
  { emergency: 'general', squawk: '7700', text: 'EM: a general emergency (code 7700). It could be anything, from a medical problem to an engine.' },
  { emergency: 'radio_failure', squawk: '7600', text: 'RF: the radio has failed (code 7600).' },
  { emergency: 'hijack', squawk: '7500', text: 'HJ: hijack (code 7500). Codes can also be set by mistake.' },
];

// One sample per drawn style; every kind of area is in one of them.
export const AREAS = [
  { kinds: ['B'], name: 'Class B', text: 'Around the busiest airports. A pilot needs permission to enter.' },
  { kinds: ['C'], name: 'Class C', text: 'Around busy airports. A pilot must be talking to control first. Drawn like class B, a little thinner.' },
  { kinds: ['D'], name: 'Class D', text: 'Around airports with a control tower. A pilot must call the tower.' },
  { kinds: ['MODE-C'], name: 'Mode C ring', text: 'About 30 nm around the busiest airports: aircraft must report their altitude by transponder.' },
  { kinds: ['E'], name: 'Class E', text: 'Controlled airspace down to the ground at some smaller airports. Flying by sight needs no radio call.' },
  { kinds: ['R', 'P'], name: 'Restricted and prohibited', text: 'Restricted: keep out while it is in use. Prohibited: no flying at all.' },
  { kinds: ['MOA', 'W', 'A'], name: 'Military, warning and alert areas', text: 'Military training, hazards off the coast or unusually busy flying: pilots take care.' },
  { kinds: ['NSA'], name: 'National security area', text: 'Pilots are asked to stay out.' },
  { kinds: ['ARTCC'], name: 'Center boundary', text: 'Where one regional air traffic control center hands over to the next.' },
];

export const MARKS = [
  { mark: 'airport', text: 'Airport with its code. Zoomed in, its runways are drawn.' },
  { mark: 'runway', text: 'Runways.' },
  {
    mark: 'approach',
    text: 'Approach lines: the runways of the main airport nearby, extended 15 nm both ways, with a tick every nautical mile and a longer one every 5 (zoomed out, only the longer ones). They do not show which direction is in use.',
  },
  { mark: 'navaid', text: 'Navaid: a radio beacon on the ground that pilots navigate by.' },
  { mark: 'fix', text: 'Fix: a named point in the sky used to describe routes.' },
  { mark: 'airway', text: 'Airway: a marked route, like a highway in the sky.' },
  { mark: 'ring', text: 'Range rings: circles around your antenna. The number is the distance in nautical miles (1 nm is 1.85 km).' },
  { mark: 'center', text: 'The cross is your antenna.' },
];

// The corner block; the sample is written by the scope's own function.
export const STATUS_SAMPLE = {
  now: Date.UTC(2026, 0, 1, 18, 5, 42),
  weather: {
    available: true, station: 'KXXX', altimeter: 29.92,
  },
  range: 40,
  filter: { low: 0, high: 120 },
};
export const STATUS_TEXT = {
  time: 'The time in UTC (hours, minutes / seconds), as used in aviation.',
  pressure: 'The airport code and its air pressure (inches of mercury), which pilots set their altimeters to. Left out when unknown.',
  range: 'The range: how far from the middle you see.',
  filter: 'The altitude filter, lowest and highest, in hundreds of feet. Only while it is on.',
};

// Which switch under Layers shows what, and whether it starts on.
export const LAYER_TEXT = {
  bcd: 'Class B, C and D and the Mode C rings.',
  e: 'The dotted class E lines.',
  special: 'Restricted, prohibited, military, warning, alert and security areas.',
  airports: 'Airport codes and runway lines.',
  approach: 'The dashed lines out from the runways of the main airport.',
  fixes: 'The small triangles, when zoomed in.',
  navaids: 'The radio beacons.',
  airways: 'The marked routes.',
  artcc: 'Where control centers meet.',
  rings: 'The distance circles.',
};
