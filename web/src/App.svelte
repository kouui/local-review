<script lang="ts">
  // Loads the worktree's meta, then hands the page to Shell with its stores.
  import { api } from './lib/api';
  import { i18n, t } from './lib/i18n/index.svelte';
  import { createApp, type App } from './lib/state/app.svelte';
  import Shell from './components/Shell.svelte';

  let app = $state<App | null>(null);
  let error = $state<string | null>(null);

  $effect(() => {
    document.documentElement.lang = i18n.lang === 'zh' ? 'zh-CN' : 'en';
  });

  api.meta().then(
    (meta) => (app = createApp(meta)),
    (e: Error) => (error = e.message),
  );
</script>

{#if app}
  <Shell {app} />
{:else if error}
  <div class="boot"><span class="err" data-content>{error}</span></div>
{:else}
  <div class="boot">{t('loading')}</div>
{/if}

<style>
  .boot { padding: 48px; color: var(--muted); text-align: center; }
</style>
