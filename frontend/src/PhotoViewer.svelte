<script>
  import { photoURL } from './bridge.js';
  import { useContextMenu } from './menu.js';

  // A full-window viewer for saved photos. photos are paths inside folder;
  // index is the one shown. Arrow keys step through them, Escape closes.
  let {
    folder,
    photos = [],
    index = $bindable(0),
    onReveal = () => {},
    onOpen = () => {},
    onCopyPath = () => {},
    onClose = () => {}
  } = $props();

  const openMenu = useContextMenu();
  let closeButton = $state(null);

  let path = $derived(photos[index] ?? '');
  let name = $derived(path.split('/').pop());

  $effect(() => {
    closeButton?.focus();
  });

  // Load the neighbours too, so stepping through feels immediate.
  let neighbours = $derived(
    [index - 1, index + 1].filter((i) => i >= 0 && i < photos.length).map((i) => photos[i])
  );

  function step(by) {
    if (!photos.length) return;
    index = (index + by + photos.length) % photos.length;
  }

  function handleKeydown(event) {
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
      event.preventDefault();
      step(1);
    } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
      event.preventDefault();
      step(-1);
    } else if (event.key === 'Home') {
      event.preventDefault();
      index = 0;
    } else if (event.key === 'End') {
      event.preventDefault();
      index = photos.length - 1;
    } else if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      onClose();
    }
  }

  function showMenu(event) {
    openMenu(event, [
      { label: 'Open in the default app', action: () => onOpen(path) },
      { label: 'Reveal in Explorer', action: () => onReveal(path) },
      { label: 'Copy path', action: () => onCopyPath(path) }
    ]);
  }
</script>

<div
  class="viewer"
  role="dialog"
  aria-modal="true"
  aria-label={`Photo ${index + 1} of ${photos.length}`}
  tabindex="-1"
  onkeydown={handleKeydown}
>
  <div class="viewer-bar">
    <span class="viewer-count">{index + 1} / {photos.length}</span>
    <span class="path-text viewer-name" title={path}>{name}</span>
    <div class="viewer-actions">
      <button class="link-button" type="button" onclick={() => onOpen(path)}>Open</button>
      <button class="link-button" type="button" onclick={() => onReveal(path)}>Reveal</button>
      <button
        class="icon-button"
        type="button"
        bind:this={closeButton}
        onclick={onClose}
        aria-label="Close the photo viewer"
        title="Close (Esc)"
      >
        <svg viewBox="0 0 20 20" width="16" height="16" aria-hidden="true">
          <path
            d="M5 5l10 10M15 5L5 15"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
          />
        </svg>
      </button>
    </div>
  </div>

  <div class="viewer-stage">
    {#if photos.length > 1}
      <button
        class="viewer-step"
        type="button"
        onclick={() => step(-1)}
        aria-label="Previous photo"
      >
        <svg viewBox="0 0 20 20" width="20" height="20" aria-hidden="true">
          <path
            d="M12.5 4.5L7 10l5.5 5.5"
            fill="none"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
      </button>
    {/if}
    {#key path}
      <img src={photoURL('photo', folder, path)} alt={name} oncontextmenu={showMenu} />
    {/key}
    {#if photos.length > 1}
      <button class="viewer-step" type="button" onclick={() => step(1)} aria-label="Next photo">
        <svg viewBox="0 0 20 20" width="20" height="20" aria-hidden="true">
          <path
            d="M7.5 4.5L13 10l-5.5 5.5"
            fill="none"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
      </button>
    {/if}
  </div>
  <p class="viewer-hint">← → to step through · Esc to close</p>

  <div class="viewer-preload" aria-hidden="true">
    {#each neighbours as next (next)}
      <img src={photoURL('photo', folder, next)} alt="" />
    {/each}
  </div>
</div>
