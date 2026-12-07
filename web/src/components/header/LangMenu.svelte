<script lang="ts">
  // The interface language: one button with the current language, opening a menu of all three.
  // Keyboard: Enter or Space opens it, the arrow keys (and Home, End) move through it and open it,
  // Escape closes it and returns to the button.
  import { htmlLang, i18n, LANGS, t, type Lang } from '../../lib/i18n/index.svelte';
  import Icon from '../common/Icon.svelte';

  let open = $state(false);
  let root: HTMLDetailsElement;
  let summary: HTMLElement;
  const items: HTMLButtonElement[] = [];

  function pick(lang: Lang) {
    i18n.set(lang);
    open = false;
    summary.focus();
  }

  function focusItem(i: number) {
    open = true;
    // The menu shows once <details> is open; focus can only move there after that.
    requestAnimationFrame(() => items[(i + items.length) % items.length]?.focus());
  }

  function onkeydown(e: KeyboardEvent) {
    const at = items.indexOf(document.activeElement as HTMLButtonElement);
    const current = LANGS.indexOf(i18n.lang);
    if (e.key === 'Escape' && open) {
      open = false;
      summary.focus();
    } else if (e.key === 'ArrowDown') focusItem(at < 0 ? current : at + 1);
    else if (e.key === 'ArrowUp') focusItem(at < 0 ? current : at - 1);
    else if (e.key === 'Home' && open) focusItem(0);
    else if (e.key === 'End' && open) focusItem(items.length - 1);
    else return;
    e.preventDefault();
    e.stopPropagation();
  }

  function onDocClick(e: MouseEvent) {
    if (open && !root.contains(e.target as Node)) open = false;
  }
</script>

<svelte:document onclick={onDocClick} />

<!-- Keys pressed on the button or in the menu. -->
<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<details class="lang" bind:open bind:this={root} {onkeydown}
         onfocusout={(e) => { if (!root.contains(e.relatedTarget as Node | null)) open = false; }}>
  <summary bind:this={summary} title={t('lang.label')} aria-haspopup="menu" data-testid="lang">
    <span class="globe"><Icon name="globe" /></span>
    <span class="name" lang={htmlLang(i18n.lang)} data-i18n-exempt>{t(`lang.${i18n.lang}` as const)}</span>
  </summary>
  <div class="menu" role="menu" aria-label={t('lang.label')}>
    {#each LANGS as lang, i (lang)}
      <button bind:this={items[i]} role="menuitemradio" aria-checked={i18n.lang === lang} class:on={i18n.lang === lang}
              tabindex={i18n.lang === lang ? 0 : -1} onclick={() => pick(lang)} lang={htmlLang(lang)}
              data-testid="lang-{lang}" data-i18n-exempt>{t(`lang.${lang}` as const)}</button>
    {/each}
  </div>
</details>

<style>
  .lang { position: relative; }
  summary { list-style: none; cursor: pointer; user-select: none; display: flex; gap: 5px; align-items: center;
            padding: 4px 10px; font-size: 13px; font-weight: 500; border: 1px solid var(--border); border-radius: 6px;
            background: var(--panel); color: var(--fg); white-space: nowrap; }
  summary::-webkit-details-marker { display: none; }
  summary::after { content: '▾'; color: var(--muted); }
  summary:hover, .lang[open] > summary { border-color: var(--faint); }
  .globe { color: var(--muted); }
  .menu { position: absolute; right: 0; top: calc(100% + 8px); z-index: 20; display: flex; flex-direction: column;
          min-width: 120px; padding: 4px; background: var(--panel); border: 1px solid var(--border); border-radius: 8px;
          box-shadow: 0 8px 24px rgba(0, 0, 0, .25); }
  .menu button { border: none; background: none; text-align: left; padding: 4px 10px 4px 24px; border-radius: 4px;
                 font-weight: 400; position: relative; }
  .menu button:hover, .menu button:focus-visible { background: var(--bg); outline: none; }
  .menu button.on { font-weight: 600; }
  .menu button.on::before { content: '✓'; position: absolute; left: 8px; color: var(--accent); }
  /* Short of room: the language name alone. */
  :global(header[data-icons]) .globe { display: none; }
  :global(header[data-icons]) summary { padding: 4px 8px; }
</style>
