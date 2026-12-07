<script lang="ts">
  // Lines changed on the page; with more than one kind showing, a per-kind breakdown pops up on
  // hover or focus, so the header stays one line. Short of room, the number of files goes (it
  // stays in the tooltip and the breakdown, and in the name screen readers hear, which has it in
  // any layout: with a breakdown there is no tooltip, and the breakdown has only each kind's).
  import { t } from '../../lib/i18n/index.svelte';
  import { KIND_ORDER, kindOf, sumLines } from '../../lib/kinds';
  import { useApp } from '../../lib/state/app.svelte';
  import LineCounts from '../common/LineCounts.svelte';

  const { diff } = useApp();
  const files = $derived(diff.shownFiles);
  const byKind = $derived(KIND_ORDER.map((k) => ({ k, fs: files.filter((f) => kindOf(f) === k) })).filter((x) => x.fs.length));
  const split = $derived(byKind.length > 1);
  const label = $derived(`${t('nFiles', { n: files.length })} · ${t('totals.title')}`);
</script>

{#if files.length}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <span class="totals" class:has-kinds={split} tabindex="0" role="group" aria-label={label} title={split ? undefined : label}
        data-testid="totals">
    <span class="total"><span class="nfiles">{t('nFiles', { n: files.length })}</span><LineCounts {...sumLines(files)} /></span>
    {#if split}
      <table class="kinds"><tbody>
        {#each byKind as { k, fs } (k)}
          {@const s = sumLines(fs)}
          <tr><td>{t(`kind.${k}`)}</td><td>{t('nFiles', { n: fs.length })}</td>
            <td class="adds">{s.adds ? `+${s.adds.toLocaleString()}` : ''}</td><td class="dels">{s.dels ? `−${s.dels.toLocaleString()}` : ''}</td></tr>
        {/each}
      </tbody></table>
    {/if}
  </span>
{/if}

<style>
  .totals { position: relative; outline: none; display: flex; flex-direction: column; align-items: flex-end;
            font-size: 12px; line-height: 1.35; color: var(--muted); white-space: nowrap; }
  .total { display: flex; gap: 6px; align-items: baseline; }
  .has-kinds .total::after { content: '▾'; font-size: 12px; color: var(--muted); }
  .kinds { display: none; position: absolute; top: calc(100% + 8px); right: 0; z-index: 20; padding: 8px 12px;
           background: var(--panel); border: 1px solid var(--border); border-radius: 8px; box-shadow: 0 8px 24px rgba(0, 0, 0, .3); }
  .has-kinds:hover .kinds, .has-kinds:focus-within .kinds { display: block; }
  .kinds td { padding: 2px 0 2px 16px; text-align: right; font-size: 12px; }
  .kinds td:first-child { padding-left: 0; text-align: left; color: var(--fg); }
  :global(header[data-compact]) .nfiles { display: none; }
</style>
