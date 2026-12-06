<script lang="ts">
  // Where a comment or chat reference points: "path:12", "path:10–12 (old)", "path (file)",
  // `path "a quote…"`, `path body > p "its text…"` (an element of a page), "@abcd1234" for a
  // commit's file, or where it was before the code changed.
  import { t } from '../../lib/i18n/index.svelte';
  import { linesLabel } from '../../lib/labels';
  import { elementOf, elementText, linesOf, quoteOf, revTag, shortQuote } from '../../lib/location';
  import type { Location } from '../../lib/types';

  let { loc, branch = null }: { loc: Location; branch?: string | null } = $props();
  const a = $derived(linesOf(loc));
  const q = $derived(quoteOf(loc));
  const e = $derived(elementOf(loc));
  const span = $derived(a?.span || 1);
  const old = $derived(loc.target?.side === 'old');
  const at = $derived(old ? '' : revTag(loc.target?.rev));
</script>

{#if branch}<span data-content>[{branch}]</span> {/if}{#if loc.selector?.type === 'file'}<span data-content>{loc.target?.path}</span>{t('loc.file')}{:else if q}<span data-content>{loc.target?.path} "{shortQuote(q.exact)}"</span>{:else if e}<span data-content>{loc.target?.path} {elementText(e.css, e.text)}</span>{:else if loc.outdated && a}<span data-content>{loc.target?.path}</span> · {t('loc.originally', { n: span, lines: linesLabel(a.line - span + 1, a.line) })}{:else}<span data-content>{loc.target?.path}:{linesLabel(loc.current_start, loc.current_line)}</span>{#if old}{t('loc.old')}{/if}{/if}{#if at} <span data-content>{at}</span>{/if}
