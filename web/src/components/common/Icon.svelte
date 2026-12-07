<script lang="ts" module>
  export type IconName = 'refresh' | 'chat' | 'options' | 'globe';
</script>

<script lang="ts">
  // A small line icon in the text colour, for buttons that drop their text when space is short.
  // It is decoration: the button keeps its name in aria-label.
  let { name }: { name: IconName } = $props();
</script>

<svg class="icon" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false">
  {#if name === 'refresh'}
    <path d="M13.25 8a5.25 5.25 0 1 1-1.54-3.71" /><path d="M12.25 1.75v2.9h-2.9" />
  {:else if name === 'chat'}
    <path d="M2.5 3.25h11v7.25h-6.25l-3 2.5v-2.5H2.5z" />
  {:else if name === 'options'}
    <path d="M2 4.5h12M2 11.5h12" /><circle cx="5.5" cy="4.5" r="1.75" /><circle cx="10.5" cy="11.5" r="1.75" />
  {:else}
    <circle cx="8" cy="8" r="6" /><path d="M2 8h12M8 2c2.2 2.2 2.2 9.8 0 12M8 2c-2.2 2.2-2.2 9.8 0 12" />
  {/if}
</svg>

<style>
  .icon { display: block; flex-shrink: 0; fill: none; stroke: currentColor; stroke-width: 1.4; stroke-linecap: round;
          stroke-linejoin: round; }
  circle { fill: var(--panel); }
</style>
