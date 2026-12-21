<script>
  import { callGo } from './bridge.js';

  // refresh changes whenever the folder may have changed, such as after a save.
  // monthFolders offers to move files into month folders; busy disables it.
  let { mode, folder, current = '', refresh = 0, monthFolders = false, busy = false } = $props();

  let stock = $state(null);
  let error = $state('');
  let loading = $state(false);
  let month = $state(null); // { year, month } with month 0-11
  let requestId = 0;
  let moving = $state(false);
  let moved = $state(''); // what the last move did
  let unfiled = $derived(monthFolders ? (stock?.unfiled ?? 0) : 0);
  // The folder and mode the shown month was chosen for.
  let monthFor = '';

  const weekdays = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
  const monthNames = new Intl.DateTimeFormat([], { month: 'long', year: 'numeric' });

  $effect(() => {
    void [mode, folder, refresh];
    load();
  });

  // A message about the last move belongs to the folder it was made in.
  $effect(() => {
    void folder;
    moved = '';
  });

  async function moveIntoMonthFolders() {
    moving = true;
    try {
      const result = await callGo('MoveIntoMonthFolders', folder.trim());
      const left = [];
      if (result.conflicts.length) {
        left.push(
          `${result.conflicts.length} left because the month folder has a file of that name`
        );
      }
      if (result.otherYear.length) {
        left.push(`${result.otherYear.length} from another year left where they are`);
      }
      moved = [
        `Moved ${result.moved} file${result.moved === 1 ? '' : 's'} into month folders.`,
        ...left.map((text) => text[0].toUpperCase() + text.slice(1) + '.')
      ].join(' ');
    } catch (failure) {
      moved = String(failure);
    } finally {
      moving = false;
      load();
    }
  }

  async function load() {
    const id = ++requestId;
    const target = folder.trim();
    if (!target) {
      stock = null;
      error = 'Choose a save folder to see what it holds.';
      return;
    }
    loading = true;
    try {
      const result = await callGo('Stocktake', mode, target);
      if (id !== requestId) return;
      stock = result;
      error = '';
      if (monthFor !== `${mode}|${target}`) {
        monthFor = `${mode}|${target}`;
        month = defaultMonth(result);
      }
    } catch (failure) {
      if (id !== requestId) return;
      stock = null;
      error = String(failure);
    } finally {
      if (id === requestId) loading = false;
    }
  }

  // Opens on the month of the run's current date, else the latest saved date.
  function defaultMonth(result) {
    const dates = result.attendance.map((day) => day.date);
    const latest = current || dates[dates.length - 1];
    const date = latest ? new Date(`${latest}T00:00:00`) : new Date();
    return { year: date.getFullYear(), month: date.getMonth() };
  }

  function shiftMonth(step) {
    const next = new Date(month.year, month.month + step, 1);
    month = { year: next.getFullYear(), month: next.getMonth() };
  }

  function pad(value) {
    return String(value).padStart(2, '0');
  }

  let holidays = $derived(new Map((stock?.holidays ?? []).map((day) => [day.date, day.name])));
  let byDate = $derived(new Map((stock?.attendance ?? []).map((day) => [day.date, day])));

  // Weeks of the shown month, Monday first; null pads the first and last week.
  let weeks = $derived.by(() => {
    if (!month) return [];
    const first = new Date(month.year, month.month, 1);
    const days = new Date(month.year, month.month + 1, 0).getDate();
    const cells = Array((first.getDay() + 6) % 7).fill(null);
    for (let day = 1; day <= days; day++) {
      const key = `${month.year}-${pad(month.month + 1)}-${pad(day)}`;
      const weekday = new Date(month.year, month.month, day).getDay();
      cells.push({
        day,
        key,
        weekend: weekday === 0 || weekday === 6,
        holiday: holidays.get(key),
        record: byDate.get(key)
      });
    }
    while (cells.length % 7) cells.push(null);
    const rows = [];
    for (let i = 0; i < cells.length; i += 7) rows.push(cells.slice(i, i + 7));
    return rows;
  });

  let summary = $derived.by(() => {
    const days = stock?.attendance ?? [];
    const both = days.filter(
      (day) => day.signIn?.status === 'photo' && day.signOut?.status === 'photo'
    ).length;
    const noted = days.filter(
      (day) => day.signIn?.status === 'missing' || day.signOut?.status === 'missing'
    ).length;
    return { dates: days.length, both, noted, partial: days.length - both - noted };
  });

  let activityDays = $derived([...(stock?.activity ?? [])].reverse());
  let activityTotal = $derived(activityDays.reduce((sum, day) => sum + day.photos, 0));
  let activityMost = $derived(Math.max(1, ...activityDays.map((day) => day.photos)));

  function sideLabel(name, entry) {
    if (!entry) return `${name}: nothing saved`;
    return entry.status === 'missing'
      ? `${name}: no photo, noted (${entry.time})`
      : `${name}: photo (${entry.time})`;
  }

  function cellLabel(cell) {
    const date = new Date(month.year, month.month, cell.day).toLocaleDateString([], {
      weekday: 'long',
      day: 'numeric',
      month: 'long'
    });
    const named = cell.holiday ? `${date} (${cell.holiday})` : date;
    if (!cell.record) return `${named}: nothing saved`;
    return `${named}. ${sideLabel('Sign-in', cell.record.signIn)}. ${sideLabel('Sign-out', cell.record.signOut)}.`;
  }
</script>

<div class="stocktake" aria-busy={loading}>
  {#if error}
    <p class="stock-empty">{error}</p>
  {:else if stock && mode === 'attendance'}
    <div class="stock-summary">
      <div><strong>{summary.dates}</strong><span>dates saved</span></div>
      <div><strong>{summary.both}</strong><span>with both photos</span></div>
      <div><strong>{summary.noted}</strong><span>with a no-photo note</span></div>
      <div><strong>{summary.partial}</strong><span>with one side only</span></div>
    </div>

    <div class="calendar-head">
      <button
        class="month-step"
        type="button"
        onclick={() => shiftMonth(-1)}
        aria-label="Previous month"
      >
        ‹
      </button>
      <h3>{monthNames.format(new Date(month.year, month.month, 1))}</h3>
      <button
        class="month-step"
        type="button"
        onclick={() => shiftMonth(1)}
        aria-label="Next month"
      >
        ›
      </button>
    </div>

    <table class="calendar">
      <thead>
        <tr>
          {#each weekdays as weekday}<th scope="col">{weekday}</th>{/each}
        </tr>
      </thead>
      <tbody>
        {#each weeks as week, index (index)}
          <tr>
            {#each week as cell, column (column)}
              {#if cell}
                <td
                  class={{
                    weekend: cell.weekend,
                    holiday: !!cell.holiday,
                    current: cell.key === current
                  }}
                  title={cellLabel(cell)}
                  aria-label={cellLabel(cell)}
                >
                  <span class="day-number">{cell.day}</span>
                  {#if cell.holiday}<span class="holiday-name">{cell.holiday}</span>{/if}
                  <span class="sides" aria-hidden="true">
                    <span class={['side', cell.record?.signIn?.status]}></span>
                    <span class={['side', cell.record?.signOut?.status]}></span>
                  </span>
                </td>
              {:else}
                <td class="pad"></td>
              {/if}
            {/each}
          </tr>
        {/each}
      </tbody>
    </table>

    <div class="legend" aria-hidden="true">
      <span><i class="side photo"></i>Photo saved</span>
      <span><i class="side missing"></i>No photo, noted</span>
      <span><i class="side"></i>Nothing saved</span>
      <span><i class="holiday-swatch"></i>Public holiday</span>
      <span>Left bar sign-in, right bar sign-out</span>
    </div>
  {:else if stock && mode === 'activity'}
    <div class="stock-summary">
      <div><strong>{activityDays.length}</strong><span>dates saved</span></div>
      <div><strong>{activityTotal}</strong><span>photos</span></div>
    </div>
    {#if activityDays.length}
      <ol class="activity-days">
        {#each activityDays as day (day.date)}
          <li class={{ current: day.date === current }}>
            <time>{day.date}</time>
            <span class="bar">
              <span style:width={`${(day.photos / activityMost) * 100}%`}></span>
            </span>
            <strong>{day.photos}</strong>
          </li>
        {/each}
      </ol>
    {:else}
      <p class="stock-empty">No activity photos in this folder yet.</p>
    {/if}
  {/if}
  {#if stock?.months?.length}
    <p class="stock-note">
      Includes month folder{stock.months.length === 1 ? '' : 's'}
      {stock.months.join(', ')}{stock.year ? ` in this ${stock.year} folder` : ''}.
    </p>
  {/if}
  {#if stock && (stock.misplaced.length || unfiled)}
    <div class="stock-warning" role="status">
      {#if unfiled}
        <strong>
          {unfiled} file{unfiled === 1 ? ' is' : 's are'} saved straight into this folder, not a month
          folder
        </strong>
      {/if}
      {#if stock.misplaced.length}
        <strong>
          {stock.misplaced.length} file{stock.misplaced.length === 1 ? ' is' : 's are'} in the wrong
          {stock.year ? `month or ${stock.year} folder` : 'month folder'}
        </strong>
        <ul>
          {#each stock.misplaced.slice(0, 8) as path (path)}
            <li class="path-text">{path}</li>
          {/each}
        </ul>
        {#if stock.misplaced.length > 8}<p>and {stock.misplaced.length - 8} more.</p>{/if}
      {/if}
      {#if monthFolders}
        <div class="stock-actions">
          <button
            class="button secondary"
            type="button"
            disabled={busy || moving}
            onclick={moveIntoMonthFolders}
          >
            {moving ? 'Moving…' : 'Move into month folders'}
          </button>
          <span>
            {busy
              ? 'Available when the run ends.'
              : stock.year
                ? `Files from years other than ${stock.year} stay where they are.`
                : 'Only files the scraper named are moved.'}
          </span>
        </div>
      {/if}
    </div>
  {/if}
  {#if moved}
    <p class="stock-note" role="status">{moved}</p>
  {/if}
  {#if stock?.other}
    <p class="stock-note">
      {stock.other} other file{stock.other === 1 ? '' : 's'} in this folder {stock.other === 1
        ? 'is'
        : 'are'} not named by the scraper.
    </p>
  {/if}
</div>
