<script>
  import Icon from './Icon.svelte';
  import RunLog from './RunLog.svelte';
  import { dayMonth } from './dates.js';
  import { countEvents, savedPosts } from './log.js';

  // A run's figures, the counts that filter its log, and the log. The run on now,
  // the last run and one opened from History all read the same way. events are
  // newest first; total is how many there were when some are no longer kept. head is
  // how far the run has got or how it ended, on one sheet with its figures and pace.
  // The log and its filters have a sheet of their own.
  // posts says the run saves only posts, before it has saved any.
  let {
    mode,
    events,
    total = events.filter((event) => event.kind !== 'timing').length,
    saved,
    current = '',
    elapsed = '',
    live = false,
    posts = false,
    verbose = false,
    head = undefined,
    pace = undefined,
    onMenu = () => {},
    onEventMenu = () => {}
  } = $props();

  let filter = $state('all');
  let counts = $derived(countEvents(events));
  let chips = $derived(
    [
      ['already', counts.already, 'already saved'],
      ['skipped', counts.skipped, counts.skipped === 1 ? 'day skipped' : 'days skipped'],
      ['noted', counts.noted, 'with no photo'],
      ['retry', counts.retry, counts.retry === 1 ? 'retry' : 'retries'],
      ['issues', counts.issues, counts.issues === 1 ? 'issue' : 'issues']
    ].filter(([id, count]) => count || filter === id)
  );

  function toggle(id) {
    filter = filter === id ? 'all' : id;
  }
</script>

<div class="run-sheet">
  {@render head?.()}
  <div class="run-summary">
    <div>
      <span class="summary-label">
        {posts || savedPosts(events) ? 'Posts' : 'Photos'} saved
      </span>
      <strong>{saved}</strong>
    </div>
    {#if mode === 'attendance' && (live || counts.pages)}
      <div>
        <span class="summary-label">Dates read</span>
        <strong>{counts.pages}</strong>
      </div>
    {/if}
    <!-- During a run the progress above it says the day. -->
    {#if current && !live}
      <div>
        <span class="summary-label">Last date</span>
        <strong>{dayMonth(current)}</strong>
      </div>
    {/if}
    <div>
      <span class="summary-label">Elapsed</span>
      <strong class="summary-time">{elapsed || '—'}</strong>
    </div>
  </div>

  {@render pace?.()}
</div>

<section class="log-sheet">
  <div class="event-heading">
    <h3>Run log</h3>
    <span>
      {#if total > events.length}
        {total} events, latest {events.length} shown
      {:else if total}
        {total} {total === 1 ? 'event' : 'events'}
      {/if}
    </span>
    <button
      class="icon-button"
      type="button"
      onclick={(event) => onMenu(event, { filter, toggle })}
      aria-label="Run log options"
      aria-haspopup="menu"
      title="Run log options"
    >
      <Icon name="more" size={18} />
    </button>
  </div>
  {#if chips.length || filter !== 'all'}
    <div class="telemetry-strip" role="group" aria-label="Filter run log">
      {#if filter !== 'all'}
        <button
          class="telemetry-chip"
          type="button"
          aria-pressed={false}
          onclick={() => (filter = 'all')}
        >
          All
        </button>
      {/if}
      {#each chips as [id, count, label] (id)}
        <button
          class="telemetry-chip"
          type="button"
          aria-pressed={filter === id}
          onclick={() => toggle(id)}
        >
          {count}
          {label}
        </button>
      {/each}
    </div>
  {/if}
  <RunLog {events} {verbose} {filter} {live} {current} onMenu={onEventMenu} />
</section>
