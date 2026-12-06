<script lang="ts">
  // The threads and open comment forms under one line.
  import type { Comment, FileDiff } from '../../lib/types';
  import type { CommentForm as Form } from '../../lib/state/ui.svelte';
  import Thread from '../comments/Thread.svelte';
  import CommentForm from '../comments/CommentForm.svelte';

  let { f, row, lines, forms }: {
    f: FileDiff; row: { o: number | null; n: number | null }; lines: Map<string, Comment[]> | undefined; forms: Form[];
  } = $props();
  const slots = $derived([row.o ? `o:${row.o}` : null, row.n ? `n:${row.n}` : null].filter((s): s is string => !!s));
  const threads = $derived(slots.flatMap((s) => lines?.get(s) ?? []));
  const here = $derived(forms.filter((x) => slots.includes(x.slot)));
</script>

<div data-ui>
  {#each threads as c (c.id)}<Thread {c} showLoc={false} fileKey={f.path} />{/each}
  {#each here as form (form)}<CommentForm fileKey={f.path} {form} />{/each}
</div>
