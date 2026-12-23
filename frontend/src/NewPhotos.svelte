<script>
  import Icon from './Icon.svelte';
  import { isVideo, photoURL } from './bridge.js';
  import { shortDate } from './dates.js';
  import { byDay, countNew, nameOf } from './unseen.js';

  // The new photos in the save folder, in a strip above the calendar, by day. photos
  // are paths inside folder, and unseen holds the names of those not looked at yet,
  // which have a dot. live means a run is adding to them; the strip then holds still
  // while it is pointed at. onView gets the ones still there and the place of the one
  // to open. onOpenVideo gets the path of a video, which the viewer cannot show.
  let {
    folder,
    photos,
    unseen,
    live = false,
    onView = () => {},
    onOpenVideo = () => {},
    onOpenFolder = () => {},
    onDay = () => {},
    onClose = () => {}
  } = $props();

  // A photo that does not load is left out.
  let gone = $state({});
  let there = $derived(photos.filter((path) => !gone[path]));
  let pictures = $derived(there.filter((path) => !isVideo(path)));

  function open(path) {
    if (isVideo(path)) onOpenVideo(path);
    else onView(pictures, pictures.indexOf(path));
  }

  // A long run saves hundreds, and the viewer steps through them all.
  const most = 40;
  let held = $state.raw(null);
  let shown = $derived((live && held ? held : there).slice(0, most));

  // "Tue 22 Dec sign-in", or "Tue 22 Dec 13:31, photo 3" for an activity.
  function named(path) {
    const file = nameOf(path);
    const [, date, hour, minute, side] =
      /^(\d{4}-\d{2}-\d{2})_(\d{2})(\d{2})\d*_(sign-in|sign-out|post|\d+)(?:-\d+)?\./.exec(file) ??
      [];
    if (!date) return file;
    if (side === 'post') return `${shortDate(date)} ${hour}:${minute}, picture of the post`;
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
