<script lang="ts">
  // A read-only file with line numbers and syntax highlighting. Each line is its own row keyed by
  // its number (data-line), so line comments can hang threads under rows later, as in the diff.
  import { highlightLines, langFor } from '../../lib/highlight';
  import { splitText } from '../../lib/text';

  let { path, text }: { path: string; text: string } = $props();

  /** Above this, highlighting would hold up the page; the lines are shown plain. */
  const HIGHLIGHT_MAX = 512 * 1024;
  /** Rows rendered at once; the rest follow a frame at a time, so a big file shows quickly. */
  const CHUNK = 4000;

  const lines = $derived(splitText(text));
  const html = $derived(highlightLines(lines, text.length <= HIGHLIGHT_MAX ? langFor(path) : null));
  let shown = $state(CHUNK);

  $effect(() => {
    void path;
    void text;
    shown = CHUNK;
  });
  $effect(() => {
    if (shown >= lines.length) return;
    const id = requestAnimationFrame(() => (shown += CHUNK));
    return () => cancelAnimationFrame(id);
  });
</script>

<table class="code-table viewer" data-testid="viewer">
  <colgroup><col class="num" /><col /></colgroup>
  <tbody>
    {#each html.slice(0, shown) as code, i (i)}
      <tr class="ln" data-line={i + 1}><td class="num">{i + 1}</td><td class="code">{@html code}</td></tr>
    {/each}
  </tbody>
</table>

<style>
  .viewer td.code { padding-left: 16px; }
</style>
