<script lang="ts">
  // A path that wraps after a slash rather than mid-name when it doesn't fit.
  let { path }: { path: string } = $props();
  const parts = $derived(path.split(/(?<=\/)/));
</script>

{#each parts as p, i (i)}{p}<wbr />{/each}
