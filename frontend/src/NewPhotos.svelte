<script>
  import Icon from './Icon.svelte';
  import { photoURL } from './bridge.js';
  import { shortDate } from './dates.js';

  // The photos the last run saved, in a strip above the calendar. photos are paths
  // inside folder; onView opens one of them, by its place in the list.
  let { folder, photos, onView = () => {}, onOpenFolder = () => {}, onClose = () => {} } = $props();

  // A long run saves hundreds, and the viewer steps through them all.
  const most = 40;
  let shown = $derived(photos.slice(0, most));

  // "Tue 22 Dec sign-in" or "Tue 22 Dec, 11:05", from the file's name.
  function named(path) {
    const file = path.split('/').pop();
    const [, date, clock, side] =
      /^(\d{4}-\d{2}-\d{2})_(\d{4})\d*_(sign-in|sign-out)?/.exec(file) ?? [];
    if (!date) return file;
    return side
      ? `${shortDate(date)} ${side}`
      : `${shortDate(date)}, ${clock.slice(0, 2)}:${clock.slice(2)}`;
  }
</script>

<section class="new-photos" aria-labelledby="new-photos-heading">
  <div class="new-photos-head">
    <h3 id="new-photos-heading">{photos.length} new photo{photos.length === 1 ? '' : 's'}</h3>
    <button class="link-button" type="button" onclick={() => onView(0)}>View all</button>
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
      <button type="button" onclick={() => onView(index)} title={named(path)}>
        <img
          src={photoURL('thumb', folder, path, 160)}
          alt={named(path)}
          loading="lazy"
          decoding="async"
          draggable="false"
        />
      </button>
    {/each}
    {#if photos.length > most}
      <button class="more" type="button" onclick={() => onView(most)}>
        {photos.length - most} more
      </button>
    {/if}
  </div>
</section>
