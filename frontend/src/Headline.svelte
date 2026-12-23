<script>
  import Icon from './Icon.svelte';
  import { dayMonth, shortDate } from './dates.js';
  import { countActivity, countChat } from './stock.js';

  // The top of the centre pane: what is left to save, and the one button that
  // saves it. action is 'gaps', 'today' or '' for what that button would save, and
  // leads says whether it is the window's one strong button. postCounts counts the
  // saved posts beside the photos.
  let {
    mode,
    stock,
    gaps,
    action = '',
    leads = false,
    busy = false,
    ready = false,
    postCounts = false,
    onSave = () => {},
    onJump = () => {}
  } = $props();

  let activity = $derived(stock.activity ?? []);
  let counts = $derived(
    mode === 'messages' ? countChat(activity) : countActivity(activity, postCounts)
  );

  let title = $derived.by(() => {
    if (mode !== 'attendance') {
      return activity.length
        ? `Saved up to ${dayMonth(activity[activity.length - 1].date)}`
        : 'Nothing saved yet';
    }
    if (gaps.count) return gaps.count === 1 ? 'day to save' : 'days to save';
    if (!stock.attendance.length) return 'Nothing saved yet';
    return gaps.todayOpen ? 'Today to save' : 'All caught up';
  });
  let settled = $derived(mode === 'attendance' && !gaps.count && stock.attendance.length > 0);

  let links = $derived(
    mode === 'attendance'
      ? [
          { kind: 'missing', text: `${gaps.missing.length} not saved` },
          { kind: 'half', text: `${gaps.half.length} half saved` },
          { kind: 'noted', text: `${gaps.noted.length} noted`, aside: true }
        ].filter((link) => gaps[link.kind].length)
      : []
  );
</script>

<div class="headline">
  {#if gaps.count || settled}
    <span
      class={['headline-badge', { settled, today: settled && gaps.todayOpen }]}
      aria-hidden="true"
    >
      {#if settled}<Icon name="check" size={28} />{:else}{gaps.count}{/if}
    </span>
  {/if}
  <div class="headline-text">
    <h2 id="stock-heading">
      {#if gaps.count}<span class="visually-hidden">{gaps.count}</span>{/if}
      {title}
    </h2>
    {#if links.length}
      <div class="headline-links">
        {#each links as link (link.kind)}
          <button
            class={['link-button', { aside: link.aside }]}
            type="button"
            onclick={() => onJump(link.kind)}
            title={link.aside
              ? 'A note says the app has no photo, so nothing is left to do. Show the next one'
              : 'Show the next of these days'}
          >
            {link.text}
          </button>
        {/each}
      </div>
    {:else if mode !== 'attendance' && activity.length}
      <p>
        {#if counts.items}{counts.items} on {counts.days}{:else}Messages of {counts.days}{/if}
      </p>
    {:else if title === 'Nothing saved yet'}
      <p>Choose where to start in Run options.</p>
    {/if}
  </div>
  {#if action && !busy}
    <div class="headline-action">
      <button
        class={['button', leads ? 'primary' : 'secondary']}
        type="button"
        disabled={!ready}
        onclick={onSave}
        aria-describedby={action === 'gaps' ? 'headline-reach' : undefined}
      >
        <Icon name="play" size={20} />
        {action === 'gaps' ? 'Save missing days' : 'Save today'}
      </button>
      <span class="headline-note">
        {#if action === 'gaps'}
          <span id="headline-reach">Back to {shortDate(gaps.target)}</span>
        {/if}
        {#if leads && ready}<kbd>Ctrl+Enter</kbd>{/if}
      </span>
    </div>
  {:else if gaps.count && gaps.pastYear && !busy}
    <!-- The app opens on today, which is outside this folder. -->
    <p class="headline-past">
      This folder is for {stock.year}. Open 31 Dec in the app, then set Go back to as {shortDate(
        gaps.target
      )}.
    </p>
  {/if}
</div>
