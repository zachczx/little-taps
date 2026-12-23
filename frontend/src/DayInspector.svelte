<script>
  import Icon from './Icon.svelte';
  import { callGo, isVideo, photoURL } from './bridge.js';
  import { longDate, shortDate } from './dates.js';
  import { useContextMenu } from './menu.js';

  // The details of one stocktake date, shown in the side pane: its photos,
  // its no-photo notes, and actions on them. record is the attendance day or
  // activity day from the stocktake, or null when nothing is saved for date. isNew
  // says whether a photo had not been looked at before this day was opened.
  let {
    mode,
    folder,
    date,
    record = null,
    holiday = '',
    busy = false,
    isNew = () => false,
    onPickDate = () => {},
    onOpenPath = () => {},
    onView = () => {},
    onCopy = () => {},
    onChanged = () => {},
    onClose = () => {}
  } = $props();

  const openMenu = useContextMenu();
  let deleting = $state('');
  let note = $state('');
  let failed = $state({}); // relPath -> true when its thumbnail did not load

  let photos = $derived.by(() => {
    if (!record) return [];
    if (mode === 'activity') return record.files ?? [];
    return [record.signIn, record.signOut]
      .filter((entry) => entry?.status === 'photo' && entry.file)
      .map((entry) => entry.file);
  });

  // Pictures of the day's posts as the app showed them, for the teacher's text.
  let posts = $derived(mode === 'activity' ? (record?.posts ?? []) : []);

  let videoCount = $derived(photos.filter(isVideo).length);

  // "3 photos, 1 video".
  let countText = $derived(
    [
      [photos.length - videoCount, 'photo'],
      [videoCount, 'video']
    ]
      .filter(([count]) => count)
      .map(([count, what]) => `${count} ${what}${count === 1 ? '' : 's'}`)
      .join(', ')
  );

  // The first to last photo time of an activity day, such as "11:00 to 16:45".
  let span = $derived.by(() => {
    const clocks = photos
      .map((file) => photoTime(file)?.slice(0, 5))
      .filter(Boolean)
      .sort();
    const [first, last] = [clocks[0], clocks[clocks.length - 1]];
    return first === last ? (first ?? '') : `${first} to ${last}`;
  });

  $effect(() => {
    void date;
    note = '';
    failed = {};
  });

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
    note =
      mode === 'attendance'
        ? `The next run goes back to ${shortDate(date)}.`
        : `Run date set to ${shortDate(date)}.`;
  }

  // The photo viewer steps through the photos; a video opens in the default app.
  function view(relPath) {
    if (isVideo(relPath)) {
      onOpenPath(fullFilePath(relPath));
      return;
    }
    const pictures = posts.includes(relPath) ? posts : photos.filter((path) => !isVideo(path));
    onView(pictures, Math.max(0, pictures.indexOf(relPath)));
  }

  function photoMenu(event, relPath) {
    openMenu(event, [
      ...(isVideo(relPath) ? [] : [{ label: 'View', action: () => view(relPath) }]),
      { label: 'Open in the default app', action: () => onOpenPath(fullFilePath(relPath)) },
      { label: 'Reveal in Explorer', action: () => reveal(relPath) },
      { label: 'Copy path', action: () => onCopy(fullFilePath(relPath)) }
    ]);
  }

  function noteMenu(event, relPath) {
    openMenu(event, [
      { label: 'Delete note to retry', action: () => deleteNote(relPath), disabled: busy },
      { label: 'Reveal in Explorer', action: () => reveal(relPath) },
      { label: 'Copy path', action: () => onCopy(fullFilePath(relPath)) }
    ]);
  }

  // "11:00:05" for an activity photo named 2026-03-14_110005_003.jpg, or ''.
  function photoTime(file) {
    const match = /_(\d{2})(\d{2})(\d{2})_(?:\d+|post(?:-\d+)?)\.[a-z0-9]+$/i.exec(file);
    return match ? match.slice(1).join(':') : '';
  }

  // "11:00:05 · 3": a photo's time and its number on the day.
  function photoBadge(file, index) {
    const time = photoTime(file);
    if (!time) return String(index + 1);
    return `${time} · ${Number(/_(\d+)\.[a-z0-9]+$/i.exec(file)[1])}`;
  }
</script>

{#snippet thumb(relPath, alt, width, cls, badge = '')}
  <button
    class={cls}
    type="button"
    title={relPath}
    onclick={() => view(relPath)}
    oncontextmenu={(event) => photoMenu(event, relPath)}
  >
    {#if isVideo(relPath)}
      <span class="thumb-fallback video"><Icon name="play" size={28} />Video</span>
    {:else if failed[relPath]}
      <span class="thumb-fallback">Preview unavailable</span>
    {:else}
      <img
        src={photoURL('thumb', folder, relPath, width)}
        {alt}
        loading="lazy"
        decoding="async"
        onerror={() => (failed = { ...failed, [relPath]: true })}
      />
    {/if}
    {#if isNew(relPath)}<span class="new-badge">New</span>{/if}
    {#if badge}<span class="thumb-badge">{badge}</span>{/if}
  </button>
{/snippet}

{#snippet postPictures()}
  {#if posts.length}
    <div class="inspector-actions">
      <p class="help">{posts.length} post{posts.length === 1 ? '' : 's'}, with the text</p>
    </div>
    <div class="activity-thumbs posts">
      {#each posts as file (file)}
        {@render thumb(
          file,
          `Post at ${photoTime(file).slice(0, 5)}`,
          360,
          'activity-thumb',
          photoTime(file).slice(0, 5)
        )}
      {/each}
    </div>
  {/if}
{/snippet}

{#snippet notSaved()}
  {#each record?.notSaved ?? [] as file (file)}
    <div class="inspector-actions">
      <p class="help" title={file}>A video could not be saved. The note says which and why.</p>
      <button class="link-button" type="button" onclick={() => onOpenPath(fullFilePath(file))}>
        Open note
      </button>
    </div>
  {/each}
{/snippet}

<div class="day-inspector" role="region" aria-labelledby="inspector-title">
  <div class="inspector-head">
    <div>
      <h2 id="inspector-title">{longDate(date)}</h2>
      {#if holiday}<span class="inspector-badge">{holiday}</span>{/if}
    </div>
    <button class="icon-button" type="button" onclick={onClose} aria-label="Close day details">
      <Icon name="close" size={18} />
    </button>
  </div>

  <div class="inspector-actions">
    <button class="button secondary compact" type="button" disabled={busy} onclick={useForRun}>
      {mode === 'attendance' ? 'Run back to this day' : 'Use as photo date'}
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
            {@render thumb(
              slot.entry.file,
              `${slot.title} photo for ${shortDate(date)}`,
              480,
              'thumb-button'
            )}
            <div class="slot-meta">
              <span class="path-text keep-end" title={slot.entry.file}>
                <bdi>{slot.entry.file}</bdi>
              </span>
              <div class="slot-links">
                <button class="link-button" type="button" onclick={() => view(slot.entry.file)}>
                  View
                </button>
                <button class="link-button" type="button" onclick={() => reveal(slot.entry.file)}>
                  Reveal
                </button>
              </div>
            </div>
          {:else}
            <div
              class="slot-missing-card"
              role="group"
              aria-label={`${slot.title}: no photo noted`}
              oncontextmenu={(event) => noteMenu(event, slot.entry.file)}
            >
              <span class="slot-missing-label">No photo</span>
              <span class="path-text keep-end" title={slot.entry.file}>
                <bdi>{slot.entry.file}</bdi>
              </span>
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
  {:else if photos.length}
    {@render postPictures()}
    <div class="inspector-actions">
      <p class="help">
        {countText}{span ? `, ${span}` : ''}
      </p>
      {#if photos.length > videoCount}
        <button
          class="link-button"
          type="button"
          onclick={() => view(photos.find((path) => !isVideo(path)))}
        >
          View all
        </button>
      {/if}
      <button class="link-button" type="button" onclick={() => reveal(photos[0])}>
        Reveal in Explorer
      </button>
    </div>
    {@render notSaved()}
    <div class="activity-thumbs">
      {#each photos as file, index (file)}
        {@render thumb(file, file, 240, 'activity-thumb', photoBadge(file, index))}
      {/each}
    </div>
  {:else}
    {@render postPictures()}
    <p class="slot-empty">No activity photos saved for this date.</p>
    {@render notSaved()}
  {/if}

  {#if note}<p class="stock-note" role="status">{note}</p>{/if}
</div>
