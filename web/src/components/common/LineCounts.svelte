<script lang="ts">
  let { adds, dels }: { adds: number; dels: number } = $props();
</script>

<span class="adds">+{adds.toLocaleString()}</span><span class="dels">−{dels.toLocaleString()}</span>
