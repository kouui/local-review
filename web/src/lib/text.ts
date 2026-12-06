/** A file's lines, like git counts them: a final newline doesn't start another line. */
export function splitText(text: string): string[] {
  const lines = text.replace(/\r\n/g, '\n').split('\n');
  if (lines.length > 1 && lines[lines.length - 1] === '') lines.pop();
  return lines;
}
