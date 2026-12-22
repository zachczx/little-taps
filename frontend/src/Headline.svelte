<script>
  import Icon from './Icon.svelte';
  import { dayMonth, shortDate } from './dates.js';

  // The top of the centre pane: what is left to save, and the one button that
  // saves it. action is 'gaps', 'today' or '' for what that button would save, and
  // leads says whether it is the window's one strong button.
  let {
    mode,
    stock,
    gaps,
    action = '',
    leads = false,
    busy = false,
    ready = false,
    onSave = () => {},
    onJump = () => {}
  } = $props();

  let activity = $derived(stock.activity ?? []);
  let photos = $derived(activity.reduce((sum, day) => sum + day.photos, 0));

  let title = $derived.by(() => {
    if (mode === 'activity') {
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
          { kind: 'noted', text: `${gaps.noted.length} no photo`, aside: true }
        ].filter((link) => gaps[link.kind].length)
      : []
  );
</script>

<div class="headline">
  {#if gaps.count || settled}
    <span class={['headline-badge', { settled }]} aria-hidden="true">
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
              ? 'Nothing is left to do for these. Show the next one'
              : 'Show the next of these days'}
          >
            {link.text}
          </button>
        {/each}
      </div>
    {:else if mode === 'activity' && activity.length}
      <p>
        {photos} photo{photos === 1 ? '' : 's'} on {activity.length} day{activity.length === 1
          ? ''
          : 's'}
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
        title={leads ? 'Ctrl+Enter' : undefined}
      >
        <Icon name="play" size={20} />
        {action === 'gaps' ? 'Save missing days' : 'Save today'}
      </button>
      {#if action === 'gaps'}
        <span id="headline-reach">Back to {shortDate(gaps.target)}</span>
      {/if}
    </div>
  {/if}
</div>
