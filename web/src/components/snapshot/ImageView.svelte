<script lang="ts">
  // An image file in the Snapshot view, loaded from the preview server (an <img> runs no script,
  // an SVG's included, and the nojs origin forbids scripts besides). It fits the width of the view
  // (never enlarged: a small image is at its own size, centred); a click shows it at its actual
  // size, scrolling sideways, and back. A checkerboard shows through what is transparent. Its
  // pixel size is shown above it. An image that doesn't load is a notice, not a broken icon.
  //
  // overlay is drawn over the image, the box of the image as shown: what is placed in it by
  // fractions of its width and height stays on the same pixels at any size (for comments on a
  // region of the image, #10). It is given the image's actual size.
  import type { Snippet } from 'svelte';
  import { t } from '../../lib/i18n/index.svelte';

  type Size = { w: number; h: number };
  let { src, path, overlay }: { src: string; path: string; overlay?: Snippet<[Size]> } = $props();

  let fit = $state(true);
  let failed = $state(false);
  let natural = $state<Size | null>(null);
  /** The width the image has in the view. */
  let room = $state(0);
  /** Wider than the view: fitting it makes it smaller, so a click changes something. */
  const wide = $derived(!!natural && natural.w > room);

  function onLoad(e: Event) {
    const img = e.currentTarget as HTMLImageElement;
    natural = img.naturalWidth > 0 ? { w: img.naturalWidth, h: img.naturalHeight } : null;
  }
</script>

{#if failed}
  <div class="note" data-testid="snap-notice">{t('image.failed')}</div>
{:else}
  <div class="ibar" data-testid="image-bar">
    {#if natural}<span data-testid="image-size">{t('image.size', { w: String(natural.w), h: String(natural.h) })}</span>{/if}
    {#if wide}<span class="hint" data-testid="image-mode">{fit ? t('image.fit') : t('image.natural')}</span>{/if}
  </div>
  <div class="stage">
    <!-- A block of the stage's width (without its padding): the room the image has. -->
    <div bind:clientWidth={room}>
      <div class="frame" class:fit>
        <button class="pic" class:wide onclick={() => (fit = !fit)} aria-pressed={!fit}
                title={wide ? (fit ? t('image.fit') : t('image.natural')) : undefined}>
          <img {src} alt={path} onload={onLoad} onerror={() => (failed = true)} data-testid="snap-image" data-fit={fit ? '1' : '0'} />
        </button>
        {#if overlay && natural}<div class="overlay">{@render overlay(natural)}</div>{/if}
      </div>
    </div>
  </div>
{/if}

<style>
  .ibar { display: flex; gap: 12px; align-items: center; min-height: 29px; padding: 4px 12px; border-bottom: 1px solid var(--divider);
          font-size: 12px; color: var(--muted); }
  .stage { overflow: auto; padding: 16px; }
  /* Centred when narrower than the view; at the left and scrolled when wider (auto margins go to 0). */
  .frame { position: relative; width: fit-content; margin: 0 auto; line-height: 0;
           --check-a: #fff; --check-b: #e3e6ea;
           background: repeating-conic-gradient(var(--check-b) 0 25%, var(--check-a) 0 50%) 0 0 / 16px 16px; }
  @media (prefers-color-scheme: dark) {
    .frame { --check-a: #2b3138; --check-b: #1f242a; }
  }
  .fit, .fit .pic { max-width: 100%; }
  .pic { display: block; padding: 0; border: none; border-radius: 0; background: none; cursor: default; }
  .pic.wide { cursor: zoom-out; }
  .fit .pic.wide { cursor: zoom-in; }
  .pic:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
  img { display: block; max-width: none; }
  .fit img { max-width: 100%; height: auto; }
  .overlay { position: absolute; inset: 0; pointer-events: none; }
</style>
