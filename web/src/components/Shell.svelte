<script lang="ts">
  // The page: header, banner, file tree, the diff or snapshot, and the chat panel. Owns the
  // page-wide keyboard shortcuts and the once-a-second poll.
  import { onDestroy } from 'svelte';
  import { focusToggle } from '../lib/actions';
  import { provideApp, type App } from '../lib/state/app.svelte';
  import Header from './header/Header.svelte';
  import Banner from './Banner.svelte';
  import Sidebar from './sidebar/Sidebar.svelte';
  import Resizer from './sidebar/Resizer.svelte';
  import DiffPane from './diff/DiffPane.svelte';
  import SnapshotPane from './snapshot/SnapshotPane.svelte';
  import ChatPanel from './chat/ChatPanel.svelte';
  import SubmitDialog from './SubmitDialog.svelte';

  let { app }: { app: App } = $props();
  // The stores are created once per page; App never swaps them.
  // svelte-ignore state_referenced_locally
  provideApp(app);
  // svelte-ignore state_referenced_locally
  const { meta, review, diff, snap, ui } = app;

  let submitOpen = $state(false);
  let started = { diff: false, snapshot: false };

  document.title = `review · ${meta.name}`;
  review.onThreadsChanged = () => ui.showBanner('banner.threadsChanged', undefined, true);
  // The poll also asks whether the Snapshot view's files changed on disk; a save, a rename or a
  // restore moves comments, which are listed again at once rather than on the next poll.
  review.pollAlso = () => (ui.display === 'snapshot' ? snap.versionQuery() : null);
  snap.onCommentsMoved = () => void review.load();

  // Unsaved edits in the editor: the browser asks before the page is left.
  $effect(() => {
    if (!snap.dirty) return;
    const ask = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = '';
    };
    window.addEventListener('beforeunload', ask);
    return () => window.removeEventListener('beforeunload', ask);
  });

  // Each display loads the first time it's shown, and again on refresh.
  $effect(() => {
    const d = ui.display;
    if (d === 'diff' && !started.diff) {
      started.diff = true;
      void diff.load();
    } else if (d === 'snapshot' && !started.snapshot) {
      started.snapshot = true;
      void snap.load();
      void snap.loadRevs();
    }
  });

  review.load().then(() => review.startPolling(), () => review.startPolling());
  onDestroy(() => review.stopPolling());

  function refresh() {
    // Comments are anchored by the server when it lists them, so code that moved under them
    // (the agent edited without replying) only shows up by listing them again.
    void review.load();
    if (ui.display === 'diff') void diff.load();
    else {
      void snap.load();
      void snap.loadRevs();
    }
  }

  function onKeydown(e: KeyboardEvent) {
    const target = e.target as HTMLElement;
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey) && target.tagName === 'TEXTAREA') {
      // Ctrl/⌘+Enter presses the primary button of the form the textarea is in.
      const btn = target.closest('[data-form]')?.querySelector<HTMLButtonElement>('button.primary');
      if (btn) {
        e.preventDefault();
        btn.click();
      }
      return;
    }
    if (['TEXTAREA', 'INPUT', 'SELECT'].includes(target.tagName) || target.isContentEditable) return;
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.key === 'r') refresh();
    else if (e.key === '[') diff.stepCommit(-1);
    else if (e.key === ']') diff.stepCommit(1);
    else if (e.key === 'f') {
      // Closed from inside, the tree gives the focus to ☰, as the chat does to its button below.
      const inFiles = !!target.closest('aside');
      ui.toggleFiles();
      if (inFiles && !ui.filesOpen) focusToggle('files');
    }
    else if (e.key === 's') ui.setSideBySide(!ui.sideBySide);
    else if (e.key === 'c') {
      e.preventDefault();
      // A panel closed from inside gives the focus to its button, not to the page's body.
      const inChat = !!target.closest('section.chat');
      ui.setChatOpen(!ui.chatOpen);
      if (inChat && !ui.chatOpen) focusToggle('chat');
    }
  }
</script>

<svelte:window onkeydown={onKeydown} />

<Header {refresh} onsubmit={() => (submitOpen = true)} />
<Banner {refresh} />
<!-- In a narrow window (ui.narrow) the file tree opens over the content, taking no room of its own. -->
<div class="layout" class:no-files={!ui.filesShown || ui.narrow} style:--files-w={ui.filesWidth ? `${ui.filesWidth}px` : null}>
  {#if ui.filesOpen}
    <Sidebar overlay={ui.narrow} />
    {#if !ui.narrow}<Resizer />{/if}
  {/if}
  <!-- The diff (or snapshot) and the chat. The chat sits beside the diff only where that leaves the
       diff enough room, which ChatPanel asks of this box's width (a container query): it is the
       window less the file tree, whatever the tree's width. -->
  <div class="work">
    <!-- Busy while the view shown is loading: for assistive tech, and for tests to wait on. -->
    <main aria-busy={ui.display === 'diff' ? diff.loading : snap.loadingTree || snap.loadingFile}>
      {#if ui.display === 'diff'}
        <DiffPane />
      {:else}
        <SnapshotPane />
      {/if}
    </main>
    {#if ui.chatOpen}
      <ChatPanel />
    {/if}
  </div>
</div>
<SubmitDialog bind:open={submitOpen} />

<style>
  .layout { display: flex; align-items: flex-start; }
  /* A query container is also a containing block for fixed-position descendants and a stacking
     context: nothing in it is fixed, and its z-indexes (sticky file headers, the chat over them)
     only order its own contents, all below the header and the file tree. */
  .work { flex: 1; min-width: 0; display: flex; align-items: flex-start; container: work / inline-size; }
  main { flex: 1; min-width: 0; padding: 16px 20px 96px 8px; }
  .no-files main { padding-left: 20px; }
</style>
