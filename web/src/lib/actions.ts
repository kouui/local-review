/** Focuses an element when it is mounted (a freshly opened comment form, say). */
export function autofocus(el: HTMLElement) {
  queueMicrotask(() => el.focus());
}
