<script lang="ts">
  // A revision: typed (any commit, branch or tag), or picked from the branches, tags and recent
  // commits the server lists. It applies on Enter or when the field loses focus.
  import type { Revs } from '../../lib/types';

  let { value, revs, onpick, placeholder, label, testid }: {
    value: string; revs: Revs | null; onpick: (rev: string) => void; placeholder: string; label?: string; testid?: string;
  } = $props();
  const id = `revs-${Math.random().toString(36).slice(2)}`;
  let draft = $derived(value);

  function apply() {
    if (draft.trim() !== value) onpick(draft.trim());
  }
</script>

<input type="text" list={id} bind:value={draft} {placeholder} aria-label={label} size="18" spellcheck="false" data-testid={testid}
       onkeydown={(e) => { if (e.key === 'Enter') { e.preventDefault(); apply(); } else if (e.key === 'Escape') draft = value; }}
       onchange={apply} />
<datalist {id}>
  {#if revs}
    {#each revs.branches as b (b)}<option value={b}></option>{/each}
    {#each revs.tags as tg (tg)}<option value={tg}></option>{/each}
    {#each revs.commits as c (c.sha)}<option value={c.short}>{c.subject}</option>{/each}
  {/if}
</datalist>

<style>
  input { width: 100%; min-width: 0; font-family: var(--mono); font-size: 12px; }
</style>
