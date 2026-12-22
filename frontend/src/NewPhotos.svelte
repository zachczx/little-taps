<script>
  import Icon from './Icon.svelte';
  import { photoURL } from './bridge.js';
  import { shortDate } from './dates.js';

  // The photos the last run saved, in a strip above the calendar. photos are paths
  // inside folder; onView gets the ones still there and the place of the one to open.
  let { folder, photos, onView = () => {}, onOpenFolder = () => {}, onClose = () => {} } = $props();

  // A photo deleted or moved since the run does not load, and is left out.
  let gone = $state({});
  let there = $derived(photos.filter((path) => !gone[path]));

  // A long run saves hundreds, and the viewer steps through them all.
  const most = 40;
  let shown = $derived(there.slice(0, most));

  // "Tue 22 Dec sign-in", or "Tue 22 Dec, photo 3" for an activity, from its name.
  function named(path) {
    const file = path.split('/').pop();
    const [, date, side] = /^(\d{4}-\d{2}-\d{2})_\d+_(sign-in|sign-out|\d+)\./.exec(file) ?? [];
    if (!date) return file;
    return /^\d+$/.test(side)
      ? `${shortDate(date)}, photo ${Number(side)}`
      : `${shortDate(date)} ${side}`;
  }
</script>

{#if there.length}
  <section class="new-photos" aria-labelledby="new-photos-heading">
    <div class="new-photos-head">
      <h3 id="new-photos-heading">{there.length} new photo{there.length === 1 ? '' : 's'}</h3>
      <button class="link-button" type="button" onclick={() => onView(there, 0)}>View all</button>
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
        <button type="button" onclick={() => onView(there, index)} title={named(path)}>
          <img
            src={photoURL('thumb', folder, path, 160)}
            alt={named(path)}
            loading="lazy"
            decoding="async"
            draggable="false"
            onerror={() => (gone[path] = true)}
          />
        </button>
      {/each}
      {#if there.length > most}
        <button class="more" type="button" onclick={() => onView(there, most)}>
          {there.length - most} more
        </button>
      {/if}
    </div>
  </section>
{/if}
