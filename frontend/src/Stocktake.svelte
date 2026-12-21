<script>
  import { callGo } from './bridge.js';

  // refresh changes whenever the folder may have changed, such as after a save.
  // monthFolders offers to move files into month folders; busy disables mutations.
  let {
    mode,
    folder,
    current = '',
    refresh = 0,
    monthFolders = false,
    busy = false,
    onPickDate = () => {},
    onOpenPath = () => {}
  } = $props();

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

  // Interactive day inspector state.
  let selectedDate = $state('');
  let previews = $state({}); // relPath -> { src, loading, error }
  let deleting = $state('');
  let actionNote = $state('');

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

  $effect(() => {
    void [mode, folder, refresh];
    load();
  });

  // Reset folder-scoped UI messages and selection when switching folder or mode.
  $effect(() => {
    void [mode, folder];
    moved = '';
    actionNote = '';
    selectedDate = '';
    previews = {};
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
    const dates = (result?.attendance ?? []).map((day) => day.date);
    const latest = current || dates[dates.length - 1];
    const date = latest ? new Date(`${latest}T00:00:00`) : new Date();
    return { year: date.getFullYear(), month: date.getMonth() };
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

  function pad(value) {
    return String(value).padStart(2, '0');
  }

  let holidays = $derived(new Map((stock?.holidays ?? []).map((day) => [day.date, day.name])));
  let byDate = $derived(new Map((stock?.attendance ?? []).map((day) => [day.date, day])));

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

  let selectedAttendance = $derived.by(() => {
    if (mode !== 'attendance' || !selectedDate) return null;
    const dateObj = new Date(`${selectedDate}T00:00:00`);
    return {
      date: selectedDate,
      label: dateObj.toLocaleDateString([], {
        weekday: 'long',
        day: 'numeric',
        month: 'long',
        year: 'numeric'
      }),
      holiday: holidays.get(selectedDate) ?? '',
      record: byDate.get(selectedDate) ?? null
    };
  });

  // Load previews for whatever date is currently inspected.
  $effect(() => {
    if (!selectedDate || !folder.trim()) return;
    if (mode === 'attendance') {
      const rec = byDate.get(selectedDate);
      if (rec?.signIn?.status === 'photo' && rec.signIn.file) {
        ensurePreview(rec.signIn.file);
      }
      if (rec?.signOut?.status === 'photo' && rec.signOut.file) {
        ensurePreview(rec.signOut.file);
      }
    } else {
      const day = activityDays.find((d) => d.date === selectedDate);
      for (const file of (day?.files ?? []).slice(0, 8)) {
        ensurePreview(file);
      }
    }
  });

  async function ensurePreview(relPath) {
    if (!relPath || previews[relPath]) return;
    const targetFolder = folder.trim();
    previews = { ...previews, [relPath]: { loading: true, src: '', error: '' } };
    try {
      const src = await callGo('ReadPhotoPreview', targetFolder, relPath);
      previews = { ...previews, [relPath]: { loading: false, src, error: '' } };
    } catch (err) {
      previews = { ...previews, [relPath]: { loading: false, src: '', error: String(err) } };
    }
  }

  function toggleDate(dateKey) {
    actionNote = '';
    selectedDate = selectedDate === dateKey ? '' : dateKey;
  }

  function fullFilePath(relPath) {
    const base = folder.trim().replace(/[\\/]+$/, '');
    return `${base}\\${relPath.replaceAll('/', '\\')}`;
  }

  async function revealFile(relPath) {
    try {
      await callGo('RevealInExplorer', folder.trim(), relPath);
    } catch (err) {
      actionNote = String(err);
    }
  }

  async function deleteNote(relPath) {
    if (busy || deleting) return;
    deleting = relPath;
    actionNote = '';
    try {
      await callGo('DeleteNoPhotoNote', folder.trim(), relPath);
      actionNote = 'Deleted no-photo note. The next run will try this photo again.';
      await load();
    } catch (err) {
      actionNote = String(err);
    } finally {
      deleting = '';
    }
  }

  function pickDateForRun(dateKey) {
    onPickDate(dateKey);
    actionNote =
      mode === 'attendance'
        ? `Set stop date to ${dateKey}.`
        : `Set activity photo date to ${dateKey}.`;
  }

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
        <button class="link-button" type="button" onclick={jumpToLatest}>Latest</button>
      </div>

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
                    current: cell.key === current,
                    selected: cell.key === selectedDate
                  }}
                >
                  <button
                    class="day-button"
                    type="button"
                    title={cellLabel(cell)}
                    aria-label={cellLabel(cell)}
                    aria-pressed={cell.key === selectedDate}
                    onclick={() => toggleDate(cell.key)}
                  >
                    <span class="day-number">{cell.day}</span>
                    {#if cell.holiday}<span class="holiday-name">{cell.holiday}</span>{/if}
                    <span class="sides" aria-hidden="true">
                      <span class={['side', cell.record?.signIn?.status]}></span>
                      <span class={['side', cell.record?.signOut?.status]}></span>
                    </span>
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

    <div class="legend" aria-hidden="true">
      <span><i class="side photo"></i>Photo saved</span>
      <span><i class="side missing"></i>No photo, noted</span>
      <span><i class="side"></i>Nothing saved</span>
      <span><i class="holiday-swatch"></i>Public holiday</span>
      <span>Click any date to inspect photos</span>
    </div>

    {#if selectedAttendance}
      <div
        class="day-inspector"
        role="region"
        aria-label={`Details for ${selectedAttendance.date}`}
      >
        <div class="inspector-head">
          <div>
            <h4>{selectedAttendance.label}</h4>
            {#if selectedAttendance.holiday}
              <span class="inspector-badge">{selectedAttendance.holiday}</span>
            {/if}
          </div>
          <div class="inspector-head-actions">
            <button
              class="button secondary compact"
              type="button"
              disabled={busy}
              onclick={() => pickDateForRun(selectedAttendance.date)}
            >
              Use as stop date
            </button>
            <button
              class="icon-button"
              type="button"
              onclick={() => (selectedDate = '')}
              aria-label="Close day details"
            >
              <svg viewBox="0 0 20 20" width="14" height="14" aria-hidden="true">
                <path
                  d="M5 5l10 10M15 5L5 15"
                  stroke="currentColor"
                  stroke-width="1.8"
                  stroke-linecap="round"
                />
              </svg>
            </button>
          </div>
        </div>

        <div class="inspector-sides">
          {#each [{ title: 'Sign-in', entry: selectedAttendance.record?.signIn }, { title: 'Sign-out', entry: selectedAttendance.record?.signOut }] as slot (slot.title)}
            <div class="inspector-slot">
              <div class="slot-head">
                <strong>{slot.title}</strong>
                {#if slot.entry}
                  <span class="slot-time">{slot.entry.time}</span>
                {/if}
              </div>

              {#if !slot.entry}
                <p class="slot-empty">Nothing saved</p>
              {:else if slot.entry.status === 'photo'}
                <button
                  class="thumb-button"
                  type="button"
                  title="Open photo"
                  onclick={() => onOpenPath(fullFilePath(slot.entry.file))}
                >
                  {#if previews[slot.entry.file]?.src}
                    <img
                      src={previews[slot.entry.file].src}
                      alt={`${slot.title} photo for ${selectedAttendance.date}`}
                    />
                  {:else if previews[slot.entry.file]?.error}
                    <span class="thumb-fallback">Preview unavailable</span>
                  {:else}
                    <span class="thumb-fallback">Loading…</span>
                  {/if}
                </button>
                <div class="slot-meta">
                  <span class="path-text" title={slot.entry.file}>{slot.entry.file}</span>
                  <div class="slot-links">
                    <button
                      class="link-button"
                      type="button"
                      onclick={() => onOpenPath(fullFilePath(slot.entry.file))}
                    >
                      Open
                    </button>
                    <button
                      class="link-button"
                      type="button"
                      onclick={() => revealFile(slot.entry.file)}
                    >
                      Reveal
                    </button>
                  </div>
                </div>
              {:else}
                <div class="slot-missing-card">
                  <span class="slot-missing-label">No photo noted</span>
                  <span class="path-text" title={slot.entry.file}>{slot.entry.file}</span>
                  <div class="slot-links">
                    <button
                      class="button secondary compact"
                      type="button"
                      disabled={busy || deleting === slot.entry.file}
                      onclick={() => deleteNote(slot.entry.file)}
                    >
                      {deleting === slot.entry.file ? 'Deleting…' : 'Delete note to retry'}
                    </button>
                    <button
                      class="link-button"
                      type="button"
                      onclick={() => revealFile(slot.entry.file)}
                    >
                      Reveal
                    </button>
                  </div>
                </div>
              {/if}
            </div>
          {/each}
        </div>

        {#if actionNote}
          <p class="stock-note" role="status">{actionNote}</p>
        {/if}
      </div>
    {/if}
  {:else if stock && mode === 'activity'}
    <div class="stock-summary">
      <div><strong>{activityDays.length}</strong><span>dates saved</span></div>
      <div><strong>{activityTotal}</strong><span>photos</span></div>
    </div>
    {#if activityDays.length}
      <ol class="activity-days">
        {#each activityDays as day (day.date)}
          <li class={{ current: day.date === current, expanded: day.date === selectedDate }}>
            <button
              class="activity-row-button"
              type="button"
              aria-expanded={day.date === selectedDate}
              onclick={() => toggleDate(day.date)}
            >
              <time>{day.date}</time>
              <span class="bar">
                <span style:width={`${(day.photos / activityMost) * 100}%`}></span>
              </span>
              <strong>{day.photos}</strong>
            </button>

            {#if day.date === selectedDate}
              <div class="activity-drawer">
                <div class="activity-drawer-actions">
                  <button
                    class="button secondary compact"
                    type="button"
                    disabled={busy}
                    onclick={() => pickDateForRun(day.date)}
                  >
                    Use as photo date
                  </button>
                  {#if day.files?.length}
                    <button
                      class="link-button"
                      type="button"
                      onclick={() => revealFile(day.files[0])}
                    >
                      Reveal in Explorer
                    </button>
                  {/if}
                </div>
                {#if day.files?.length}
                  <div class="activity-thumbs">
                    {#each day.files.slice(0, 8) as file (file)}
                      <button
                        class="activity-thumb"
                        type="button"
                        title={file}
                        onclick={() => onOpenPath(fullFilePath(file))}
                      >
                        {#if previews[file]?.src}
                          <img src={previews[file].src} alt={file} />
                        {:else}
                          <span class="thumb-fallback">{previews[file]?.error ? '—' : '…'}</span>
                        {/if}
                      </button>
                    {/each}
                    {#if day.files.length > 8}
                      <button
                        class="activity-thumb more"
                        type="button"
                        onclick={() => revealFile(day.files[8])}
                      >
                        +{day.files.length - 8} more
                      </button>
                    {/if}
                  </div>
                {/if}
                {#if actionNote}
                  <p class="stock-note" role="status">{actionNote}</p>
                {/if}
              </div>
            {/if}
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
