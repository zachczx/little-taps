<script>
  import Icon from './Icon.svelte';
  import { isPicture, isVideo, photoURL } from './bridge.js';
  import { shortDate } from './dates.js';
  import { byDay, countNew, isPage, nameOf } from './unseen.js';

  // The new photos in the save folder, in a strip above the calendar, by day. photos
  // are paths inside folder, and unseen holds the names of those not looked at yet,
  // which have a dot. live means a run is adding to them; the strip then holds still
  // while it is pointed at. onView gets the ones still there and the place of the one
  // to open. onOpenFile gets the path of a video or document, which the viewer cannot show.
  let {
    folder,
    photos,
    unseen,
    live = false,
    onView = () => {},
    onOpenFile = () => {},
    onOpenFolder = () => {},
    onDay = () => {},
    onClose = () => {}
  } = $props();

  // A photo that does not load is left out.
  let gone = $state({});
  let there = $derived(photos.filter((path) => !gone[path]));
  let pictures = $derived(there.filter(isPicture));

  function open(path) {
    if (isPicture(path)) onView(pictures, pictures.indexOf(path));
    else onOpenFile(path);
  }

  // A long run saves hundreds, and the viewer steps through them all.
  const most = 40;
  let held = $state.raw(null);
  let shown = $derived((live && held ? held : there).slice(0, most));

  // "Tue 22 Dec sign-in", "Tue 22 Dec 13:31, photo 3" for an activity, or
  // "Tue 22 Dec 13:31, Medicine Form.pdf" for a document from the chat.
  function named(path) {
    const file = nameOf(path);
    const sent = /^(\d{4}-\d{2}-\d{2})_(\d{2})(\d{2})\d{2}_\d+_(.+)$/.exec(file);
    if (sent) {
      const what = isPage(path) ? 'page of an announcement' : sent[4];
      return `${shortDate(sent[1])} ${sent[2]}:${sent[3]}, ${what}`;
    }
    const [, date, hour, minute, side] =
      /^(\d{4}-\d{2}-\d{2})_(\d{2})(\d{2})\d*_(sign-in|sign-out|post|\d+)(?:-\d+)?\./.exec(file) ??
      [];
    if (!date) return file;
    if (side === 'post') return `${shortDate(date)} ${hour}:${minute}, post`;
    return /^\d+$/.test(side)
      ? `${shortDate(date)} ${hour}:${minute}, ${isVideo(path) ? 'video' : 'photo'} ${Number(side)}`
      : `${shortDate(date)} ${side}`;
  }

  function label(path) {
    return `${named(path)}${unseen.has(nameOf(path)) ? ', not seen yet' : ''}`;
  }
</script>

{#if there.length}
  <section class="new-photos" aria-labelledby="new-photos-heading">
    <div class="new-photos-head">
      <h3 id="new-photos-heading">{countNew(there)}</h3>
      {#if pictures.length}
        <button class="link-button" type="button" onclick={() => onView(pictures, 0)}>
          View all
        </button>
      {/if}
      <button class="link-button" type="button" onclick={onOpenFolder}>Open folder</button>
      <button
        class="icon-button"
        type="button"
        onclick={onClose}
        aria-label="Mark all as seen and hide"
        title="Mark all as seen and hide"
      >
        <Icon name="close" size={18} />
      </button>
    </div>
    <div
      class="new-photos-strip"
      role="presentation"
      onpointerenter={() => (held = there)}
      onpointerleave={() => (held = null)}
    >
      {#each byDay(shown) as day (day.date)}
        <div class="new-photos-day" role="group" aria-label={shortDate(day.date)}>
          <button
            class="link-button"
            type="button"
            title="Show this day"
            onclick={() => onDay(day.date)}
          >
            {shortDate(day.date)}
          </button>
          <div>
            {#each day.files as path (path)}
              <button
                class="new-photo"
                type="button"
                onclick={() => open(path)}
                title={named(path)}
                aria-label={label(path)}
              >
                {#if isVideo(path)}
                  <Icon name="play" size={24} />
                {:else if !isPicture(path)}
                  <Icon name="document" size={24} />
                  <span class="file-type">{path.split('.').pop()}</span>
                {:else}
                  <img
                    src={photoURL('thumb', folder, path, 160)}
                    alt=""
                    loading="lazy"
                    decoding="async"
                    draggable="false"
                    onerror={() => (gone[path] = true)}
                  />
                {/if}
                {#if unseen.has(nameOf(path))}<span class="new-dot"></span>{/if}
              </button>
            {/each}
          </div>
        </div>
      {/each}
      {#if there.length > most}
        <button class="new-photo more" type="button" onclick={() => open(there[most])}>
          {there.length - most} more
        </button>
      {/if}
    </div>
  </section>
{/if}
