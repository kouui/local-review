/** Focuses an element when it is mounted (a freshly opened comment form, say). */
export function autofocus(el: HTMLElement) {
  queueMicrotask(() => el.focus());
}

/**
 * Gives the focus to the header's button that opens a panel (the file tree's ☰, or Chat), as a
 * panel the focus was in closes: otherwise the focus would drop to the page's body.
 */
export function focusToggle(panel: 'files' | 'chat') {
  document.querySelector<HTMLElement>(`header .${panel}-toggle`)?.focus();
}
