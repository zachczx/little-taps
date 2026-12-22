<script>
  import { tick } from 'svelte';
  import { callGo } from './bridge.js';
  import { dayInMonth, dayMonth, longDate, shortDate } from './dates.js';
  import { useContextMenu } from './menu.js';

  // refresh changes whenever the folder may have changed, such as after a save.
  // monthFolders offers to move files into month folders; busy disables mutations.
  // skipWeekends and skipHolidays say which attendance days a run expects.
  let {
    mode,
    folder,
    current = '',
    refresh = 0,
    monthFolders = false,
    busy = false,
    skipWeekends = true,
    skipHolidays = true,
    selectedDate = '',
    onSelect = () => {},
    onLoaded = () => {},
    onFillGaps = () => {},
    onUseDate = () => {},
    onCopy = () => {}
  } = $props();

  const openMenu = useContextMenu();
  let calendarEl = $state(null);
  let activityListEl = $state(null);

  let stock = $state(null);
  let error = $state('');
  let loading = $state(false);
  let month = $state(null); // { year, month } with month 0-11
  let requestId = 0;
  let moving = $state(false);
  let moved = $state(''); // what the last move did
  let fillNote = $state('');
  let unfiled = $derived(monthFolders ? (stock?.unfiled ?? 0) : 0);
  // The folder and mode the shown month was chosen for.
  let monthFor = '';

  const weekdays = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
  const monthLabels = [
    'January',
    'February',
    'March',
    'April',
    'May',
    'June',
    'July',
    'August',
    'September',
    'October',
    'November',
    'December'
  ];

  function pad(value) {
    return String(value).padStart(2, '0');
  }

  function isoDate(date) {
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
  }

  const today = isoDate(new Date());

  $effect(() => {
    void [mode, folder, refresh];
    load();
  });

  // Reset folder-scoped messages when switching folder or mode.
  $effect(() => {
    void [mode, folder];
    moved = '';
    fillNote = '';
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
      onLoaded(null);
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
      onLoaded(result);
    } catch (failure) {
      if (id !== requestId) return;
      stock = null;
      error = String(failure);
      onLoaded(null);
    } finally {
      if (id === requestId) loading = false;
    }
  }

  function monthOf(date) {
    const parsed = date ? new Date(`${date}T00:00:00`) : new Date();
    return { year: parsed.getFullYear(), month: parsed.getMonth() };
  }

  // Opens on the month of the run's current date, else the latest saved date.
  function defaultMonth(result) {
    const dates = (result?.attendance ?? []).map((day) => day.date);
    return monthOf(current || dates[dates.length - 1]);
  }

  function jumpToLatest() {
    if (!stock) return;
    month = defaultMonth(stock);
  }

  function shiftMonth(step) {
    const next = new Date(month.year, month.month + step, 1);
    month = { year: next.getFullYear(), month: next.getMonth() };
  }

  function setMonthNumber(nextMonth) {
    month = { year: month.year, month: Number(nextMonth) };
  }

  function setYearNumber(nextYear) {
    month = { year: Number(nextYear), month: month.month };
  }

  let holidays = $derived(new Map((stock?.holidays ?? []).map((day) => [day.date, day.name])));
  let byDate = $derived(new Map((stock?.attendance ?? []).map((day) => [day.date, day])));

  // Whether a run reads a date, given the weekend and holiday settings.
  function expected(date) {
    const weekday = new Date(`${date}T00:00:00`).getDay();
    if (skipWeekends && (weekday === 0 || weekday === 6)) return false;
    if (skipHolidays && holidays.has(date)) return false;
    return true;
  }

  // Gaps run from the earliest saved date to yesterday: today may not be
  // over yet, and dates before the earliest have not been reached. A folder
  // named for a year holds only that year.
  let gapWindow = $derived.by(() => {
    const days = stock?.attendance ?? [];
    if (!days.length) return null;
    let first = days[0].date;
    let last = isoDate(new Date(Date.now() - 86400000));
    if (stock.year) {
      if (first < `${stock.year}-01-01`) first = `${stock.year}-01-01`;
      if (last > `${stock.year}-12-31`) last = `${stock.year}-12-31`;
    }
    return first <= last ? { first, last } : null;
  });

  // Dates by kind, newest first: expected dates with nothing saved, dates
  // with one side saved and nothing for the other, and dates with a note.
  let gaps = $derived.by(() => {
    const result = { missing: [], oneSided: [], noted: [] };
    for (const day of [...(stock?.attendance ?? [])].reverse()) {
      if (day.signIn?.status === 'missing' || day.signOut?.status === 'missing') {
        result.noted.push(day.date);
      } else if (!day.signIn || !day.signOut) {
        result.oneSided.push(day.date);
      }
    }
    if (gapWindow) {
      const cursor = new Date(`${gapWindow.last}T00:00:00`);
      for (;;) {
        const key = isoDate(cursor);
        if (key < gapWindow.first) break;
        if (!byDate.has(key) && expected(key)) result.missing.push(key);
        cursor.setDate(cursor.getDate() - 1);
      }
    }
    return result;
  });
  let missingSet = $derived(new Set(gaps.missing));
  let gapCount = $derived(gaps.missing.length + gaps.oneSided.length);
  let gapRange = $derived(
    gapWindow ? `${dayMonth(gapWindow.first)} to ${dayMonth(gapWindow.last)}` : ''
  );

  const gapKinds = [
    {
      key: 'missing',
      label: (n) =>
        skipWeekends ? `weekday${n === 1 ? '' : 's'} missing` : `day${n === 1 ? '' : 's'} missing`
    },
    { key: 'oneSided', label: () => 'one-sided' },
    { key: 'noted', label: (n) => `no-photo note${n === 1 ? '' : 's'}` }
  ];

  // The earliest date a run from today needs to reach to cover every gap.
  let fillTarget = $derived.by(() => {
    const dates = [...gaps.missing, ...gaps.oneSided];
    return dates.length ? dates.reduce((a, b) => (a < b ? a : b)) : '';
  });

  // The one calendar day in the Tab order: the selected date, else today,
  // else the first of the shown month.
  let focusDate = $derived.by(() => {
    if (!month) return '';
    const prefix = `${month.year}-${pad(month.month + 1)}-`;
    if (selectedDate.startsWith(prefix)) return selectedDate;
    if (today.startsWith(prefix)) return today;
    return `${prefix}01`;
  });

  // Shows the next date of a kind after the selected one, newest first,
  // wrapping to the newest.
  function jumpToGap(kind) {
    const dates = gaps[kind];
    if (!dates.length) return;
    const index = dates.indexOf(selectedDate);
    const next = dates[(index + 1) % dates.length];
    month = monthOf(next);
    onSelect(next);
  }

  // Actions the command palette runs. Each returns false when it does not
  // apply to what the folder holds.
  export function nextGap() {
    const kind = ['missing', 'oneSided', 'noted'].find((key) => gaps[key].length);
    if (mode !== 'attendance' || !kind) return false;
    jumpToGap(kind);
    return true;
  }

  export function fillAllGaps() {
    if (mode !== 'attendance' || !fillTarget || busy) return false;
    fillGaps();
    return true;
  }

  export function moveIntoMonths() {
    if (!unfiled || busy || moving) return false;
    moveIntoMonthFolders();
    return true;
  }

  function fillGaps() {
    if (!fillTarget || busy) return;
    onFillGaps(fillTarget);
    fillNote = `Stop date set to ${shortDate(fillTarget)} and Continue turned off. Start walks back from the app's date to it, skipping photos already saved.`;
  }

  // Available years for the year selector: saved years + current + shown year.
  let yearChoices = $derived.by(() => {
    const years = new Set([new Date().getFullYear()]);
    if (month) years.add(month.year);
    if (stock?.year) years.add(stock.year);
    for (const day of stock?.attendance ?? []) {
      const y = Number(day.date.slice(0, 4));
      if (y) years.add(y);
    }
    const min = Math.min(...years) - 1;
    const max = Math.max(...years) + 1;
    const list = [];
    for (let y = max; y >= min; y--) list.push(y);
    return list;
  });

  // Weeks of the shown month, Monday first; null pads the first and last week.
  let weeks = $derived.by(() => {
    if (!month) return [];
    const first = new Date(month.year, month.month, 1);
    const days = new Date(month.year, month.month + 1, 0).getDate();
    const cells = Array((first.getDay() + 6) % 7).fill(null);
    for (let day = 1; day <= days; day++) {
      const key = `${month.year}-${pad(month.month + 1)}-${pad(day)}`;
      const gap = missingSet.has(key);
      const record = byDate.get(key);
      cells.push({
        day,
        key,
        holiday: holidays.get(key),
        expected: expected(key),
        gap,
        record,
        mark: dayMark(gap, record)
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
    return { dates: days.length, both };
  });

  let activityDays = $derived([...(stock?.activity ?? [])].reverse());
  let activityTotal = $derived(activityDays.reduce((sum, day) => sum + day.photos, 0));
  let activityMost = $derived(Math.max(1, ...activityDays.map((day) => day.photos)));

  // The HH:MM of an activity photo, from a name such as
  // 2026-03-14_110005_003.jpg, or ''.
  function photoClock(file) {
    const match = /_(\d{2})(\d{2})\d{2}_\d+\.[a-z]+$/i.exec(file);
    return match ? `${match[1]}:${match[2]}` : '';
  }

  // The first to last photo time of a day, such as 11:00–16:45.
  function daySpan(day) {
    const clocks = (day.files ?? []).map(photoClock).filter(Boolean).sort();
    if (!clocks.length) return '';
    const first = clocks[0];
    const last = clocks[clocks.length - 1];
    return first === last ? first : `${first}–${last}`;
  }

  // Activity days by month, newest first, each day keeping its place in
  // activityDays for keyboard movement.
  let activityMonths = $derived.by(() => {
    const groups = [];
    activityDays.forEach((day, index) => {
      const key = day.date.slice(0, 7);
      let group = groups[groups.length - 1];
      if (!group || group.key !== key) {
        const label = `${monthLabels[Number(key.slice(5)) - 1]} ${key.slice(0, 4)}`;
        group = { key, label, days: [], photos: 0 };
        groups.push(group);
      }
      group.days.push({ ...day, index, span: daySpan(day) });
      group.photos += day.photos;
    });
    return groups;
  });
  let activityFocusDate = $derived.by(() => {
    if (!activityDays.length) return '';
    if (selectedDate && activityDays.some((day) => day.date === selectedDate)) return selectedDate;
    return activityDays[0].date;
  });

  function toggleDate(dateKey) {
    onSelect(selectedDate === dateKey ? '' : dateKey);
  }

  function dayMenu(event, dateKey) {
    openMenu(event, [
      { label: 'Show photos', action: () => onSelect(dateKey) },
      {
        label: mode === 'attendance' ? 'Use as stop date' : 'Use as photo date',
        action: () => onUseDate(dateKey),
        disabled: busy
      },
      { label: 'Copy date', action: () => onCopy(dateKey) }
    ]);
  }

  // Arrow keys move between days, a week for up and down, across months.
  async function handleDayKey(event, dateKey) {
    const steps = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 };
    let target;
    if (event.key in steps) {
      const next = new Date(`${dateKey}T00:00:00`);
      next.setDate(next.getDate() + steps[event.key]);
      target = isoDate(next);
    } else if (event.key === 'Home' || event.key === 'End') {
      const parsed = new Date(`${dateKey}T00:00:00`);
      const day =
        event.key === 'Home'
          ? 1
          : new Date(parsed.getFullYear(), parsed.getMonth() + 1, 0).getDate();
      target = isoDate(new Date(parsed.getFullYear(), parsed.getMonth(), day));
    } else if (event.key === 'PageUp' || event.key === 'PageDown') {
      const parsed = new Date(`${dateKey}T00:00:00`);
      const shifted = new Date(
        parsed.getFullYear(),
        parsed.getMonth() + (event.key === 'PageUp' ? -1 : 1),
        1
      );
      const last = new Date(shifted.getFullYear(), shifted.getMonth() + 1, 0).getDate();
      target = isoDate(
        new Date(shifted.getFullYear(), shifted.getMonth(), Math.min(parsed.getDate(), last))
      );
    } else {
      return;
    }
    event.preventDefault();
    const shown = monthOf(target);
    if (shown.year !== month.year || shown.month !== month.month) month = shown;
    if (selectedDate) onSelect(target);
    await tick();
    calendarEl?.querySelector(`[data-date="${target}"]`)?.focus();
  }

  async function handleActivityKey(event, index) {
    if (!activityDays.length) return;
    let nextIndex = -1;
    if (event.key === 'ArrowDown') nextIndex = Math.min(activityDays.length - 1, index + 1);
    else if (event.key === 'ArrowUp') nextIndex = Math.max(0, index - 1);
    else if (event.key === 'Home') nextIndex = 0;
    else if (event.key === 'End') nextIndex = activityDays.length - 1;
    else return;
    event.preventDefault();
    const target = activityDays[nextIndex]?.date;
    if (!target) return;
    if (selectedDate) onSelect(target);
    await tick();
    activityListEl?.querySelector(`[data-date="${target}"]`)?.focus();
  }

  function sideLabel(name, entry) {
    if (!entry) return `${name}: nothing saved`;
    return entry.status === 'missing'
      ? `${name}: no photo, noted (${entry.time})`
      : `${name}: photo (${entry.time})`;
  }

  // The word or tick in a day's cell: { text, end } where end puts it on the
  // sign-out side, or null when there is nothing to say.
  function dayMark(gap, record) {
    if (gap) return { text: 'Missing' };
    if (!record) return null;
    const { signIn, signOut } = record;
    if (signIn?.status === 'missing' || signOut?.status === 'missing') {
      return { text: 'Noted', end: signIn?.status !== 'missing' };
    }
    return signIn && signOut ? { tick: true, end: true } : { text: '1 of 2', end: !signIn };
  }

  function cellLabel(cell) {
    const date = longDate(cell.key);
    let named = cell.holiday ? `${date} (${cell.holiday})` : date;
    if (cell.key === today) named += ', today';
    if (!cell.record) {
      if (cell.gap) return `${named}: missing, nothing saved`;
      if (cell.key > today) return `${named}: not yet`;
      if (!cell.expected) return `${named}: skipped by runs`;
      return `${named}: nothing saved`;
    }
    return `${named}. ${sideLabel('Sign-in', cell.record.signIn)}. ${sideLabel('Sign-out', cell.record.signOut)}.`;
  }
</script>

<div class={['stocktake', mode]} aria-busy={loading}>
  {#if error}
    <p class="stock-empty">{error}</p>
  {:else if stock && mode === 'attendance'}
    <div class="stock-summary">
      <div><strong>{summary.dates}</strong><span>dates saved</span></div>
      <div><strong>{summary.both}</strong><span>with both photos</span></div>
    </div>

    {#if summary.dates}
      <div class={['gaps', { open: gapCount }]} role="group" aria-labelledby="gaps-heading">
        <div class="gaps-head">
          <h3 id="gaps-heading">
            {gapCount ? 'Gaps' : 'No gaps'}
            <span>{gapRange}</span>
          </h3>
          {#if fillTarget}
            <button
              class="button secondary compact"
              type="button"
              disabled={busy}
              onclick={fillGaps}
              title="Set the stop date to the earliest gap, so a run from today covers every gap"
            >
              Fill gaps
            </button>
          {/if}
        </div>
        {#if gapCount || gaps.noted.length}
          <div class="gap-list">
            {#each gapKinds as kind (kind.key)}
              {#if gaps[kind.key].length}
                <button
                  class="gap-chip"
                  type="button"
                  onclick={() => jumpToGap(kind.key)}
                  title="Show the next of these dates"
                >
                  <strong>{gaps[kind.key].length}</strong>
                  {kind.label(gaps[kind.key].length)}
                </button>
              {/if}
            {/each}
          </div>
        {/if}
        {#if fillNote}<p class="stock-note" role="status">{fillNote}</p>{/if}
      </div>
    {/if}

    <div class="calendar-head">
      <div class="calendar-jump">
        <select
          class="calendar-select"
          aria-label="Select month"
          value={month.month}
          onchange={(event) => setMonthNumber(event.currentTarget.value)}
        >
          {#each monthLabels as label, idx (idx)}
            <option value={idx}>{label}</option>
          {/each}
        </select>
        <select
          class="calendar-select year"
          aria-label="Select year"
          value={month.year}
          onchange={(event) => setYearNumber(event.currentTarget.value)}
        >
          {#each yearChoices as y (y)}
            <option value={y}>{y}</option>
          {/each}
        </select>
      </div>
      <div class="calendar-steps">
        <button class="link-button" type="button" onclick={jumpToLatest}>Latest</button>
        <button
          class="month-step"
          type="button"
          onclick={() => shiftMonth(-1)}
          aria-label="Previous month"
        >
          <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
            <path
              d="M10 3.5L5.5 8 10 12.5"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </svg>
        </button>
        <button
          class="month-step"
          type="button"
          onclick={() => shiftMonth(1)}
          aria-label="Next month"
        >
          <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
            <path
              d="M6 3.5L10.5 8 6 12.5"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </svg>
        </button>
      </div>
    </div>

    <table class="calendar" bind:this={calendarEl}>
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
                    today: cell.key === today,
                    current: cell.key === current,
                    selected: cell.key === selectedDate
                  }}
                >
                  <button
                    class="day-button"
                    type="button"
                    data-date={cell.key}
                    tabindex={cell.key === focusDate ? 0 : -1}
                    onkeydown={(event) => handleDayKey(event, cell.key)}
                    oncontextmenu={(event) => dayMenu(event, cell.key)}
                    title={cellLabel(cell)}
                    aria-label={cellLabel(cell)}
                    aria-pressed={cell.key === selectedDate}
                    aria-current={cell.key === today ? 'date' : undefined}
                    onclick={() => toggleDate(cell.key)}
                  >
                    {#if cell.record || (cell.expected && cell.key <= today)}
                      <span
                        class={['sides', { gap: cell.gap, saved: cell.mark?.tick }]}
                        aria-hidden="true"
                      >
                        <span class={['side', cell.record?.signIn?.status]}></span>
                        <span class={['side', cell.record?.signOut?.status]}></span>
                      </span>
                    {/if}
                    <span class="day-number">
                      {cell.day}
                    </span>
                    {#if cell.holiday}<span class="holiday-name">{cell.holiday}</span>{/if}
                    {#if cell.mark}
                      <span class={['day-mark', { end: cell.mark.end, tick: cell.mark.tick }]}>
                        {#if cell.mark.tick}
                          <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
                            <path
                              d="M3.2 8.4l3 3 6.6-6.8"
                              fill="none"
                              stroke="currentColor"
                              stroke-width="1.8"
                              stroke-linecap="round"
                              stroke-linejoin="round"
                            />
                          </svg>
                        {:else}
                          {cell.mark.text}
                        {/if}
                      </span>
                    {/if}
                  </button>
                </td>
              {:else}
                <td class="pad"></td>
              {/if}
            {/each}
          </tr>
        {/each}
      </tbody>
    </table>
  {:else if stock && mode === 'activity'}
    <div class="stock-summary">
      <div><strong>{activityDays.length}</strong><span>dates saved</span></div>
      <div><strong>{activityTotal}</strong><span>photos</span></div>
    </div>
    {#if activityDays.length}
      <div class="activity-days" bind:this={activityListEl}>
        {#each activityMonths as group (group.key)}
          <section class="activity-month" aria-label={group.label}>
            <h4>
              <span>{group.label}</span>
              <small>
                {group.days.length} date{group.days.length === 1 ? '' : 's'} · {group.photos} photos
              </small>
            </h4>
            <ol>
              {#each group.days as day (day.date)}
                <li class={{ current: day.date === current, selected: day.date === selectedDate }}>
                  <button
                    class="activity-row-button"
                    type="button"
                    data-date={day.date}
                    tabindex={day.date === activityFocusDate ? 0 : -1}
                    onkeydown={(event) => handleActivityKey(event, day.index)}
                    oncontextmenu={(event) => dayMenu(event, day.date)}
                    aria-pressed={day.date === selectedDate}
                    onclick={() => toggleDate(day.date)}
                  >
                    <time datetime={day.date}>{dayInMonth(day.date)}</time>
                    <span class="bar">
                      <span style:width={`${(day.photos / activityMost) * 100}%`}></span>
                    </span>
                    <span class="activity-span">{day.span}</span>
                    <strong>{day.photos}</strong>
                  </button>
                </li>
              {/each}
            </ol>
          </section>
        {/each}
      </div>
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
