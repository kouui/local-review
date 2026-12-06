<script lang="ts">
  // Where a comment or chat reference points: "path:12", "path:10–12 (old)", or where it was
  // before the code changed.
  import { t } from '../../lib/i18n/index.svelte';
  import { linesLabel } from '../../lib/labels';
  import type { Location } from '../../lib/types';

  let { loc, branch = null }: { loc: Location; branch?: string | null } = $props();
  const span = $derived(loc.anchor?.span || 1);
</script>

{#if branch}<span data-content>[{branch}]</span> {/if}{#if loc.outdated && loc.anchor}<span data-content>{loc.file}</span> · {t('loc.originally', { n: span, lines: linesLabel(loc.anchor.line - span + 1, loc.anchor.line) })}{:else}<span data-content>{loc.file}:{linesLabel(loc.current_start, loc.current_line)}</span>{#if loc.side === 'old'}{t('loc.old')}{/if}{/if}
