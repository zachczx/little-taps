<script>
  import { onMount } from 'svelte';
  import Icon from './Icon.svelte';
  import { isPicture, photoURL } from './bridge.js';
  import { dayInMonth, dayMonth, duration, humaniseDates, monthName, timeSpan } from './dates.js';
  import { modeName } from './log.js';
  import { added, countSaved, summarise } from './summary.js';

  // What the last run added, in a dialog. run is { mode, status, items, startedAt,
  // endedAt, late, warnings, check, limit }, where check is the result of a run that only
  // compared the saved photos with the app, and limit says where one stopped at its limit
  // of files. photos are paths inside folder. onDay
  // shows a day in the window, or is null when the window is on another folder.
  let {
    run,
    folder,
    photos = [],
    onView = () => {},
    onDay = null,
    onOpenFolder = () => {},
    onShowLog = () => {},
    onClose = () => {}
  } = $props();

  let dialogEl;
  let titleEl;
  onMount(() => {
    dialogEl.showModal();
    // The title takes the focus, so that a stray key does not close it.
    titleEl.focus();
  });

  let sum = $derived(summarise(run.items));
  let title = $derived.by(() => {
    if (run.check) {
      const { missing } = run.check;
      return missing ? `${missing} photo${missing === 1 ? '' : 's'} missing` : 'No photos missing';
    }
    if (countSaved(sum)) return `${countSaved(sum)} saved`;
    if (run.mode === 'messages') return sum.texts ? 'Messages saved' : 'Nothing new';
    return run.posts ? 'No new posts' : 'No new photos';
  });
  let tone = $derived(
    run.check?.missing ? 'attention' : run.status === 'stopped' ? 'stopped' : 'done'
  );
  let busiest = $derived(Math.max(1, ...sum.months.map(added)));

  // What needs a look. A noted photo does not, so it has a plain line of its own.
  let notes = $derived(
    [
      run.limit && `${humaniseDates(run.limit)}.`,
      run.late && `The app was open on ${dayMonth(run.late)}, so newer days were not read.`,
      sum.unsaved &&
        `${sum.unsaved} ${sum.unsaved === 1 ? 'item' : 'items'} could not be saved. The log says why.`,
      run.warnings &&
        `${run.warnings} ${run.warnings === 1 ? 'warning' : 'warnings'} to look at in the log.`
    ].filter(Boolean)
  );

  // A photo deleted or moved since the run does not load, and is left out.
  let gone = $state({});
  let pictures = $derived(photos.filter((path) => isPicture(path) && !gone[path]));
  const tiles = 8;
  let shown = $derived(pictures.slice(0, pictures.length > tiles ? tiles - 1 : tiles));
</script>

{#snippet dayText(day)}
  <span>{dayInMonth(day.date)}</span>
  <span>{day.text}</span>
{/snippet}

<dialog
  class="modal-dialog summary-dialog"
  bind:this={dialogEl}
  aria-labelledby="summary-title"
  aria-describedby="summary-when"
  onclose={onClose}
  onclick={(event) => event.target === dialogEl && onClose()}
>
  <div class="modal">
    <div class="modal-header">
      <span class={['headline-badge', { settled: tone === 'done', stopped: tone === 'stopped' }]}>
        <Icon
          name={tone === 'done' ? 'check' : tone === 'stopped' ? 'stop' : 'priority'}
          size={28}
        />
      </span>
      <div class="summary-heading">
        <h2 id="summary-title" tabindex="-1" bind:this={titleEl}>{title}</h2>
        <p id="summary-when">
          {run.check ? 'Check' : modeName(run.mode)}
          {run.status}. {timeSpan(run.startedAt, run.endedAt)}
        </p>
      </div>
      <button
        class="icon-button"
        type="button"
        onclick={onClose}
        aria-label="Close summary"
        title="Close (Esc)"
      >
        <Icon name="close" size={18} />
      </button>
    </div>

    <div class="modal-body summary-body">
      {#if run.check?.text}
        <p class="summary-check">{humaniseDates(run.check.text)}</p>
      {/if}

      {#if shown.length}
        <div class="summary-photos">
          {#each shown as path, index (path)}
            <button
              type="button"
              onclick={() => onView(pictures, index)}
              aria-label={`View new ${run.posts ? 'post' : 'photo'} ${index + 1} of ${pictures.length}`}
            >
              <img
                src={photoURL('thumb', folder, path, 160)}
                alt=""
                decoding="async"
                draggable="false"
                onerror={() => (gone[path] = true)}
              />
            </button>
          {/each}
          {#if pictures.length > shown.length}
            <button type="button" onclick={() => onView(pictures, shown.length)}>
              {pictures.length - shown.length} more
            </button>
          {/if}
        </div>
      {/if}

      <dl class="summary-figures">
        {#if sum.days}
          <div>
            <dt>{sum.days === 1 ? 'Day' : 'Days'}</dt>
            <dd>{sum.days}</dd>
          </div>
          <div>
            <dt>{sum.days === 1 ? 'Date' : 'Dates'}</dt>
            <dd>
              {sum.first === sum.last
                ? dayMonth(sum.last)
                : `${dayMonth(sum.first)} to ${dayMonth(sum.last)}`}
            </dd>
          </div>
        {/if}
        <div>
          <dt>Time taken</dt>
          <dd>{duration(run.endedAt - run.startedAt)}</dd>
        </div>
      </dl>

      {#if sum.months.length}
        <section class="summary-months" aria-label="Added by month">
          {#each sum.months as month (month.month)}
            <details open={sum.months.length === 1}>
              <summary>
                <Icon name="chevronRight" size={16} />
                <span class="summary-month">{monthName(month.month)}</span>
                <span class="bar" aria-hidden="true">
                  {#if sum.months.length > 1}
                    <span style:width={`${(added(month) / busiest) * 100}%`}></span>
                  {/if}
                </span>
                <span class="summary-days">{month.days} {month.days === 1 ? 'day' : 'days'}</span>
                <strong>{countSaved(month) || (month.texts ? 'Only text' : 'None saved')}</strong>
              </summary>
              <ul>
                {#each month.list as day (day.date)}
                  <li>
                    {#if onDay}
                      <button
                        type="button"
                        onclick={() => onDay(day.date)}
                        title="Show this day in the window"
                      >
                        {@render dayText(day)}
                      </button>
                    {:else}
                      <span>{@render dayText(day)}</span>
                    {/if}
                  </li>
                {/each}
              </ul>
            </details>
          {/each}
        </section>
      {/if}

      {#if run.pictured}
        <p class="summary-noted">
          Also saved {run.pictured === 1 ? '1 post' : `${run.pictured} posts`}, for the text.
        </p>
      {/if}

      {#if sum.noted}
        <p class="summary-noted">
          {sum.noted === 1
            ? 'The app has no photo for 1 sign-in or sign-out. A note in the folder marks it.'
            : `The app has no photo for ${sum.noted} sign-ins or sign-outs. A note in the folder marks each.`}
        </p>
      {/if}

      {#if notes.length}
        <div class="summary-notes">
          {#each notes as note (note)}<p>{note}</p>{/each}
          {#if run.warnings || sum.unsaved}
            <button class="link-button" type="button" onclick={onShowLog}>Show the log</button>
          {/if}
        </div>
      {/if}
    </div>

    <div class="summary-actions">
      <button class="button secondary" type="button" onclick={onOpenFolder}>
        <Icon name="folder" size={18} />
        Open folder
      </button>
      {#if pictures.length}
        <button class="button secondary" type="button" onclick={() => onView(pictures, 0)}>
          {run.posts ? 'View posts' : 'View photos'}
        </button>
      {/if}
      <button class="button primary" type="button" onclick={onClose}>Done</button>
    </div>
  </div>
</dialog>
