// What the UI shows for the decoder part of a snapshot.
const CONTROLS = {
  running: { action: 'stop', label: 'Release dongle' },
  starting: { action: 'stop', label: 'Release dongle' },
  stopped: { action: 'start', label: 'Start decoder' },
  failed: { action: 'start', label: 'Start decoder' },
};

// Undefined when there is nothing safe to offer.
export const decoderControl = (decoder) => CONTROLS[decoder?.state];

export function decoderNotice(decoder) {
  if (!decoder) return undefined;
  if (decoder.state === 'stopped') return { tone: 'info', text: 'Decoder stopped, dongle is free' };
  if (decoder.ok) return undefined;
  const state = { starting: 'Decoder starting', failed: 'Decoder failed' }[decoder.state] || 'Decoder';
  return { tone: 'warn', text: `${state}: ${decoder.error || 'no data yet'}` };
}
