<script lang="ts">
  // Base branch, surrounding code, whitespace and layout, in a popover. Short of room, its button
  // shows an icon instead of its name.
  import { t } from '../../lib/i18n/index.svelte';
  import { useApp } from '../../lib/state/app.svelte';
  import Icon from '../common/Icon.svelte';

  const { diff, ui } = useApp();
  let open = $state(false);
  let root: HTMLDetailsElement;
  const showBase = $derived(diff.mode === 'branch' || diff.mode === 'commit');

  function onDocClick(e: MouseEvent) {
    if (open && !root.contains(e.target as Node)) open = false;
  }
</script>

<svelte:document onclick={onDocClick} onkeydown={(e) => { if (e.key === 'Escape') open = false; }} />

<details class="opts" bind:open bind:this={root}>
  <summary title={t('opts.title')} aria-label={t('opts.label')}><span class="ic"><Icon name="options" /></span><span class="txt">{t('opts.label')}</span></summary>
  <div class="panel-pop">
    {#if showBase}
      <label>{t('opts.base')}
        <input type="text" size="20" value={diff.base} onchange={(e) => diff.setBase(e.currentTarget.value)} data-testid="base" />
      </label>
    {/if}
    <label title={t('opts.contextTitle')}>{t('opts.context')}
      <select value={diff.context} onchange={(e) => diff.setContext(e.currentTarget.value)} data-testid="context">
        <option value="3">{t('opts.context3')}</option>
        <option value="10">{t('opts.context10')}</option>
        <option value="100000">{t('opts.contextAll')}</option>
      </select>
    </label>
    <label title={t('opts.wsTitle')}>
      <span><input type="checkbox" checked={diff.ws} onchange={(e) => diff.setWs(e.currentTarget.checked)} data-testid="ws" /> {t('opts.ws')}</span>
    </label>
    <label title={t('opts.sbsTitle')}>
      <span><input type="checkbox" checked={ui.sideBySide} onchange={(e) => ui.setSideBySide(e.currentTarget.checked)} data-testid="sbs" /> {t('opts.sbs')}</span>
    </label>
  </div>
</details>

<style>
  .opts { position: relative; }
  summary { list-style: none; cursor: pointer; user-select: none; display: flex; gap: 4px; align-items: center; padding: 4px 12px; font-size: 13px; font-weight: 500;
            border: 1px solid var(--border); border-radius: 6px; background: var(--panel); white-space: nowrap; }
  summary::-webkit-details-marker { display: none; }
  summary::after { content: '▾'; color: var(--muted); }
  .opts[open] > summary { border-color: var(--faint); }
  .panel-pop { position: absolute; right: 0; top: calc(100% + 8px); z-index: 20; min-width: 280px; padding: 12px 14px;
               display: flex; flex-direction: column; gap: 12px; background: var(--panel); border: 1px solid var(--border);
               border-radius: 8px; box-shadow: 0 8px 24px rgba(0, 0, 0, .25); }
  .ic { display: none; }
  :global(header[data-icons]) .ic { display: block; }
  :global(header[data-icons]) .txt { display: none; }
  :global(header[data-icons]) summary { padding: 4px 8px; }
  label { color: var(--muted); font-size: 12px; display: flex; gap: 6px; align-items: center; justify-content: space-between; }
</style>
