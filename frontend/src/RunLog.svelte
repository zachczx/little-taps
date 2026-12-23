<script>
  import { untrack } from 'svelte';
  import Icon from './Icon.svelte';
  import { asSentence, describeEvent, describeStep, humaniseDates, shortDate } from './dates.js';
  import {
    condense,
    dayTitle,
    groupByDay,
    isClosing,
    isDiagnosticsNote,
    logFilters
  } from './log.js';

  // One run's log, live or read from its file. events are newest first. The
  // readable log has a line for each day, which opens to show its steps; verbose
  // shows every line as it is, and a filter lists the lines it matches. live
  // means the run is still going, on the day in current. The list holds still
  // while it is pointed at or scrolled down, so a row does not move from under
  // the pointer.
  let {
    events,
    verbose = false,
    filter = 'all',
    live = false,
    current = '',
    onMenu = () => {}
  } = $props();

  let listEl = $state(null);
  let hovering = $state(false);
  let scrolled = $state(false);
  let frozen = $state.raw(null);
  let toggled = $state({}); // row id -> open, for the days the owner opened or closed

  let holds = $derived(live && (hovering || scrolled));
  $effect(() => {
    if (holds) {
      untrack(() => (frozen ??= events));
    } else {
      frozen = null;
    }
  });

  let source = $derived(frozen ?? events);
  let pending = $derived(frozen ? (events[0]?.id ?? 0) - (frozen[0]?.id ?? -1) : 0);
  let rows = $derived.by(() => {
    if (filter !== 'all') return source.filter(logFilters[filter]).map(asRow);
    if (verbose) return source.map(asRow);
    return groupByDay(source);
  });
  let newestDay = $derived(rows.find((row) => row.date)?.id);

  function asRow(event) {
    return { id: event.id, event };
  }

  function isOpen(row) {
    return toggled[row.id] ?? (row.attention || (live && row.id === newestDay));
  }

  function showLatest() {
    frozen = null;
    scrolled = false;
    if (listEl) listEl.scrollTop = 0;
  }

  const labels = {
    saved: 'Saved',
    retry: 'Retrying',
    warning: 'Warning',
    alert: 'Alert',
    error: 'Error',
    finished: 'Done',
    stopped: 'Stopped',
    question: 'Needs you'
  };
  const iconNames = {
    saved: 'check',
    finished: 'check',
    retry: 'refresh',
    warning: 'priority',
    alert: 'priority',
    question: 'question',
    error: 'close',
    stopped: 'stop'
  };

  // Under a day's own line, a step leaves the day out.
  function words(event, day = '') {
    if (verbose) return event.message;
    if (event.text) return event.text;
    if (event.kind !== 'progress') {
      return humaniseDates(describeEvent(day ? { ...event, current: '' } : event));
    }
    const step = describeStep(event.message);
    return day && step.startsWith(`${shortDate(day)}: `)
      ? asSentence(step.slice(shortDate(day).length + 2))
      : step;
  }
</script>

<!-- The icon's meaning goes to a screen reader, unless the words say it already. -->
{#snippet line(event, day = '')}
  {const kind = $derived(isDiagnosticsNote(event) || isClosing(event) ? 'progress' : event.kind)}
  {const text = $derived(words(event, day))}
  <li class={`event-${kind}`} oncontextmenu={(menuEvent) => onMenu(menuEvent, event)}>
    <span class="event-icon" aria-hidden="true">
      <Icon name={iconNames[kind] ?? 'dot'} size={14} />
    </span>
    <div>
      <p>
        {#if labels[kind] && !(kind === 'saved' && /\bsaved\b/i.test(text))}
          <span class="visually-hidden">{labels[kind]}:</span>
        {/if}
        {text}
      </p>
      {#if verbose && event.file}
        <small title={event.file}>{event.file}</small>
      {/if}
    </div>
    <time>{event.time}</time>
  </li>
{/snippet}

{#if rows.length}
  <div
    class="event-list-wrap"
    role="presentation"
    onpointerenter={() => (hovering = true)}
    onpointerleave={() => (hovering = false)}
  >
    {#if pending > 0}
      <button class="log-freeze-banner" type="button" onclick={showLatest}>
        {pending} new {pending === 1 ? 'event' : 'events'} — show latest
      </button>
    {/if}
    <ol
      class="event-list"
      bind:this={listEl}
      onscroll={(event) => (scrolled = event.currentTarget.scrollTop > 8)}
      aria-label="Run log"
      aria-live={live ? 'polite' : 'off'}
      aria-relevant="additions"
    >
      {#each rows as row (row.id)}
        {#if row.event}
          {@render line(row.event)}
        {:else}
          {const open = $derived(isOpen(row))}
          <li class={['log-day', { attention: row.attention, open }]}>
            <button
              class="log-day-head"
              type="button"
              aria-expanded={open}
              onclick={() => (toggled[row.id] = !open)}
            >
              <span class="event-icon" aria-hidden="true">
                <Icon
                  name={row.attention
                    ? 'priority'
                    : row.outcome && row.outcome !== 'passed'
                      ? 'check'
                      : 'dot'}
                  size={14}
                />
              </span>
              <span class="log-day-title">
                <strong>{shortDate(row.date)}</strong>{dayTitle(
                  row,
                  live && row.date === current
                ).slice(shortDate(row.date).length)}
                {#if row.attention}<span class="visually-hidden">(needs a look)</span>{/if}
              </span>
              <time>{row.time}</time>
              <span class="log-day-arrow" aria-hidden="true">
                <Icon name="chevronRight" size={16} />
              </span>
            </button>
            {#if open}
              <ol aria-live="off">
                {#each verbose ? row.steps : condense(row.steps) as step (step.id)}
                  {@render line(step, row.date)}
                {/each}
              </ol>
            {/if}
          </li>
        {/if}
      {/each}
    </ol>
  </div>
{:else}
  <div class="empty-events">
    <strong>
      {filter !== 'all' ? 'No matching lines' : live ? 'Starting' : 'Nothing in this log'}
    </strong>
    <p>
      {filter !== 'all'
        ? 'Press the filter again to go back to the whole log.'
        : live
          ? 'The first lines appear once the run has checked the device.'
          : 'Turn on Verbose log in the menu above to see every line.'}
    </p>
  </div>
{/if}
