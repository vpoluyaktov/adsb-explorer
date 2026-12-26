// When the weather is asked for. The first answer may be empty or old, as the server does not
// wait for its download, so it is asked once more soon after. No DOM access.

export const AGAIN_MS = 10 * 1000;
export const EVERY_MS = 5 * 60 * 1000;

// start when the scope opens or the page becomes visible, stop when it is hidden or closed.
export function poller(ask) {
  let timer;
  const stop = () => clearTimeout(timer);
  const after = (ms) => {
    timer = setTimeout(() => {
      ask();
      after(EVERY_MS);
    }, ms);
  };
  return {
    stop,
    start() {
      stop();
      ask();
      after(AGAIN_MS);
    },
  };
}
