// What the UI shows for the decoder part of a snapshot.
const CONTROLS = {
  running: { action: 'stop', label: 'Release dongle' },
  starting: { action: 'stop', label: 'Release dongle' },
  stopped: { action: 'start', label: 'Start decoder' },
  failed: { action: 'start', label: 'Start decoder' },
};

// Undefined when there is nothing safe to offer.
export const decoderControl = (decoder) => CONTROLS[decoder?.state];

// canControl is false for viewers, who have no button to press.
export function decoderNotice(decoder, canControl = true) {
  if (!decoder) return undefined;
  if (decoder.state === 'stopped') {
    return { tone: 'info', text: canControl ? 'Decoder stopped, dongle is free' : 'The receiver is paused by the owner' };
  }
  if (decoder.ok) return undefined;
  const state = { starting: 'Decoder starting', failed: 'Decoder failed' }[decoder.state] || 'Decoder';
  return { tone: 'warn', text: `${state}: ${decoder.error || 'no data yet'}` };
}
