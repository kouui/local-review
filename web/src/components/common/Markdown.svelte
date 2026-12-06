<script lang="ts">
  // A comment or chat body: markdown that is escaped before any markup is added (see markdown.ts).
  import { md } from '../../lib/markdown';

  let { text, lang = null }: { text: string; lang?: string | null } = $props();
  const html = $derived(md(text, lang));
</script>

<div class="body md" data-content>{@html html}</div>
