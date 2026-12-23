<script>
  import { tick, untrack } from 'svelte';
  import Icon from './Icon.svelte';
  import { callGo, photoURL } from './bridge.js';
  import { dayInMonth, longDate, monthName, shortDate } from './dates.js';
  import {
    countActivity,
    countChat,
    expects,
    filesOn,
    isoDate,
    isWeekend,
    shiftDate
  } from './stock.js';
  import { useContextMenu } from './menu.js';

  // The calendar of what the save folder holds, for every mode. refresh changes
  // whenever the folder may have changed, such as after a save. gaps is what
  // takeGaps found in the same stocktake. monthFolders offers to move files into
  // month folders; busy disables mutations. photos shows the saved photos behind
  // the marks, and postCounts the number of posts beside that of the photos.
  // details lists the days of an activity or the chat in place of the calendar, and
  // onDetails asks for one or the other. skipWeekends and skipHolidays say which
  // attendance days a run expects. newDays are the ones the last run added to.
  let {
    mode,
    folder,
    today,
    gaps,
    current = '',
    readingSides = { signIn: true, signOut: true },
    refresh = 0,
    monthFolders = false,
    busy = false,
    photos = false,
    postCounts = false,
    details = false,
    skipWeekends = true,
    skipHolidays = true,
    selectedDate = '',
    newDays = new Set(),
    onSelect = () => {},
    onLoaded = () => {},
    onDetails = () => {},
    onUseDate = () => {},
    onCopy = () => {}
  } = $props();

  const openMenu = useContextMenu();
  let calendarEl = $state(null);
  let listEl = $state(null);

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
  function pad(value) {
    return String(value).padStart(2, '0');
  }

  $effect(() => {
    void [mode, folder, refresh];
    load();
  });

  // Reset folder-scoped messages when switching folder or mode.
  $effect(() => {
    void [mode, folder];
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
    const days = (mode === 'attendance' ? result?.attendance : result?.activity) ?? [];
    return monthOf((busy && current) || days[days.length - 1]?.date);
  }

  function jumpToLatest() {
    if (!stock) return;
    month = defaultMonth(stock);
  }

  function shiftMonth(step) {
    const next = new Date(month.year, month.month + step, 1);
    month = { year: next.getFullYear(), month: next.getMonth() };
  }

  // The weeks slide in from the side the new month is on.
  let drawnMonth = '';
  $effect(() => {
    const next = shownMonth;
    const previous = drawnMonth;
    drawnMonth = next;
    if (!previous || !next || previous === next) return;
    if (matchMedia('(prefers-reduced-motion: reduce)').matches) return;
    calendarEl?.tBodies[0]?.animate(
      [{ opacity: 0, translate: next > previous ? '20px 0' : '-20px 0' }, {}],
      { duration: 180, easing: 'cubic-bezier(0.2, 0, 0, 1)' }
    );
  });

  function monthKey(shown) {
    return `${shown.year}-${pad(shown.month + 1)}`;
  }

  let holidays = $derived(new Map((stock?.holidays ?? []).map((day) => [day.date, day.name])));
  let byDate = $derived(
    new Map(
      ((mode === 'attendance' ? stock?.attendance : stock?.activity) ?? []).map((day) => [
        day.date,
        day
      ])
    )
  );
  let missingSet = $derived(new Set(gaps.missing));
  let halfSet = $derived(new Set(gaps.half));
  // The arrow keys' place in the calendar, when no day is selected.
  let cursor = $state('');

  // The one calendar day in the Tab order: the selected date, else where the
  // arrow keys left off, else today, else the first of the shown month.
  let focusDate = $derived.by(() => {
    if (!month) return '';
    const prefix = `${month.year}-${pad(month.month + 1)}-`;
    if (selectedDate.startsWith(prefix)) return selectedDate;
    if (cursor.startsWith(prefix)) return cursor;
    if (today.startsWith(prefix)) return today;
    return `${prefix}01`;
  });

  // Brings a day into sight, in the calendar or the list.
  export async function reveal(date) {
    month = monthOf(date);
    await tick();
    (listed ? listEl : calendarEl)
      ?.querySelector(`[data-date="${date}"]`)
      ?.scrollIntoView({ block: 'nearest' });
  }

  // Shows the next date of a kind after the selected one, newest first,
  // wrapping to the newest.
  export function jumpToGap(kind) {
    showNext(gaps[kind]);
  }

  function showNext(dates) {
    if (!dates.length) return false;
    const index = dates.indexOf(selectedDate);
    const next = dates[(index + 1) % dates.length];
    month = monthOf(next);
    onSelect(next);
    return true;
  }

  // Actions the command palette runs. Each returns false when it does not
  // apply to what the folder holds.
  export function nextGap() {
    if (mode !== 'attendance') return false;
    return showNext([...gaps.missing, ...gaps.half].sort().reverse());
  }

  export function moveIntoMonths() {
    if (!unfiled || busy || moving) return false;
    moveIntoMonthFolders();
    return true;
  }

  let shownMonth = $derived(month ? monthKey(month) : '');

  // The months to pick from, newest first: the first saved month to this one,
  // and the shown one when the arrows went past either end.
  let monthChoices = $derived.by(() => {
    const ends = [today.slice(0, 7), shownMonth, byDate.keys().next().value?.slice(0, 7)];
    const known = ends.filter(Boolean).sort();
    const list = [];
    for (let key = known[known.length - 1]; key >= known[0];) {
      list.push(key);
      const [year, number] = key.split('-').map(Number);
      key = monthKey({ year: number === 1 ? year - 1 : year, month: (number + 10) % 12 });
    }
    return list;
  });

  // Weeks of the shown month, Monday first; null pads the first and last week.
  let weeks = $derived.by(() => {
    if (!month) return [];
    const first = new Date(month.year, month.month, 1);
    const days = new Date(month.year, month.month + 1, 0).getDate();
    const cells = Array((first.getDay() + 6) % 7).fill(null);
    for (let day = 1; day <= days; day++) {
      const key = `${shownMonth}-${pad(day)}`;
      const record = byDate.get(key);
      const cell = { day, key, record, holiday: holidays.get(key) };
      if (mode === 'attendance') cell.halves = dayHalves(key, record);
      cells.push(cell);
    }
    while (cells.length % 7) cells.push(null);
    const rows = [];
    for (let i = 0; i < cells.length; i += 7) rows.push(cells.slice(i, i + 7));
    return rows;
  });

  // The two halves of an attendance day, sign-in over sign-out, or null for a day
  // with nothing to show. state is:
  //   saved   a photo, with its time
  //   noted   a note that the app has no photo
  //   save    still to save
  //   saving  the half a run is on
  //   open    nothing yet, on a day that is not over or that a run is on
  function dayHalves(key, record) {
    const reading = busy && key === current;
    const wanted = missingSet.has(key) || halfSet.has(key);
    const due = key === today && expects(key, holidays, { skipWeekends, skipHolidays });
    if (!record && !reading && !wanted && !due) return null;
    let saving = reading;
    const halves = ['signIn', 'signOut'].map((side) => {
      const entry = record?.[side];
      if (entry?.status === 'photo')
        return { side, state: 'saved', time: entry.time, file: entry.file };
      if (entry) return { side, state: 'noted', word: 'No photo' };
      if (saving && readingSides[side]) {
        saving = false;
        return { side, state: 'saving', word: 'Saving' };
      }
      return wanted && !reading
        ? { side, state: 'save', word: 'To save' }
        : { side, state: 'open' };
    });
    // One word does for a whole day, and it goes under the number.
    if (halves[0].word && halves[0].word === halves[1].word) halves[0].word = '';
    return halves;
  }

  function plural(count, word) {
    return `${count} ${word}${count === 1 ? '' : 's'}`;
  }

  function countDays(days) {
    return mode === 'messages' ? countChat(days) : countActivity(days, postCounts);
  }

  // Beside the month's name, so the headline's total is not taken for the month's.
  let monthSummary = $derived.by(() => {
    const inMonth = (key) => key.startsWith(`${shownMonth}-`);
    const shown = [...byDate.values()].filter((day) => inMonth(day.date));
    if (mode !== 'attendance') {
      const { days, items } = countDays(shown);
      // A number stays with its word when these take two lines.
      return shown.length
        ? [days, items].filter(Boolean).join(', ').replace(/(\d) /g, '$1\u00a0')
        : 'Nothing saved';
    }
    const saved = shown.filter(
      ({ signIn, signOut }) =>
        signIn && signOut && (signIn.status === 'photo' || signOut.status === 'photo')
    ).length;
    const left = [...gaps.missing, ...gaps.half].filter(inMonth).length;
    return `${plural(saved, 'day')} saved${left ? `, ${left} to save` : ''}`;
  });

  // The files of the busiest day in the folder, which the strength of the others is of.
  let activityMost = $derived(Math.max(1, ...(stock?.activity ?? []).map(filesOn)));

  // Attendance has only the calendar, because a list would not show its gaps.
  let listed = $derived(details && mode !== 'attendance');
  const views = [
    { details: false, icon: 'calendar', label: 'Calendar' },
    { details: true, icon: 'list', label: 'Details' }
  ];

  // The day that is selected stays in sight when the view changes.
  $effect(() => {
    void listed;
    untrack(async () => {
      if (!selectedDate) return;
      if (!listed) {
        if (month) month = monthOf(selectedDate);
        return;
      }
      await tick();
      listEl?.querySelector(`[data-date="${selectedDate}"]`)?.scrollIntoView({ block: 'nearest' });
    });
  });

  let listDays = $derived(listed ? [...(stock?.activity ?? [])].reverse() : []);

  // The HH:MM of a photo or document, from a name such as 2026-03-14_110005_003.jpg or
  // 2026-12-21_165901_001_Medicine Form.pdf, or ''.
  function photoClock(file) {
    const match = /^(?:\d{2}\/)?\d{4}-\d{2}-\d{2}_(\d{2})(\d{2})\d{2}_\d+[._]/.exec(file);
    return match ? `${match[1]}:${match[2]}` : '';
  }

  // The first to last time of a day's files, such as 11:00–16:45.
  function daySpan(day) {
    const clocks = [...(day.files ?? []), ...(day.documents ?? [])]
      .map(photoClock)
      .filter(Boolean)
      .sort();
    if (!clocks.length) return '';
    const first = clocks[0];
    const last = clocks[clocks.length - 1];
    return first === last ? first : `${first}–${last}`;
  }

  // The listed days by month, newest first.
  let listMonths = $derived.by(() => {
    const groups = [];
    for (const day of listDays) {
      const key = day.date.slice(0, 7);
      let group = groups[groups.length - 1];
      if (group?.key !== key) {
        group = { key, days: [] };
        groups.push(group);
      }
      group.days.push({ ...day, span: daySpan(day) });
    }
    return groups;
  });

  // The one listed day in the Tab order: the selected one, else where the arrow
  // keys left off, else the newest.
  let listFocus = $derived(
    [selectedDate, cursor].find((date) => date && listDays.some((day) => day.date === date)) ??
      listDays[0]?.date
  );

  // At least as many photos as a row has room for, so the rest are not loaded:
  // 116px of the row is always taken, and a photo takes 76px with its gap.
  let listWidth = $state(0);
  let stripMost = $derived(Math.max(1, Math.ceil((listWidth - 116) / 76)));

  // Up and Down move between the listed days, Home and End to the ends.
  async function handleListKey(event, date) {
    const index = listDays.findIndex((day) => day.date === date);
    const last = listDays.length - 1;
    const places = {
      ArrowDown: Math.min(last, index + 1),
      ArrowUp: Math.max(0, index - 1),
      Home: 0,
      End: last
    };
    if (!(event.key in places)) return;
    event.preventDefault();
    const target = listDays[places[event.key]].date;
    cursor = target;
    if (selectedDate) onSelect(target);
    await tick();
    listEl?.querySelector(`[data-date="${target}"]`)?.focus();
  }

  const halfIcons = { saved: 'check', noted: 'remove', save: 'priority', saving: 'more' };

  function toggleDate(dateKey) {
    onSelect(selectedDate === dateKey ? '' : dateKey);
  }

  function dayMenu(event, dateKey) {
    openMenu(event, [
      { label: 'Show photos', action: () => onSelect(dateKey) },
      {
        label: {
          attendance: 'Run back to this day',
          activity: 'Use as photo date',
          messages: 'Start from this day'
        }[mode],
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
      target = shiftDate(dateKey, steps[event.key]);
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
    cursor = target;
    if (selectedDate) onSelect(target);
    await tick();
    calendarEl?.querySelector(`[data-date="${target}"]`)?.focus();
  }

  function sideLabel(half, record) {
    const name = half.side === 'signIn' ? 'Sign-in' : 'Sign-out';
    const says = {
      saved: `photo (${half.time})`,
      noted: `no photo, noted (${record?.[half.side]?.time})`,
      save: 'to save',
      saving: 'saving now',
      open: 'nothing yet'
    };
    return `${name}: ${says[half.state]}`;
  }

  // Whether only some of a day's files are new, so that their number says more than
  // the day's own.
  function someNew(day) {
    const count = newDays.get(day?.date);
    return count > 0 && count < filesOn(day);
  }

  // ", 2 new" for a day's label, or that only its posts are.
  function newLabel(date) {
    if (!newDays.has(date)) return '';
    return newDays.get(date) ? `, ${newDays.get(date)} new` : ', new posts';
  }

  // "3 posts" for a day that has photos too, when the setting counts them, or ''.
  function postsBeside(day) {
    return postCounts && day.photos && day.posts?.length ? plural(day.posts.length, 'post') : '';
  }

  // "12 photos", "12 photos, 3 posts", or "2 posts without photos".
  // A day of the chat has "2 photos, 1 document, messages".
  function dayHolds(day) {
    if (mode === 'messages') {
      const documents = day.documents?.length ?? 0;
      return [
        day.photos && plural(day.photos, 'photo'),
        documents && plural(documents, 'document'),
        day.text && 'messages',
        day.partial && 'read only in part',
        day.notSaved?.length && `${day.notSaved.length} not saved`
      ]
        .filter(Boolean)
        .join(', ');
    }
    if (!day.photos && day.posts?.length) {
      return `${plural(day.posts.length, 'post')} without photos`;
    }
    return [plural(day.photos, 'photo'), postsBeside(day)].filter(Boolean).join(', ');
  }

  // What a day's cell shows, in words, for its tooltip and a screen reader.
  function cellLabel(cell) {
    const date = longDate(cell.key);
    let named = cell.holiday ? `${date} (${cell.holiday})` : date;
    if (cell.key === today) named += ', today';
    named += newLabel(cell.key);
    if (mode === 'messages') {
      return `${named}: ${cell.record ? dayHolds(cell.record) : 'nothing saved'}`;
    }
    if (mode === 'activity') {
      const { record } = cell;
      const saved = record?.photos || record?.posts?.length;
      return `${named}: ${saved ? dayHolds(record) : 'nothing saved'}`;
    }
    if (busy && cell.key === current) named += ', being read now';
    if (cell.halves) {
      if (cell.halves.every((half) => half.state === 'save')) return `${named}: to save`;
      return `${named}. ${cell.halves.map((half) => sideLabel(half, cell.record)).join('. ')}.`;
    }
    if (cell.key > today) return `${named}: not yet`;
    if (!expects(cell.key, holidays, { skipWeekends, skipHolidays })) {
      return `${named}: skipped by runs`;
    }
    return `${named}: nothing saved`;
  }
</script>

<!-- A saved photo behind a mark. The day's label already names it, and one that
     does not load leaves the plain fill of a saved day. -->
{#snippet photo(file, width = 240)}
  {#if photos && file}
    <img
      src={photoURL('thumb', folder, file, width, true)}
      alt=""
      loading="lazy"
      decoding="async"
      draggable="false"
      onload={(event) => (event.currentTarget.hidden = false)}
      onerror={(event) => (event.currentTarget.hidden = true)}
    />
  {/if}
{/snippet}

<div
  class={['stocktake', mode === 'attendance' ? mode : 'activity', { photos }]}
  aria-busy={loading}
>
  {#if error}
    <p class="stock-empty">{error}</p>
  {:else if stock}
    <div class="calendar-head">
      {#if listed}
        <h3>All days</h3>
      {:else}
        <select
          aria-label="Month"
          value={shownMonth}
          onchange={(event) => (month = monthOf(`${event.currentTarget.value}-01`))}
        >
          {#each monthChoices as choice (choice)}
            <option value={choice}>{monthName(choice)}</option>
          {/each}
        </select>
        <span class="calendar-summary">{monthSummary}</span>
        {#if shownMonth !== monthKey(defaultMonth(stock))}
          <button class="link-button" type="button" onclick={jumpToLatest}>Latest</button>
        {/if}
        <div class="calendar-steps">
          <button
            class="icon-button"
            type="button"
            onclick={() => shiftMonth(-1)}
            aria-label="Previous month"
            title="Previous month"
          >
            <Icon name="chevronLeft" size={20} />
          </button>
          <button
            class="icon-button"
            type="button"
            onclick={() => shiftMonth(1)}
            aria-label="Next month"
            title="Next month"
          >
            <Icon name="chevronRight" size={20} />
          </button>
        </div>
      {/if}
      {#if mode !== 'attendance'}
        <div class="view-switch" role="group" aria-label="View">
          {#each views as view (view.label)}
            <button
              class={['icon-button', { selected: listed === view.details }]}
              type="button"
              aria-label={view.label}
              aria-pressed={listed === view.details}
              title={view.label}
              onclick={() => onDetails(view.details)}
            >
              <Icon name={view.icon} size={20} />
            </button>
          {/each}
        </div>
      {/if}
    </div>

    {#if listed}
      <div class="day-list" bind:this={listEl} bind:clientWidth={listWidth}>
        {#each listMonths as group (group.key)}
          <section aria-label={monthName(group.key)}>
            {const counts = $derived(countDays(group.days))}
            <h4>
              {monthName(group.key)}
              <small>{[counts.days, counts.items].filter(Boolean).join(', ')}</small>
            </h4>
            <ol>
              {#each group.days as day (day.date)}
                <li class={{ current: day.date === current }}>
                  <button
                    class={['day-row', { new: newDays.has(day.date) }]}
                    type="button"
                    data-date={day.date}
                    tabindex={day.date === listFocus ? 0 : -1}
                    onkeydown={(event) => handleListKey(event, day.date)}
                    oncontextmenu={(event) => dayMenu(event, day.date)}
                    aria-label={`${longDate(day.date)}: ${dayHolds(day)}${day.span ? `, ${day.span}` : ''}${newLabel(day.date)}`}
                    aria-pressed={day.date === selectedDate}
                    onclick={() => toggleDate(day.date)}
                  >
                    <time datetime={day.date}>{dayInMonth(day.date)}</time>
                    {#if photos}
                      <span class="strip" aria-hidden="true">
                        {#each (day.files ?? []).slice(0, stripMost) as file (file)}
                          {@render photo(file, 160)}
                        {/each}
                      </span>
                    {:else}
                      <span class="bar" aria-hidden="true">
                        <span style:width={`${(filesOn(day) / activityMost) * 100}%`}></span>
                      </span>
                    {/if}
                    <span class="day-span">
                      {#if someNew(day)}<span class="day-new">
                          {newDays.get(day.date)} new
                        </span>{/if}
                      {#if postsBeside(day)}<span class="day-posts">{postsBeside(day)}</span>{/if}
                      {#if mode === 'messages'}
                        {#if day.partial}<span class="day-posts">Partial</span>{/if}
                        {day.span || (day.text ? 'Only text' : '')}
                      {:else}
                        {day.photos || !day.posts?.length
                          ? day.span
                          : plural(day.posts.length, 'post')}
                      {/if}
                    </span>
                    <strong>
                      {mode === 'messages'
                        ? filesOn(day) || ''
                        : day.photos || !day.posts?.length
                          ? day.photos
                          : ''}
                    </strong>
                  </button>
                </li>
              {/each}
            </ol>
          </section>
        {:else}
          <p class="stock-empty">
            {mode === 'messages' ? 'No messages' : 'No activity photos'} in this folder yet.
          </p>
        {/each}
      </div>
    {:else}
      <table class="calendar" style:--weeks={weeks.length} bind:this={calendarEl}>
        <colgroup>
          {#each weekdays as weekday, column (weekday)}
            <col class={{ blank: column > 4 && (mode !== 'attendance' || skipWeekends) }} />
          {/each}
        </colgroup>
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
                      {#if cell.halves}
                        <span class="halves" aria-hidden="true">
                          {#each cell.halves as half (half.side)}
                            <span class={['half', half.state]}>
                              {@render photo(half.file)}
                              {#if half.time || half.word}
                                <span class="half-text">{half.time ?? half.word}</span>
                                <Icon name={halfIcons[half.state]} size={16} />
                              {/if}
                            </span>
                          {/each}
                        </span>
                      {:else if mode === 'messages' && cell.record}
                        <span
                          class="heat"
                          style:--heat={filesOn(cell.record) / activityMost}
                          aria-hidden="true"
                        >
                          {#each (cell.record.files ?? []).slice(0, isWeekend(cell.key) ? 1 : 2) as file (file)}
                            {@render photo(file)}
                          {/each}
                        </span>
                        <span class="day-count">
                          {#if filesOn(cell.record)}
                            <strong>{filesOn(cell.record)}</strong>
                            <span>file{filesOn(cell.record) === 1 ? '' : 's'}</span>
                          {:else}
                            <span>
                              {cell.record.text || cell.record.partial ? 'Text' : 'Not saved'}
                            </span>
                            <Icon
                              name={cell.record.text || cell.record.partial
                                ? 'document'
                                : 'priority'}
                              size={16}
                            />
                          {/if}
                        </span>
                        {#if cell.record.partial}
                          <span class="post-count">Partial</span>
                        {/if}
                      {:else if cell.record?.photos}
                        <span
                          class="heat"
                          style:--heat={cell.record.photos / activityMost}
                          aria-hidden="true"
                        >
                          {#each (cell.record.files ?? []).slice(0, isWeekend(cell.key) ? 1 : 2) as file (file)}
                            {@render photo(file)}
                          {/each}
                        </span>
                        <span class="day-count">
                          <strong>{cell.record.photos}</strong>
                          <span>photo{cell.record.photos === 1 ? '' : 's'}</span>
                        </span>
                        {#if postsBeside(cell.record)}
                          <span class="post-count">{postsBeside(cell.record)}</span>
                        {/if}
                      {:else if cell.record?.posts?.length}
                        <span class="day-count">
                          <strong>{cell.record.posts.length}</strong>
                          <span>post{cell.record.posts.length === 1 ? '' : 's'}</span>
                        </span>
                      {/if}
                      <span class="day-number">{cell.day}</span>
                      {#if newDays.has(cell.key)}
                        <span class="new-mark">
                          <span class="new-dot"></span>
                          {#if mode !== 'attendance' && someNew(cell.record)}
                            <span class="new-count">{newDays.get(cell.key)} new</span>
                          {/if}
                        </span>
                      {/if}
                      {#if cell.holiday}<span class="holiday-name">{cell.holiday}</span>{/if}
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
