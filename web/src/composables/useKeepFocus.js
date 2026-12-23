import { onBeforeUpdate, onUpdated } from 'vue';

// Re-sorting moves DOM nodes, which drops their focus.
export function useKeepFocus(container) {
  let focused;
  onBeforeUpdate(() => { focused = document.activeElement; });
  onUpdated(() => {
    if (focused && focused !== document.activeElement && container.value?.contains(focused)) {
      focused.focus({ preventScroll: true });
    }
  });
}
