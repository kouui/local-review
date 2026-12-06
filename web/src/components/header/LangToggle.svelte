<script lang="ts">
  import { i18n, t } from '../../lib/i18n/index.svelte';
</script>

<div class="seg" role="group" aria-label={t('lang.label')} title={t('lang.label')}>
  <button class:on={i18n.lang === 'zh'} onclick={() => i18n.set('zh')} lang="zh-CN" data-testid="lang-zh" data-i18n-exempt>{t('lang.zh')}</button>
  <button class:on={i18n.lang === 'en'} onclick={() => i18n.set('en')} lang="en" data-testid="lang-en" data-i18n-exempt>{t('lang.en')}</button>
</div>
