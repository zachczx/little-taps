<script>
  import { callGo } from './bridge.js';

  // The details of one stocktake date, shown in the side pane: its photos,
  // its no-photo notes, and actions on them. record is the attendance day or
  // activity day from the stocktake, or null when nothing is saved for date.
  let {
    mode,
    folder,
    date,
    record = null,
    holiday = '',
    busy = false,
    onPickDate = () => {},
    onOpenPath = () => {},
    onChanged = () => {},
    onClose = () => {}
  } = $props();

  // Activity days can hold hundreds of photos; previews are full-size files,
  // so only the first few are loaded.
  const shownThumbs = 8;

  let previews = $state({}); // relPath -> { src, error }
  let deleting = $state('');
  let note = $state('');
  let previewFolder = '';

  let label = $derived(
    new Date(`${date}T00:00:00`).toLocaleDateString([], {
      weekday: 'long',
      day: 'numeric',
      month: 'long',
      year: 'numeric'
    })
  );

  let photoFiles = $derived.by(() => {
    if (!record) return [];
    if (mode === 'activity') return (record.files ?? []).slice(0, shownThumbs);
    return [record.signIn, record.signOut]
      .filter((entry) => entry?.status === 'photo' && entry.file)
      .map((entry) => entry.file);
  });

  $effect(() => {
    void date;
    note = '';
  });

  $effect(() => {
    const target = folder.trim();
    if (target !== previewFolder) {
      previewFolder = target;
      previews = {};
    }
    for (const file of photoFiles) ensurePreview(target, file);
  });

  async function ensurePreview(target, relPath) {
    if (!target || previews[relPath]) return;
    previews = { ...previews, [relPath]: { src: '', error: '' } };
    try {
      const src = await callGo('ReadPhotoPreview', target, relPath);
      previews = { ...previews, [relPath]: { src, error: '' } };
    } catch (err) {
      previews = { ...previews, [relPath]: { src: '', error: String(err) } };
    }
  }

  function fullFilePath(relPath) {
    const base = folder.trim().replace(/[\\/]+$/, '');
    return `${base}\\${relPath.replaceAll('/', '\\')}`;
  }

  async function reveal(relPath) {
    try {
      await callGo('RevealInExplorer', folder.trim(), relPath);
    } catch (err) {
      note = String(err);
    }
  }

  async function deleteNote(relPath) {
    if (busy || deleting) return;
    deleting = relPath;
    note = '';
    try {
      await callGo('DeleteNoPhotoNote', folder.trim(), relPath);
      note = 'Deleted the no-photo note. The next run will try this photo again.';
      onChanged();
    } catch (err) {
      note = String(err);
    } finally {
      deleting = '';
    }
  }

  function useForRun() {
    onPickDate(date);
    note = mode === 'attendance' ? `Stop date set to ${date}.` : `Photo date set to ${date}.`;
  }
</script>

<div class="day-inspector" role="region" aria-labelledby="inspector-title">
  <div class="inspector-head">
    <div>
      <h2 id="inspector-title">{label}</h2>
      {#if holiday}<span class="inspector-badge">{holiday}</span>{/if}
    </div>
    <button class="icon-button" type="button" onclick={onClose} aria-label="Close day details">
      <svg viewBox="0 0 20 20" width="14" height="14" aria-hidden="true">
        <path
          d="M5 5l10 10M15 5L5 15"
          stroke="currentColor"
          stroke-width="1.8"
          stroke-linecap="round"
        />
      </svg>
    </button>
  </div>

  <div class="inspector-actions">
    <button class="button secondary compact" type="button" disabled={busy} onclick={useForRun}>
      {mode === 'attendance' ? 'Use as stop date' : 'Use as photo date'}
    </button>
    {#if busy}<span class="help">Available when the run ends.</span>{/if}
  </div>

  {#if mode === 'attendance'}
    <div class="inspector-sides">
      {#each [{ title: 'Sign-in', entry: record?.signIn }, { title: 'Sign-out', entry: record?.signOut }] as slot (slot.title)}
        <div class="inspector-slot">
          <div class="slot-head">
            <strong>{slot.title}</strong>
            {#if slot.entry}<span class="slot-time">{slot.entry.time}</span>{/if}
          </div>

          {#if !slot.entry}
            <p class="slot-empty">Nothing saved</p>
          {:else if slot.entry.status === 'photo'}
            <button
              class="thumb-button"
              type="button"
              title="Open photo"
              onclick={() => onOpenPath(fullFilePath(slot.entry.file))}
            >
              {#if previews[slot.entry.file]?.src}
                <img src={previews[slot.entry.file].src} alt={`${slot.title} photo for ${date}`} />
              {:else if previews[slot.entry.file]?.error}
                <span class="thumb-fallback">Preview unavailable</span>
              {:else}
                <span class="thumb-fallback">Loading…</span>
              {/if}
            </button>
            <div class="slot-meta">
              <span class="path-text" title={slot.entry.file}>{slot.entry.file}</span>
              <div class="slot-links">
                <button
                  class="link-button"
                  type="button"
                  onclick={() => onOpenPath(fullFilePath(slot.entry.file))}
                >
                  Open
                </button>
                <button class="link-button" type="button" onclick={() => reveal(slot.entry.file)}>
                  Reveal
                </button>
              </div>
            </div>
          {:else}
            <div class="slot-missing-card">
              <span class="slot-missing-label">No photo noted</span>
              <span class="path-text" title={slot.entry.file}>{slot.entry.file}</span>
              <div class="slot-links">
                <button
                  class="button secondary compact"
                  type="button"
                  disabled={busy || deleting === slot.entry.file}
                  onclick={() => deleteNote(slot.entry.file)}
                >
                  {deleting === slot.entry.file ? 'Deleting…' : 'Delete note to retry'}
                </button>
                <button class="link-button" type="button" onclick={() => reveal(slot.entry.file)}>
                  Reveal
                </button>
              </div>
            </div>
          {/if}
        </div>
      {/each}
    </div>
  {:else if record?.files?.length}
    <p class="help">
      {record.photos} photo{record.photos === 1 ? '' : 's'} saved for this date.
    </p>
    <div class="activity-thumbs">
      {#each photoFiles as file (file)}
        <button
          class="activity-thumb"
          type="button"
          title={file}
          onclick={() => onOpenPath(fullFilePath(file))}
        >
          {#if previews[file]?.src}
            <img src={previews[file].src} alt={file} />
          {:else}
            <span class="thumb-fallback">{previews[file]?.error ? '—' : '…'}</span>
          {/if}
        </button>
      {/each}
      {#if record.files.length > shownThumbs}
        <button
          class="activity-thumb more"
          type="button"
          onclick={() => reveal(record.files[shownThumbs])}
        >
          +{record.files.length - shownThumbs} more
        </button>
      {/if}
    </div>
    <div class="slot-links">
      <button class="link-button" type="button" onclick={() => reveal(record.files[0])}>
        Reveal in Explorer
      </button>
    </div>
  {:else}
    <p class="slot-empty">No activity photos saved for this date.</p>
  {/if}

  {#if note}<p class="stock-note" role="status">{note}</p>{/if}
</div>
