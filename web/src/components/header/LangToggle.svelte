<script lang="ts">
  import { htmlLang, i18n, LANGS, t } from '../../lib/i18n/index.svelte';
</script>

<div class="seg" role="group" aria-label={t('lang.label')} title={t('lang.label')}>
  {#each LANGS as lang (lang)}
    <button class:on={i18n.lang === lang} onclick={() => i18n.set(lang)} lang={htmlLang(lang)} data-testid="lang-{lang}" data-i18n-exempt>{t(`lang.${lang}` as const)}</button>
  {/each}
</div>

<style>
  .seg button { padding: 1px 6px; }
</style>
