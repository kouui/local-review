<script lang="ts">
  // The other worktrees on this server; hidden when this is the only one.
  import { onMount } from 'svelte';
  import { api, basePath } from '../../lib/api';
  import { t } from '../../lib/i18n/index.svelte';
  import type { Worktree } from '../../lib/types';

  let worktrees = $state.raw<Worktree[]>([]);
  const here = basePath(location.pathname) + '/';

  async function load() {
    try {
      const next = await api.worktrees();
      // Untouched when unchanged, so an open menu stays open.
      if (JSON.stringify(next) !== JSON.stringify(worktrees)) worktrees = next;
    } catch {
      // keep the last list
    }
  }

  onMount(() => void load());
</script>

{#if worktrees.length > 1}
  <label class="wt">{t('worktree.label')}
    <select value={here} onfocus={load} onchange={(e) => (location.href = e.currentTarget.value)} title={t('worktree.title')} data-testid="worktree">
      {#each worktrees as w (w.id)}
        <option value={w.url} title="{w.name} · {w.root}" data-content>{w.branch}</option>
      {/each}
    </select>
  </label>
{/if}

<style>
  .wt { display: block; margin: 0 0 10px; font-size: 11px; color: var(--muted); }
  select { display: block; width: 100%; margin-top: 3px; font-size: 12px; text-overflow: ellipsis; }
</style>
