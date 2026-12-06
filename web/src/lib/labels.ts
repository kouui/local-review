// Line labels for comments and chat references.

/** "12", or "10–12" for a range. */
export function linesLabel(start: number | null | undefined, end: number | null | undefined): string {
  return start && end && start < end ? `${start}–${end}` : `${end}`;
}
