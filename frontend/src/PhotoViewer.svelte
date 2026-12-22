<script>
  import { callGo, photoURL } from './bridge.js';
  import { humaniseDates } from './dates.js';
  import { useContextMenu } from './menu.js';

  // The one full-window image viewer. Saved photos come as photos, paths
  // inside folder; device screenshots come as sources, { src, label,
  // overlay? } with a data URL, where overlay { width, height, targets } marks
  // the labelled points a run taps. Arrow keys step, the wheel zooms at the pointer, a double-click
  // toggles fit and 100%, dragging pans, and Escape closes.
  let {
    folder = '',
    photos = [],
    sources = [],
    index = $bindable(0),
    onReveal = () => {},
    onOpen = () => {},
    onCopyPath = () => {},
    onClose = () => {}
  } = $props();

  const openMenu = useContextMenu();
  const maxScale = 8;
  let nameEl = $state(null);
  let stage = $state(null);
  let stageWidth = $state(0);
  let stageHeight = $state(0);
  let natural = $state({ width: 0, height: 0 });
  // scale 0 means fit to the stage; otherwise pixels per image pixel.
  let scale = $state(0);
  let offset = $state({ x: 0, y: 0 });
  let dragging = $state(false);
  let info = $state(null);

  let isScreenshot = $derived(sources.length > 0);
  let count = $derived(isScreenshot ? sources.length : photos.length);
  let path = $derived(isScreenshot ? '' : (photos[index] ?? ''));
  let src = $derived(
    isScreenshot ? (sources[index]?.src ?? '') : path ? photoURL('photo', folder, path) : ''
  );
  let overlay = $derived(isScreenshot ? (sources[index]?.overlay ?? null) : null);
  let name = $derived(
    isScreenshot ? (sources[index]?.label ?? 'Screenshot') : path.split('/').pop()
  );

  let fitScale = $derived(
    natural.width && stageWidth && stageHeight
      ? Math.min(1, stageWidth / natural.width, stageHeight / natural.height)
      : 1
  );
  let shown = $derived(scale || fitScale);
  let percent = $derived(Math.round(shown * 100));
  let zoomed = $derived(shown > fitScale + 0.001);

  // Where the image sits: centred on an axis it does not fill, otherwise
  // clamped so an edge never pulls inside the stage.
  let position = $derived.by(() => {
    const width = natural.width * shown;
    const height = natural.height * shown;
    const clampAxis = (value, size, room) =>
      size <= room ? (room - size) / 2 : Math.min(0, Math.max(room - size, value));
    return {
      x: clampAxis(offset.x, width, stageWidth),
      y: clampAxis(offset.y, height, stageHeight)
    };
  });

  $effect(() => {
    // The bar's name takes the focus, so no control opens with a ring around it.
    nameEl?.focus();
  });

  // Each new image starts fitted, with its file details loading beside it.
  $effect(() => {
    void src;
    scale = 0;
    offset = { x: 0, y: 0 };
    natural = { width: 0, height: 0 };
    info = null;
    if (!path) return;
    const wanted = path;
    callGo('PhotoInfo', folder.trim(), path)
      .then((next) => {
        if (wanted === path) info = next;
      })
      .catch(() => {});
  });

  let neighbours = $derived(
    isScreenshot
      ? []
      : [index - 1, index + 1].filter((i) => i >= 0 && i < photos.length).map((i) => photos[i])
  );

  function step(by) {
    if (count < 2) return;
    index = (index + by + count) % count;
  }

  // Zooms to next, keeping the image point under (x, y) in the stage still.
  function zoomTo(next, x = stageWidth / 2, y = stageHeight / 2) {
    const target = Math.min(maxScale, Math.max(fitScale, next));
    const from = position;
    const ratio = target / shown;
    offset = { x: x - (x - from.x) * ratio, y: y - (y - from.y) * ratio };
    scale = target <= fitScale + 0.001 ? 0 : target;
  }

  function stagePoint(event) {
    const rect = stage.getBoundingClientRect();
    return { x: event.clientX - rect.left, y: event.clientY - rect.top };
  }

  function handleWheel(event) {
    if (!natural.width) return;
    event.preventDefault();
    const { x, y } = stagePoint(event);
    zoomTo(shown * Math.exp(-event.deltaY * 0.0015), x, y);
  }

  function handleDoubleClick(event) {
    if (!natural.width) return;
    const { x, y } = stagePoint(event);
    zoomTo(zoomed ? fitScale : 1, x, y);
  }

  function startPan(event) {
    if (event.button !== 0 || !zoomed) return;
    event.preventDefault();
    const target = event.currentTarget;
    target.setPointerCapture(event.pointerId);
    dragging = true;
    const start = { x: event.clientX, y: event.clientY, from: position };
    const move = (moveEvent) => {
      offset = {
        x: start.from.x + moveEvent.clientX - start.x,
        y: start.from.y + moveEvent.clientY - start.y
      };
    };
    const end = () => {
      dragging = false;
      offset = position;
      target.removeEventListener('pointermove', move);
      target.removeEventListener('pointerup', end);
      target.removeEventListener('pointercancel', end);
    };
    target.addEventListener('pointermove', move);
    target.addEventListener('pointerup', end);
    target.addEventListener('pointercancel', end);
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
      index = count - 1;
    } else if (event.key === '0') {
      event.preventDefault();
      zoomTo(fitScale);
    } else if (event.key === '1') {
      event.preventDefault();
      zoomTo(1);
    } else if (event.key === '+' || event.key === '=') {
      event.preventDefault();
      zoomTo(shown * 1.25);
    } else if (event.key === '-') {
      event.preventDefault();
      zoomTo(shown / 1.25);
    } else if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      onClose();
    }
  }

  function showMenu(event) {
    if (isScreenshot) return;
    openMenu(event, [
      { label: 'Open in the default app', action: () => onOpen(path) },
      { label: 'Reveal in Explorer', action: () => onReveal(path) },
      { label: 'Copy path', action: () => onCopyPath(path) }
    ]);
  }

  function formatBytes(bytes) {
    if (bytes >= 1 << 20) return `${(bytes / (1 << 20)).toFixed(1)} MB`;
    return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  }
</script>

<div
  class="viewer"
  role="dialog"
  aria-modal="true"
  aria-label={`${isScreenshot ? 'Screenshot' : 'Photo'} ${index + 1} of ${count}`}
  tabindex="-1"
  onkeydown={handleKeydown}
>
  <div class="viewer-bar">
    {#if count > 1}<span class="viewer-count">{index + 1} / {count}</span>{/if}
    <span class="path-text viewer-name" title={path || name} tabindex="-1" bind:this={nameEl}>
      {name}
    </span>
    <div class="viewer-zoom" role="group" aria-label="Zoom">
      <button
        class="viewer-zoom-button"
        type="button"
        onclick={() => zoomTo(shown / 1.25)}
        disabled={!zoomed}
        aria-label="Zoom out"
        title="Zoom out (-)"
      >
        −
      </button>
      <button
        class="viewer-zoom-level"
        type="button"
        onclick={() => zoomTo(zoomed ? fitScale : 1)}
        title={zoomed ? 'Fit to window (0)' : 'Actual pixels (1)'}
      >
        {zoomed ? `${percent}%` : `Fit · ${percent}%`}
      </button>
      <button
        class="viewer-zoom-button"
        type="button"
        onclick={() => zoomTo(shown * 1.25)}
        disabled={shown >= maxScale}
        aria-label="Zoom in"
        title="Zoom in (+)"
      >
        +
      </button>
    </div>
    <div class="viewer-actions">
      {#if !isScreenshot}
        <button class="link-button" type="button" onclick={() => onOpen(path)}>Open</button>
        <button class="link-button" type="button" onclick={() => onReveal(path)}>Reveal</button>
      {/if}
      <button
        class="icon-button"
        type="button"
        onclick={onClose}
        aria-label="Close the viewer"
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

  <div class="viewer-body">
    {#if count > 1}
      <button class="viewer-step" type="button" onclick={() => step(-1)} aria-label="Previous">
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
    <div
      class={['viewer-stage', { zoomed, dragging }]}
      bind:this={stage}
      bind:clientWidth={stageWidth}
      bind:clientHeight={stageHeight}
      role="presentation"
      onwheel={handleWheel}
      ondblclick={handleDoubleClick}
      onpointerdown={startPan}
      oncontextmenu={showMenu}
    >
      {#key src}
        <img
          {src}
          alt={name}
          draggable="false"
          onload={(event) =>
            (natural = {
              width: event.currentTarget.naturalWidth,
              height: event.currentTarget.naturalHeight
            })}
          style:width={natural.width ? `${natural.width}px` : undefined}
          style:height={natural.height ? `${natural.height}px` : undefined}
          style:transform={`translate(${position.x}px, ${position.y}px) scale(${shown})`}
          style:visibility={natural.width ? 'visible' : 'hidden'}
        />
        {#if overlay?.targets?.length && natural.width}
          <svg
            class="viewer-overlay"
            viewBox={`0 0 ${overlay.width} ${overlay.height}`}
            preserveAspectRatio="none"
            aria-hidden="true"
            style:width={`${natural.width}px`}
            style:height={`${natural.height}px`}
            style:transform={`translate(${position.x}px, ${position.y}px) scale(${shown})`}
          >
            {#each overlay.targets as target (target.label)}
              <g class="tap-target" transform={`translate(${target.x} ${target.y})`}>
                <circle r="70" />
                <path d="M-110 0h70M40 0h70M0 -110v70M0 40v70" />
                <text class="tap-label" x="0" y="-130" text-anchor="middle">{target.label}</text>
              </g>
            {/each}
          </svg>
        {/if}
      {/key}
    </div>
    {#if count > 1}
      <button class="viewer-step" type="button" onclick={() => step(1)} aria-label="Next">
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

  <div class="viewer-footer">
    <span class="viewer-facts">
      {#if natural.width}<span>{natural.width} × {natural.height}</span>{/if}
      {#if info}
        <span>{formatBytes(info.bytes)}</span>
        <span>
          {info.captured
            ? `Captured ${humaniseDates(info.captured)} SGT`
            : 'No capture date in the photo'}
        </span>
      {/if}
    </span>
    <span class="viewer-hint">
      {count > 1 ? '← → step · ' : ''}Wheel or + − zoom · Double-click 100% · Drag to pan · Esc
      close
    </span>
  </div>

  <div class="viewer-preload" aria-hidden="true">
    {#each neighbours as next (next)}
      <img src={photoURL('photo', folder, next)} alt="" />
    {/each}
  </div>
</div>
