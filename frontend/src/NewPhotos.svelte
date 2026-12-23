<script>
  import Icon from './Icon.svelte';
  import { isVideo, photoURL } from './bridge.js';
  import { shortDate } from './dates.js';

  // The photos the last run saved, in a strip above the calendar. photos are paths
  // inside folder; onView gets the ones still there and the place of the one to open.
  // onOpenVideo gets the path of a video, which the viewer cannot show.
  let {
    folder,
    photos,
    onView = () => {},
    onOpenVideo = () => {},
    onOpenFolder = () => {},
    onClose = () => {}
  } = $props();

  // A photo deleted or moved since the run does not load, and is left out.
  let gone = $state({});
  let there = $derived(photos.filter((path) => !gone[path]));

  let pictures = $derived(there.filter((path) => !isVideo(path)));
  let videoCount = $derived(there.length - pictures.length);
  let heading = $derived(
    [
      [pictures.length, 'photo'],
      [videoCount, 'video']
    ]
      .filter(([count]) => count)
      .map(([count, what]) => `${count} new ${what}${count === 1 ? '' : 's'}`)
      .join(', ')
  );

  function open(path) {
    if (isVideo(path)) onOpenVideo(path);
    else onView(pictures, pictures.indexOf(path));
  }

  // A long run saves hundreds, and the viewer steps through them all.
  const most = 40;
  let shown = $derived(there.slice(0, most));

  // "Tue 22 Dec sign-in", or "Tue 22 Dec, photo 3 of 30" for an activity, whose own
  // numbers start again for each post.
  function named(path, index) {
    const file = path.split('/').pop();
    const [, date, side] = /^(\d{4}-\d{2}-\d{2})_\d+_(sign-in|sign-out|\d+)\./.exec(file) ?? [];
    if (!date) return file;
    return /^\d+$/.test(side)
      ? `${shortDate(date)}, photo ${index + 1} of ${there.length}`
      : `${shortDate(date)} ${side}`;
  }
</script>

{#if there.length}
  <section class="new-photos" aria-labelledby="new-photos-heading">
    <div class="new-photos-head">
      <h3 id="new-photos-heading">{heading}</h3>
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
        aria-label="Hide the new photos"
        title="Hide"
      >
        <Icon name="close" size={18} />
      </button>
    </div>
    <div class="new-photos-strip">
      {#each shown as path, index (path)}
        <button
          type="button"
          onclick={() => open(path)}
          title={named(path, index)}
          aria-label={isVideo(path) ? `${named(path, index)}, a video` : undefined}
        >
          {#if isVideo(path)}
            <Icon name="play" size={24} />
          {:else}
            <img
              src={photoURL('thumb', folder, path, 160)}
              alt={named(path, index)}
              loading="lazy"
              decoding="async"
              draggable="false"
              onerror={() => (gone[path] = true)}
            />
          {/if}
        </button>
      {/each}
      {#if there.length > most}
        <button class="more" type="button" onclick={() => open(there[most])}>
          {there.length - most} more
        </button>
      {/if}
    </div>
  </section>
{/if}
