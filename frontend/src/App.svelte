<script>
  import { onMount, tick, untrack } from 'svelte';
  import Icon from './Icon.svelte';
  import { callGo, onFolderDrop, onScrapeEvent, openWebPage } from './bridge.js';
  import { opensPicker } from './dateField.js';
  import {
    asSentence,
    dayMonth,
    describeFailure,
    describeGrid,
    describeStep,
    hasClock,
    countSkippedDays,
    describeEvent,
    humaniseDates,
    monthEnd,
    monthName,
    shortDate
  } from './dates.js';
  import Headline from './Headline.svelte';
  import Stocktake from './Stocktake.svelte';
  import SettingsModal from './SettingsModal.svelte';
  import DayInspector from './DayInspector.svelte';
  import CommandPalette from './CommandPalette.svelte';
  import ContextMenu from './ContextMenu.svelte';
  import PhotoViewer from './PhotoViewer.svelte';
  import { provideContextMenu } from './menu.js';
  import { takeGaps, todayISO } from './stock.js';
  import { applyTheme, storedTheme } from './theme.js';

  const SETUP_GUIDE = 'https://github.com/zachczx/little-taps/blob/main/docs/emulator-setup.md';

  function countRetries(count) {
    return `${count} ${count === 1 ? 'retry' : 'retries'}`;
  }

  function formatElapsed(totalSeconds) {
    const mins = Math.floor(totalSeconds / 60);
    const secs = totalSeconds % 60;
    const hrs = Math.floor(mins / 60);
    const remMins = mins % 60;
    const pad2 = (n) => String(n).padStart(2, '0');
    if (hrs > 0) return `${hrs}:${pad2(remMins)}:${pad2(secs)}`;
    return `${pad2(remMins)}:${pad2(secs)}`;
  }

  // Kept up to date, since the window can stay open past midnight.
  let today = $state(todayISO());

  let mode = $state('activity');
  let serial = $state('emulator-5554');
  let adbPath = $state('');
  let devices = $state([]);
  let deviceError = $state('');
  let refreshing = $state(false);
  // Whether the first look for devices is over, so its answer can be shown.
  let devicesChecked = $state(false);
  let activityOutput = $state('');
  let attendanceOutput = $state('');
  let output = $state('');
  let date = $state(todayISO());
  let startTime = $state('11:00:00');
  // A feed run (beta) walks the Activities feed and saves whole months.
  let feed = $state(false);
  let feedMonth = $state(todayISO().slice(0, 7));
  // The oldest month a feed run goes back to, or empty for only feedMonth.
  let feedUntil = $state('');
  let feedOldest = $derived(feedUntil || feedMonth);
  let feedMonths = $derived(
    feedOldest === feedMonth
      ? monthName(feedMonth)
      : `${monthName(feedMonth)} back to ${monthName(feedOldest)}`
  );
  // The day a feed run resumes at, or empty for all days of its months.
  let feedFrom = $state('');
  // Makes a feed run compare photo counts with the save folder and save
  // nothing. It is not kept between sessions, so a run saves by default.
  let feedCheck = $state(false);
  let checking = $derived(mode === 'activity' && feed && feedCheck);
  let until = $state('');
  // The date Save missing days set, until the owner changes it, and the one the
  // current run started with. That run clears it when it finishes.
  let filledUntil = $state('');
  let runFilledUntil = '';
  // What a run was started with beside the form, so Run again asks for the same,
  // and the form's own date then, to see when the owner changes it.
  let runChanges = {};
  let runContinue = $state(false);
  let formUntil = $state('');
  let formContinue = $state(false);
  // The newest day the headline's run was to save, and the older day the app was
  // open on instead, or ''.
  let runNewest = '';
  let startedLate = $state('');
  // The mode and folder whose stocktake has been read, or could not be.
  let stockRead = $state('');
  // The day the current run goes back to, which can differ from the form's.
  let runUntil = $state('');
  let profile = $state('emulator');
  let activityMax = $state(500);
  let attendanceMax = $state(100);
  let maxItems = $derived(mode === 'activity' ? Number(activityMax) : Number(attendanceMax));
  let downloadAttempts = $state(3);
  // The backend takes 0 minutes as off; the UI keeps a switch and remembers the minutes.
  let stallEnabled = $state(true);
  let stallValue = $state(1);
  let stallMinutes = $derived(stallEnabled ? Number(stallValue) : 0);
  let pace = $state(1);
  let photoSource = $state('original');
  let alertMode = $state('toast');
  let skipWeekends = $state(true);
  let skipHolidays = $state(true);
  let continueRun = $state(false);
  let monthFolders = $state(false);
  let settingsOpen = $state(false);
  let theme = $state(storedTheme());
  let stocktakePhotos = $state(false);
  // Follows the setting once the app is ready to store the thumbnails.
  let stocktakePhotosShown = $state(false);
  let stocktakePhotosQueue = Promise.resolve();
  let setupWidth = $state(368);
  let sideWidth = $state(400);
  let doctorList = $state(null);
  let setupCollapsed = $state(false);
  let autoCollapsedSetup = false;
  let draggingSplitter = $state('');
  let sideTab = $state('monitor');
  // The open context menu { x, y, items } and the viewer: { photos, index }
  // for saved photos, or { sources: [{ src, label }], index } for screenshots.
  let menu = $state(null);
  let viewer = $state(null);
  let paletteOpen = $state(false);
  let stocktakeRef = $state(null);
  let repairingDates = $state(false);
  let launchingApp = $state(false);
  // The past run whose log is open in the History tab: { record, text }.
  let historyLog = $state(null);
  // The last preflight screenshot with the points a run would tap on it.
  let preflightShot = $state(null);
  // Finished runs from earlier sessions, newest first.
  let recentRuns = $state([]);
  // Localized confirmation toast at bottom-center.
  let toastNote = $state('');
  let toastNoteTimer = null;
  provideContextMenu((x, y, items) => (menu = { x, y, items }));

  // Preflight (Doctor) check state.
  let checkingDoctor = $state(false);
  let doctorReport = $state(null);

  // The year the save folder is named for, such as 2026, or ''.
  let outputYear = $derived(
    /^\d{4}$/.test(
      output
        .trim()
        .replace(/[\\/]+$/, '')
        .split(/[\\/]/)
        .pop() ?? ''
    )
      ? output
          .trim()
          .replace(/[\\/]+$/, '')
          .split(/[\\/]/)
          .pop()
      : ''
  );

  // A missing-photo question the run is waiting on, or null.
  let question = $state(null);
  let answering = $state(false);
  let capturingShot = $state(false);
  // Readable hides step-by-step progress and file paths; verbose shows all.
  let logMode = $state('readable');
  let questionPanel = $state(null);
  // Bumped when the save folder may have changed, so the stocktake reloads.
  let stockRefresh = $state(0);
  let status = $state('idle');
  let message = $state('');
  let current = $state('');
  let saved = $state(0);
  let alreadyCount = $state(0);
  let skippedCount = $state(0);
  let notedCount = $state(0);
  let retryCount = $state(0);
  let issueCount = $state(0);
  let runStartedAt = $state(0);
  let lastProgressAt = $state(0);
  let sinceProgressSeconds = $state(0);
  // The latest photo the run saved, shown to confirm it saves real photos.
  let lastPhoto = $state(null); // { file, time, src }
  let lastPhotoTimer = null;
  let lastPhotoLoadedAt = 0;
  let lastPhotoLoading = false;
  // The device screen saved with a failed run's diagnostics.
  let failureShot = $state('');
  // Where an activity run for the chosen date would continue.
  let activityForecast = $state(null); // { saved, problem }
  let tipDismissed = $state(false);
  // Attendance dates read in this run, and how far it has to go when a stop
  // date or year folder says where it ends; daysTotal is 0 otherwise.
  let pagesRead = $state(0);
  let daysDone = $state(0);
  let daysTotal = $state(0);
  // The mode of the last run, whose result the monitor shows.
  let runMode = $state('');
  // The months of the last run when it walked the feed, or empty.
  let runFeedMonths = $state('');
  // Whether the last run only checked the saved photos.
  let runCheck = $state(false);
  // The date inspected in the side pane, and the latest stocktake of the folder.
  let selectedDate = $state('');
  let stock = $state(null);
  let elapsedSeconds = $state(0);

  // Newest first, capped so long runs stay responsive; the log file keeps every event.
  const maxShownEvents = 300;
  let events = $state.raw([]);
  let totalEvents = $state(0);
  let nextEventId = 0;
  let logFilter = $state('all');
  let logHovering = $state(false);
  let logScrolled = $state(false);
  let logListEl = $state(null);
  let frozenEvents = $state.raw(null);
  let frozenTotal = $state(0);
  let logFile = $state('');
  let diagnosticsDir = $state('');
  let testingAlert = $state(false);
  // The settings dialog and the viewer make the page inert. The control
  // focused before one opened gets focus back when it closes.
  let overlayOpen = $derived(settingsOpen || paletteOpen || !!viewer);
  let returnFocus = null;
  $effect.pre(() => {
    if (overlayOpen && !returnFocus) {
      returnFocus = document.activeElement;
    } else if (!overlayOpen && returnFocus) {
      const target = returnFocus;
      returnFocus = null;
      queueMicrotask(() => {
        if (target instanceof HTMLElement && target.isConnected) target.focus();
      });
    }
  });
  // Shown in the Settings dialog, where the Test button is.
  let testAlertNote = $state('');
  let settingsLoaded = false;
  let saveTimer = null;
  let saveQueue = Promise.resolve();
  let saveFailed = false;

  let busy = $derived(['starting', 'running', 'stopping'].includes(status));
  let manualDevice = $state(false);
  let selectedDevice = $derived(devices.find((device) => device.serial === serial));
  let ready = $derived(selectedDevice?.state === 'device');
  let showDeviceInput = $derived(manualDevice || !devices.length || !selectedDevice);
  let deviceNote = $derived.by(() => {
    if (deviceError) return deviceError;
    if (selectedDevice) return describeState(selectedDevice.state);
    if (devices.length) return 'This device is not connected. Pick a detected device or refresh.';
    return 'No connected device found. Start your emulator, then refresh.';
  });

  // Compact summary of configured preferences shown in the trimmed Setup sidebar.
  let settingsSummary = $derived.by(() => {
    const parts = [];
    if (mode === 'attendance') {
      parts.push(profile === 'pixel8pro' ? 'Pixel 8 Pro (physical)' : 'Pixel 8 Pro emulator');
      if (skipWeekends && skipHolidays) parts.push('Skip weekends & holidays');
      else if (skipWeekends) parts.push('Skip weekends');
      else if (skipHolidays) parts.push('Skip holidays');
      else parts.push('All days');
    }
    if (Number(pace) !== 1) parts.push(`Pace ${Number(pace).toFixed(1)}×`);
    if (monthFolders) parts.push('Month folders');
    if (photoSource === 'recompressed') parts.push('App copy');
    if (alertMode === 'off') parts.push('Alerts off');
    else if (alertMode !== 'toast') parts.push(`Alert: ${alertMode}`);
    if (!parts.length) parts.push(`Max ${maxItems} · Pace 1.0× · Windows toast`);
    return parts.join(' · ');
  });

  let hasCustomSettings = $derived(
    Number(pace) !== 1 ||
      monthFolders ||
      photoSource !== 'original' ||
      alertMode !== 'toast' ||
      !stallEnabled ||
      Number(stallValue) !== 1 ||
      !skipWeekends ||
      !skipHolidays ||
      adbPath.trim() !== ''
  );

  // The item limit is a safety cap, not the amount of work, so the bar fills
  // only when the run knows where it ends; otherwise it stays indeterminate.
  let progressPercent = $derived(
    busy && daysTotal > 0 ? Math.min(100, Math.round((daysDone / daysTotal) * 100)) : null
  );
  let progressText = $derived.by(() => {
    if (progressPercent !== null) {
      const end = runUntil ? shortDate(runUntil) : `the start of the ${outputYear} folder`;
      return `Day ${Math.min(daysDone + 1, daysTotal)} of ${daysTotal}, back to ${end}`;
    }
    if (runMode === 'attendance') {
      return runUntil
        ? 'Measuring once the first date is read'
        : 'No day to go back to is set, so the end is not known';
    }
    if (runCheck) return 'Counting the photos of each post; nothing is saved';
    return 'The number of photos in the app is not known in advance';
  });

  // How the run ended, in one line for the monitor.
  let outcome = $derived.by(() => {
    if (busy || runCheck || !['finished', 'stopped'].includes(status) || !runMode) return null;
    const photos = `${saved} ${saved === 1 ? 'photo' : 'photos'} saved`;
    const reached = runMode === 'attendance' && current ? `, back to ${dayMonth(current)}` : '';
    const late = startedLate
      ? ` The app was open on ${shortDate(startedLate)}, so newer days were not read.`
      : '';
    return { title: runOutcomes[status], text: `${photos}${reached}.${late}` };
  });

  const runOutcomes = { finished: 'Finished', stopped: 'Stopped', error: 'Failed' };

  // What the run is doing now. The readable log leaves these steps out.
  let currentStep = $derived(
    busy && !question
      ? describeStep(events.find((event) => event.kind === 'progress')?.message ?? '')
      : ''
  );

  // The sides the day being read has a time for, so has a photo to save.
  let readingSides = $derived.by(() => {
    const read = events
      .find((event) => event.page)
      ?.message.match(/sign-in "(.*?)", sign-out "(.*?)"/);
    return { signIn: !read || hasClock(read[1]), signOut: !read || hasClock(read[2]) };
  });

  let inspectedRecord = $derived.by(() => {
    if (!selectedDate || !stock) return null;
    if (mode === 'attendance')
      return (stock.attendance ?? []).find((day) => day.date === selectedDate) ?? null;
    return (stock.activity ?? []).find((day) => day.date === selectedDate) ?? null;
  });
  // The stocktake, once it is of the folder and mode on show.
  let shownStock = $derived(
    stock && stock.mode === mode && stock.folder === output.trim() ? stock : null
  );
  let gaps = $derived(takeGaps(shownStock, today, { skipWeekends, skipHolidays }));

  // What the headline's button would save: every gap, only today, or nothing.
  // Activity days have no gaps, since the folder cannot say which days had photos.
  let headlineAction = $derived(
    !shownStock?.attendance.length || gaps.pastYear
      ? ''
      : gaps.count
        ? 'gaps'
        : gaps.todayOpen
          ? 'today'
          : ''
  );
  // A date or a starting point the owner chose for the next run.
  let ownerChose = $derived(
    mode === 'attendance' && (continueRun || (until !== '' && until !== filledUntil))
  );
  // Until the folder is read there is no telling which button should lead.
  let stockLoading = $derived(stockRead !== `${mode}|${output.trim()}`);
  // The one action that is strong green and that Ctrl+Enter runs: the headline's
  // button, Start under the options, Run again after a failure, or none.
  let lead = $derived.by(() => {
    if (busy) return '';
    // A date or starting point set after the failure is for another run, so Start
    // leads for it.
    const sameForm = until === formUntil && continueRun === formContinue;
    if (blocker === 'failed' && resume && (mode === 'activity' || sameForm)) return 'again';
    if (mode === 'activity' || ownerChose) return 'start';
    if (stockLoading) return '';
    if (!shownStock?.attendance.length) return 'start';
    return headlineAction ? 'headline' : '';
  });
  let startLabel = $derived(
    checking ? 'Check photos' : lead === 'start' ? 'Start run' : 'Run with options'
  );

  let inspectedHoliday = $derived(
    (stock?.holidays ?? []).find((day) => day.date === selectedDate)?.name ?? ''
  );

  function selectDate(next) {
    selectedDate = next;
    sideTab = next ? 'day' : 'monitor';
  }

  const modes = [
    { id: 'activity', label: 'Activity', title: 'Activity photos (Ctrl+1)' },
    { id: 'attendance', label: 'Attendance', title: 'Attendance photos (Ctrl+2)' }
  ];

  const sideTabs = [
    { id: 'monitor', label: 'Run monitor' },
    { id: 'day', label: 'Day details' },
    { id: 'history', label: 'History' }
  ];

  // Left and Right move between the side pane's tabs, Home and End to its ends.
  function handleTabKey(event) {
    const index = sideTabs.findIndex((tab) => tab.id === sideTab);
    const last = sideTabs.length - 1;
    const next = {
      ArrowLeft: index ? index - 1 : last,
      ArrowRight: index < last ? index + 1 : 0,
      Home: 0,
      End: last
    }[event.key];
    if (next === undefined) return;
    event.preventDefault();
    sideTab = sideTabs[next].id;
    document.getElementById(`side-tab-${sideTab}`)?.focus();
  }

  function toggleSetup() {
    setupCollapsed = !setupCollapsed;
    autoCollapsedSetup = false;
  }

  function resetSplitter(which) {
    if (which === 'setup') setupWidth = 368;
    else sideWidth = 400;
  }

  function handleSplitterKey(which, event) {
    const step = event.shiftKey ? 32 : 16;
    if (event.key === 'Home') {
      event.preventDefault();
      resetSplitter(which);
      return;
    }
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
    event.preventDefault();
    const dir = event.key === 'ArrowRight' ? 1 : -1;
    if (which === 'setup') {
      setupWidth = Math.min(560, Math.max(280, setupWidth + dir * step));
    } else {
      sideWidth = Math.min(680, Math.max(300, sideWidth - dir * step));
    }
  }

  function startSplitterDrag(which, event) {
    if (event.button !== 0) return;
    event.preventDefault();
    const el = event.currentTarget;
    el.setPointerCapture(event.pointerId);
    draggingSplitter = which;
    const startX = event.clientX;
    const startWidth = which === 'setup' ? setupWidth : sideWidth;
    const onMove = (moveEvent) => {
      const delta = moveEvent.clientX - startX;
      if (which === 'setup') {
        setupWidth = Math.round(Math.min(560, Math.max(280, startWidth + delta)));
      } else {
        sideWidth = Math.round(Math.min(680, Math.max(300, startWidth - delta)));
      }
    };
    const onEnd = () => {
      draggingSplitter = '';
      el.removeEventListener('pointermove', onMove);
      el.removeEventListener('pointerup', onEnd);
      el.removeEventListener('pointercancel', onEnd);
    };
    el.addEventListener('pointermove', onMove);
    el.addEventListener('pointerup', onEnd);
    el.addEventListener('pointercancel', onEnd);
  }

  // The next step after a run stopped or failed. Continue jumps to the
  // earliest saved date, which is where an interrupted run stopped only when
  // nothing older is saved; otherwise a run from the app's date re-reads the
  // saved dates and skips their photos.
  let resume = $derived.by(() => {
    if (busy || !['error', 'stopped'].includes(status) || runMode !== mode) return null;
    if (mode === 'activity' && feed) {
      // The run goes from new to old, so days newer than the one it stopped
      // on are done. It can stop while still passing days newer than feedFrom.
      // A check and a run that saves do not carry on from each other.
      const sameRun = runFeedMonths === feedMonths && runCheck === feedCheck;
      const month = current.slice(0, 7);
      const reached = sameRun && month >= feedOldest && month <= feedMonth ? current : '';
      const from = reached && (!feedFrom || reached < feedFrom) ? reached : feedFrom;
      return {
        label: `Resume ${from ? `from ${shortDate(from)}` : feedMonths}`,
        note: 'Resuming skips the photos already saved.',
        continueRun: false,
        feedFrom: from
      };
    }
    if (mode === 'activity')
      return {
        label: `Resume ${shortDate(date)}`,
        note: 'Open the first unsaved photo in the app first.',
        continueRun: false
      };
    const earliest = stock?.attendance?.[0]?.date;
    if (earliest && current && earliest >= current) {
      return {
        label: `Resume from ${shortDate(earliest)}`,
        note: 'Goes straight back to that date and carries on.',
        continueRun: true
      };
    }
    return {
      label: 'Run again',
      note: 'A new run starts at the date open in the app and skips the photos already saved.',
      continueRun: false
    };
  });

  let runSummary = $derived.by(() => {
    const parts = [serial.trim()];
    if (mode === 'activity' && feed) {
      const range = feedFrom
        ? `${feedMonths}, from ${shortDate(feedFrom)} (beta)`
        : `${feedMonths} (beta)`;
      parts.push(checking ? `check ${range}` : range);
    } else if (mode === 'activity') parts.push(`${shortDate(date)} from ${startTime}`);
    else {
      const end = busy ? runUntil : until;
      parts.push(
        (busy ? runContinue : continueRun) ? 'from the oldest saved day' : "from the app's date"
      );
      parts.push(end ? `back to ${shortDate(end)}` : 'no set end');
    }
    return parts.join(' · ');
  });

  const eventLabels = {
    progress: 'Progress',
    saved: 'Saved',
    retry: 'Retrying',
    warning: 'Warning',
    alert: 'Alert',
    error: 'Error',
    finished: 'Done',
    stopped: 'Stopped',
    question: 'Needs you'
  };
  const eventIcons = {
    saved: 'check',
    finished: 'check',
    retry: 'refresh',
    warning: 'priority',
    alert: 'priority',
    question: 'question',
    error: 'close',
    stopped: 'stop'
  };
  // Progress lines worth keeping in the readable log.
  const readableProgress = /^(Skipped|Already|Reached|Stopped|Starting|Checked)/;

  function isSkippedDays(event) {
    return event.kind === 'progress' && countSkippedDays(event.message) > 0;
  }

  function isAlreadySaved(event) {
    return event.kind === 'progress' && /already saved/i.test(event.message);
  }

  // The line that says where a failed run's diagnostics are. It is a warning to
  // the scraper, but the failure itself is the line to look at.
  function isDiagnosticsNote(event) {
    return event.kind === 'warning' && Boolean(event.diagnosticsDir);
  }

  function isNotedMissing(event) {
    return event.kind === 'warning' && Boolean(event.file && event.file.endsWith('.no-photo.txt'));
  }

  let shouldFreezeLog = $derived(busy && (logHovering || logScrolled));
  $effect(() => {
    if (shouldFreezeLog) {
      untrack(() => {
        if (!frozenEvents) {
          frozenEvents = events;
          frozenTotal = totalEvents;
        }
      });
    } else {
      frozenEvents = null;
      frozenTotal = 0;
    }
  });

  let pendingLogCount = $derived(frozenEvents ? Math.max(0, totalEvents - frozenTotal) : 0);

  function resumeLiveLog() {
    frozenEvents = null;
    frozenTotal = 0;
    logScrolled = false;
    if (logListEl) logListEl.scrollTop = 0;
  }

  function handleLogScroll(event) {
    logScrolled = event.currentTarget.scrollTop > 8;
  }

  function toggleLogFilter(kind) {
    logFilter = logFilter === kind ? 'all' : kind;
  }

  // The preflight check as one verdict, with what failed, what passed and the
  // optional tools that are not installed.
  let doctor = $derived.by(() => {
    if (!doctorReport) return null;
    const items = doctorReport.items.map((item) =>
      item.status === 'ok' && /^not found; optional/.test(item.detail)
        ? { ...item, status: 'absent' }
        : item
    );
    const problems = items.filter((item) => item.status === 'fail' || item.status === 'warn');
    const failed = problems.filter((item) => item.status === 'fail').length;
    const grid = describeGrid(items.find((item) => item.label === 'Attendance grid')?.detail ?? '');
    return {
      ok: !failed,
      title: failed ? 'Not ready to start' : 'Check passed',
      text: failed
        ? ''
        : grid
          ? `The attendance grid is open on ${grid}.`
          : 'Small Wonder is open on the device.',
      problems,
      rest: items.filter((item) => !problems.includes(item)),
      passed: items.filter((item) => item.status === 'ok').length
    };
  });

  // What stops a run from starting or going on, shown at the top of the centre
  // pane. A missing-photo question has a screen of its own there.
  let blocker = $derived.by(() => {
    if (busy) return '';
    if (status === 'error') return 'failed';
    return devicesChecked && !ready ? 'device' : '';
  });

  // The readable log leaves out progress steps, and a result that is already
  // shown above the log. A failure stays, so the log holds it too. Explicit
  // telemetry filters search all events.
  let shownEvents = $derived.by(() => {
    const source = frozenEvents ?? events;
    if (logFilter === 'saved') return source.filter((event) => event.kind === 'saved');
    if (logFilter === 'skipped') return source.filter(isSkippedDays);
    if (logFilter === 'already') return source.filter(isAlreadySaved);
    if (logFilter === 'noted') return source.filter(isNotedMissing);
    if (logFilter === 'retry') return source.filter((event) => event.kind === 'retry');
    if (logFilter === 'issues') {
      return source.filter(
        (event) =>
          ['error', 'alert', 'question'].includes(event.kind) ||
          (event.kind === 'warning' && !isNotedMissing(event) && !isDiagnosticsNote(event))
      );
    }
    if (logMode === 'verbose') return source;
    return source.filter(
      (event) =>
        (event.kind !== 'progress' || readableProgress.test(event.message)) &&
        !(event.kind === status && event.kind !== 'error' && event.message === message) &&
        !(event.kind === 'question' && question)
    );
  });

  // A window that has not run anything shows the last runs in place of a log.
  let showRecent = $derived(
    !busy && !events.length && logFilter === 'all' && recentRuns.length > 0
  );

  let throughputText = $derived.by(() => {
    const parts = [];
    if (saved > 0 && elapsedSeconds >= 2) {
      const rate = elapsedSeconds / saved;
      parts.push(rate >= 10 ? `${Math.round(rate)}s / photo` : `${rate.toFixed(1)}s / photo`);
    }
    if (busy && !question && daysTotal > 0 && daysDone > 0 && elapsedSeconds >= 3) {
      const remainingDays = Math.max(0, daysTotal - daysDone);
      if (remainingDays > 0) {
        const eta = Math.round((elapsedSeconds / daysDone) * remainingDays);
        parts.push(eta < 60 ? 'under a minute left' : `about ${Math.round(eta / 60)} min left`);
      }
    }
    return parts.join(' · ');
  });

  let heartbeatWarn = $derived(
    busy && sinceProgressSeconds >= (stallMinutes > 0 ? Math.min(30, stallMinutes * 30) : 25)
  );

  let heartbeatText = $derived.by(() => {
    if (!busy || question || sinceProgressSeconds < 8) return '';
    if (stallMinutes > 0) {
      return `Last progress ${sinceProgressSeconds}s ago · stall alert at ${stallMinutes * 60}s`;
    }
    return `Last progress ${sinceProgressSeconds}s ago`;
  });

  // What the run log shows and the files behind it, from the button beside its
  // heading.
  function openLogMenu(event) {
    const button = event.currentTarget.getBoundingClientRect();
    const items = [
      {
        label: 'Verbose log',
        checked: logMode === 'verbose',
        action: () => {
          logMode = logMode === 'verbose' ? 'readable' : 'verbose';
          saveSettingsNow();
        }
      },
      {
        label: 'Saved photos only',
        checked: logFilter === 'saved',
        action: () => toggleLogFilter('saved')
      },
      { separator: true },
      { label: 'Open folder', disabled: !output.trim(), action: () => openPath(output) },
      { label: 'Open log', disabled: !logFile, action: () => openPath(logFile) }
    ];
    if (diagnosticsDir) {
      items.push({ label: 'Open diagnostics', action: () => openPath(diagnosticsDir) });
    }
    menu = { x: button.right - 200, y: button.bottom + 4, items };
  }

  // Clear stale Doctor output when device/mode/profile changes.
  $effect(() => {
    void [mode, serial, profile, adbPath];
    doctorReport = null;
    preflightShot = null;
  });

  // Forecast where an activity run would continue, before Start.
  $effect(() => {
    void stockRefresh;
    if (mode !== 'activity' || feed || busy || !output.trim() || !date || !startTime) {
      activityForecast = null;
      return;
    }
    let stale = false;
    callGo('ActivityResume', output.trim(), date, startTime, monthFolders)
      .then((result) => {
        if (!stale) activityForecast = result;
      })
      .catch(() => {
        if (!stale) activityForecast = null;
      });
    return () => (stale = true);
  });

  // Tick elapsed seconds and stall heartbeat while a run is active.
  $effect(() => {
    if (!busy || !runStartedAt) return;
    const tick = () => {
      const now = Date.now();
      elapsedSeconds = Math.max(0, Math.floor((now - runStartedAt) / 1000));
      sinceProgressSeconds = lastProgressAt
        ? Math.max(0, Math.floor((now - lastProgressAt) / 1000))
        : 0;
    };
    tick();
    const timer = setInterval(tick, 1000);
    return () => clearInterval(timer);
  });

  // Opens a device screenshot in the viewer.
  function viewScreenshot(src, label, overlay = null) {
    if (src) viewer = { sources: [{ src, label, overlay }], index: 0 };
  }

  // Opens a file a run saved, given its full path, at full size when it is
  // inside the save folder.
  function viewSavedFile(file, fallbackSrc) {
    const root = output.trim().replaceAll('/', '\\').replace(/\\+$/, '');
    const normal = file.replaceAll('/', '\\');
    if (root && normal.toLowerCase().startsWith(`${root.toLowerCase()}\\`)) {
      viewer = { photos: [normal.slice(root.length + 1).replaceAll('\\', '/')], index: 0 };
    } else {
      viewScreenshot(fallbackSrc, file.split(/[\\/]/).pop());
    }
  }

  // A question can appear below the fold when the panes are stacked.
  $effect(() => {
    if (question && busy && questionPanel) questionPanel.scrollIntoView({ block: 'nearest' });
  });

  let statusText = $derived(
    {
      // The centre pane says when there is no device.
      idle: ready ? 'Ready to start' : devicesChecked ? '' : 'Looking for a device',
      starting: 'Starting',
      running: 'Running',
      stopping: 'Stopping',
      stopped: 'Stopped',
      finished: 'Finished',
      error: 'Needs attention'
    }[status]
  );
  let headerText = $derived(question && busy ? 'Waiting for you' : statusText);

  onMount(() => {
    const unsubscribe = onScrapeEvent(handleEvent);
    const midnight = setInterval(() => (today = todayISO()), 60000);
    const unsubscribeDrop = onFolderDrop((droppedFolder) => {
      if (busy || !droppedFolder) return;
      output = droppedFolder;
      saveSettingsNow();
      flashToast(`Save folder set to ${droppedFolder}`);
    });
    // Read the problem before anything is saved, which replaces a damaged file.
    const settingsProblem = callGo('CheckSettings').then(() => '', String);
    Promise.all([callGo('LoadSettings'), settingsProblem])
      .then(([settings, problem]) => {
        if (problem)
          message = `Your saved settings could not be read, so these are the defaults. ${problem}`;
        mode = settings.mode || 'activity';
        serial = settings.serial || 'emulator-5554';
        adbPath = settings.adbPath || '';
        activityOutput = settings.activityOutput || '';
        attendanceOutput = settings.attendanceOutput || '';
        startTime = settings.startTime || '11:00:00';
        feed = Boolean(settings.activityFeed);
        profile = settings.profile || 'emulator';
        activityMax = settings.activityMax || 500;
        attendanceMax = settings.attendanceMax || 100;
        downloadAttempts = settings.downloadAttempts || 3;
        const loadedStall = settings.stallMinutes ?? 1;
        stallEnabled = loadedStall > 0;
        stallValue = loadedStall > 0 ? loadedStall : 1;
        pace = settings.pace || 1;
        photoSource = settings.photoSource || 'original';
        alertMode = settings.alert || 'toast';
        skipWeekends = !settings.includeWeekends;
        skipHolidays = !settings.includeHolidays;
        continueRun = Boolean(settings.continue);
        monthFolders = Boolean(settings.monthFolders);
        theme = settings.theme || 'system';
        stocktakePhotos = Boolean(settings.stocktakePhotos);
        applyStocktakePhotos();
        logMode = settings.logMode === 'verbose' ? 'verbose' : 'readable';
        tipDismissed = Boolean(settings.notificationTipDismissed);
        if (settings.setupWidth >= 280 && settings.setupWidth <= 560) {
          setupWidth = settings.setupWidth;
        }
        if (settings.sideWidth >= 300 && settings.sideWidth <= 680) {
          sideWidth = settings.sideWidth;
        }
        output = mode === 'activity' ? activityOutput : attendanceOutput;
        settingsLoaded = true;
        refreshDevices();
        loadRecentRuns();
      })
      .catch((error) => {
        message = String(error);
        refreshDevices();
      });
    return () => {
      clearInterval(midnight);
      if (saveTimer) clearTimeout(saveTimer);
      if (toastNoteTimer) clearTimeout(toastNoteTimer);
      if (lastPhotoTimer) clearTimeout(lastPhotoTimer);
      unsubscribeDrop();
      unsubscribe();
    };
  });

  function snapshotSettings() {
    const nextActivityOutput = mode === 'activity' ? output.trim() : activityOutput.trim();
    const nextAttendanceOutput = mode === 'attendance' ? output.trim() : attendanceOutput.trim();
    return {
      mode,
      serial: serial.trim(),
      adbPath: adbPath.trim(),
      activityOutput: nextActivityOutput,
      attendanceOutput: nextAttendanceOutput,
      startTime,
      activityFeed: feed,
      profile,
      activityMax: Number(activityMax),
      attendanceMax: Number(attendanceMax),
      downloadAttempts: Number(downloadAttempts),
      stallMinutes,
      pace: Number(pace),
      photoSource,
      alert: alertMode,
      includeWeekends: !skipWeekends,
      includeHolidays: !skipHolidays,
      continue: continueRun,
      monthFolders,
      theme,
      stocktakePhotos,
      logMode,
      notificationTipDismissed: tipDismissed,
      setupWidth,
      sideWidth
    };
  }

  function scheduleSaveSettings() {
    if (!settingsLoaded) return;
    if (saveTimer) clearTimeout(saveTimer);
    saveTimer = setTimeout(sendSettings, 300);
  }

  function saveSettingsNow() {
    if (!settingsLoaded) return;
    if (saveTimer) clearTimeout(saveTimer);
    sendSettings();
  }

  // Saves one at a time, so an older save never lands after a newer one. A
  // failure is shown once, until a save works again.
  function sendSettings() {
    const settings = snapshotSettings();
    saveQueue = saveQueue
      .then(() => callGo('SaveSettings', settings))
      .then(
        () => (saveFailed = false),
        (error) => {
          if (!saveFailed) flashToast(`Settings were not saved: ${error}`);
          saveFailed = true;
        }
      );
  }

  $effect(() => {
    void [
      mode,
      serial,
      adbPath,
      output,
      startTime,
      feed,
      profile,
      activityMax,
      attendanceMax,
      downloadAttempts,
      stallMinutes,
      pace,
      photoSource,
      alertMode,
      skipWeekends,
      skipHolidays,
      continueRun,
      monthFolders,
      theme,
      setupWidth,
      sideWidth
    ];
    scheduleSaveSettings();
  });

  // The page follows the Theme setting at once; the title bar and window
  // background follow it through the desktop app. It is saved at once, so
  // closing the window straight after does not lose it.
  $effect(() => {
    applyTheme(theme);
    callGo('SetTheme', theme).catch(() => {});
    untrack(saveSettingsNow);
  });

  // Turning the photos off deletes their stored thumbnails. One change is passed
  // on at a time, so the last one wins.
  function applyStocktakePhotos() {
    const on = stocktakePhotos;
    if (!on) stocktakePhotosShown = false;
    stocktakePhotosQueue = stocktakePhotosQueue
      .then(() => callGo('SetStocktakePhotos', on))
      .catch((error) => {
        if (!on) flashToast(`The small copies of the photos were not all deleted: ${error}`);
      })
      .then(() => (stocktakePhotosShown = stocktakePhotos && on));
  }

  function showStocktakePhotos(on) {
    stocktakePhotos = on;
    applyStocktakePhotos();
    saveSettingsNow();
  }

  function chooseMode(next) {
    if (busy || next === mode) return;
    if (mode === 'activity') {
      activityOutput = output;
    } else {
      attendanceOutput = output;
    }
    mode = next;
    output = next === 'activity' ? activityOutput : attendanceOutput;
    saveSettingsNow();
  }

  function describeState(state) {
    if (state === 'unauthorized')
      return 'Allow USB debugging on the device when it asks, then refresh.';
    if (state === 'offline')
      return 'Device is offline. Restart the emulator or reconnect the cable, then refresh.';
    return `Device is ${state}, not ready yet. Refresh once it finishes connecting.`;
  }

  function describeDevice(device) {
    if (device.state === 'device') return `${device.serial} · ready`;
    return `${device.serial} · ${device.state}`;
  }

  function chooseDevice(value) {
    if (value === '') {
      manualDevice = true;
      return;
    }
    manualDevice = false;
    serial = value;
  }

  function pickDetectedDevice() {
    manualDevice = false;
    if (!selectedDevice && devices.length) {
      serial = (devices.find((device) => device.state === 'device') ?? devices[0]).serial;
    }
  }

  // Picks up a device connected while the window was in the background, and clears error highlight.
  function handleWindowFocus() {
    today = todayISO();
    callGo('ClearTaskbarAlert').catch(() => {});
    if (settingsLoaded && !busy && !refreshing) refreshDevices();
  }

  async function refreshDevices() {
    if (refreshing) return;
    refreshing = true;
    deviceError = '';
    try {
      devices = await callGo('ListDevices', adbPath);
      const selectedReady = devices.some(
        (device) => device.serial === serial && device.state === 'device'
      );
      if (!selectedReady && devices.length === 1 && devices[0].state === 'device') {
        serial = devices[0].serial;
      }
    } catch (error) {
      devices = [];
      deviceError = String(error);
    } finally {
      refreshing = false;
      devicesChecked = true;
    }
  }

  // The result can land below the fold, so it is scrolled into view.
  async function runDoctor() {
    if (checkingDoctor || busy) return;
    checkingDoctor = true;
    try {
      doctorReport = await callGo('RunDoctor', mode, serial.trim(), adbPath.trim(), profile);
      const device = doctorReport?.items?.find((item) => item.label === 'Device');
      if (device?.status === 'ok') capturePreflightShot();
      else preflightShot = null;
    } catch (error) {
      doctorReport = {
        ok: false,
        error: String(error),
        items: [{ status: 'fail', label: 'Check', detail: String(error) }]
      };
    } finally {
      checkingDoctor = false;
    }
    await tick();
    doctorList?.scrollIntoView({ block: 'nearest' });
  }

  // Opens Small Wonder on the device, then checks the screen again once the
  // app has had a moment to come up.
  async function launchApp() {
    if (launchingApp || busy) return;
    launchingApp = true;
    try {
      await callGo('LaunchApp', serial.trim(), adbPath.trim());
      await new Promise((resolve) => setTimeout(resolve, 2500));
      await runDoctor();
    } catch (error) {
      flashToast(String(error));
    } finally {
      launchingApp = false;
    }
  }

  async function refreshQuestionShot() {
    if (!question || capturingShot) return;
    capturingShot = true;
    try {
      const src = await callGo('CaptureScreen', serial.trim(), adbPath.trim());
      if (question) {
        question = { ...question, screenshot: src };
      }
    } catch (error) {
      message = String(error);
    } finally {
      capturingShot = false;
    }
  }

  function handleEvent(event) {
    const item = {
      ...event,
      id: nextEventId++,
      time: new Date().toLocaleTimeString([], { hour12: false })
    };
    events = [item, ...events.slice(0, maxShownEvents - 1)];
    totalEvents += 1;
    if (event.current) current = event.current;
    if (event.page) {
      pagesRead = event.page;
      daysDone = event.daysDone ?? 0;
      daysTotal = event.daysTotal ?? 0;
      lastProgressAt = Date.now();
      sinceProgressSeconds = 0;
    }
    if (event.page === 1 && runNewest && event.current < runNewest) startedLate = event.current;
    if (event.logFile) logFile = event.logFile;
    if (event.diagnosticsDir) diagnosticsDir = event.diagnosticsDir;
    if (event.kind === 'saved') {
      saved += 1;
      lastProgressAt = Date.now();
      sinceProgressSeconds = 0;
      if (event.file) showLastPhoto(event.file, item.time);
    }
    if (event.kind === 'progress') {
      lastProgressAt = Date.now();
      sinceProgressSeconds = 0;
    }
    // The folder comes with the warning just before the error.
    if (event.kind === 'error' && diagnosticsDir) {
      loadFailureShot(diagnosticsDir);
    }
    if (event.kind === 'retry') {
      retryCount += 1;
    }
    if (isAlreadySaved(event)) {
      alreadyCount += 1;
    }
    if (isSkippedDays(event)) {
      skippedCount += countSkippedDays(event.message);
    }
    if (isNotedMissing(event)) {
      notedCount += 1;
    } else if (
      ['error', 'warning', 'alert', 'question'].includes(event.kind) &&
      !isDiagnosticsNote(event)
    ) {
      issueCount += 1;
    }
    if (event.kind === 'question' && event.photo) {
      question = { runId: event.runId, message: event.message, ...event.photo };
    }
    if (
      event.kind === 'saved' ||
      (event.kind === 'warning' && event.file) ||
      ['finished', 'stopped', 'error'].includes(event.kind)
    ) {
      stockRefresh += 1;
    }
    if (event.kind === 'progress' && status === 'starting') status = 'running';
    if (event.kind === 'error') {
      status = 'error';
      message = event.message;
    }
    if (['finished', 'stopped', 'error'].includes(event.kind)) {
      question = null;
      if (viewer?.sources) viewer = null;
      if (autoCollapsedSetup) {
        setupCollapsed = false;
        autoCollapsedSetup = false;
      }
      if (event.kind === 'error') {
        sideTab = 'monitor';
      }
      if (event.kind === 'error' && event.preflight) {
        setupCollapsed = false;
        queueMicrotask(runDoctor);
      }
      loadRecentRuns();
    }
    if (event.kind === 'finished' || event.kind === 'stopped') {
      status = event.kind;
      message = event.message;
    }
    // The run Save missing days started is over, so the next one is a daily run again.
    // One that failed or was stopped keeps the date, to carry on.
    if (event.kind === 'finished' && runFilledUntil && runFilledUntil === filledUntil) {
      until = '';
      filledUntil = '';
    }
  }

  // Loads the first saved photo immediately on the leading edge, then throttles
  // bursts to at most one decode every 1.5 seconds.
  async function fetchLastPhotoPreview(target) {
    lastPhotoLoading = true;
    lastPhotoLoadedAt = Date.now();
    try {
      const src = await callGo('ReadRunPhoto', target);
      if (lastPhoto?.file === target) lastPhoto = { ...lastPhoto, src };
    } catch {
      // The name and time still show; the preview is only a confirmation.
    } finally {
      lastPhotoLoading = false;
      if (lastPhoto && lastPhoto.file !== target) {
        scheduleLastPhotoPreview();
      }
    }
  }

  function scheduleLastPhotoPreview() {
    if (lastPhotoTimer) return;
    const wait = Math.max(0, 1500 - (Date.now() - lastPhotoLoadedAt));
    if (wait === 0 && !lastPhotoLoading) {
      const target = lastPhoto?.file;
      if (target) fetchLastPhotoPreview(target);
      return;
    }
    lastPhotoTimer = setTimeout(
      () => {
        lastPhotoTimer = null;
        const target = lastPhoto?.file;
        if (target) fetchLastPhotoPreview(target);
      },
      Math.max(50, wait)
    );
  }

  function showLastPhoto(file, time) {
    lastPhoto = { file, time, src: lastPhoto?.src ?? '' };
    scheduleLastPhotoPreview();
  }

  // Captures the device screen for the preflight card, with the points the
  // run would tap drawn over it.
  async function capturePreflightShot() {
    const wanted = `${mode}|${profile}|${serial.trim()}`;
    try {
      const [src, overlay] = await Promise.all([
        callGo('CaptureScreen', serial.trim(), adbPath.trim()),
        callGo('TapTargets', mode, profile)
      ]);
      if (wanted === `${mode}|${profile}|${serial.trim()}`) preflightShot = { src, overlay };
    } catch {
      preflightShot = null;
    }
  }

  // Shows the device screen now, from the palette.
  async function captureDeviceScreen() {
    if (!serial.trim()) {
      flashToast('Pick a device first');
      return;
    }
    try {
      const src = await callGo('CaptureScreen', serial.trim(), adbPath.trim());
      viewScreenshot(src, `Device screen · ${serial.trim()}`);
    } catch (error) {
      flashToast(String(error));
    }
  }

  // Sets every photo's capture date and file times from its filename.
  async function repairPhotoDates() {
    if (busy || repairingDates || !output.trim()) return;
    repairingDates = true;
    try {
      const result = await callGo('RetimeFolder', output.trim());
      const parts = [`Repaired ${result.updated} photo date${result.updated === 1 ? '' : 's'}`];
      if (result.skipped) parts.push(`${result.skipped} skipped`);
      if (result.failed) parts.push(`${result.failed} failed`);
      flashToast(parts.join(' · '));
      stockRefresh += 1;
    } catch (error) {
      flashToast(String(error));
    } finally {
      repairingDates = false;
    }
  }

  async function loadRecentRuns() {
    try {
      recentRuns = (await callGo('RecentRuns')) ?? [];
    } catch {
      recentRuns = [];
    }
  }

  async function loadFailureShot(dir) {
    try {
      failureShot = await callGo('ReadDiagnosticsScreenshot', dir);
    } catch {
      failureShot = '';
    }
  }

  function fileName(path) {
    return path.split(/[\\/]/).pop();
  }

  function dismissFailure() {
    status = 'idle';
    message = '';
  }

  function dismissTip() {
    tipDismissed = true;
    saveSettingsNow();
  }

  // Starts the run straight away: the run checks the screen once itself. When
  // that check fails, the itemised preflight check runs to say what to fix.
  // changes are for this run only and leave the form as it is.
  async function start(changes = {}) {
    if (busy || !ready) return;
    today = todayISO();
    const request = { ...runRequest(), ...changes };
    saveSettingsNow();
    if (!setupCollapsed) {
      setupCollapsed = true;
      autoCollapsedSetup = true;
    } else {
      autoCollapsedSetup = false;
    }
    sideTab = 'monitor';
    historyLog = null;
    message = '';
    current = '';
    saved = 0;
    alreadyCount = 0;
    skippedCount = 0;
    notedCount = 0;
    retryCount = 0;
    issueCount = 0;
    pagesRead = 0;
    daysDone = 0;
    daysTotal = 0;
    runMode = mode;
    runUntil = mode === 'attendance' ? request.until : '';
    runChanges = changes;
    runContinue = request.continue;
    formUntil = until;
    formContinue = continueRun;
    runNewest = '';
    startedLate = '';
    runFilledUntil = runUntil && runUntil === filledUntil ? filledUntil : '';
    runFeedMonths = mode === 'activity' && feed ? feedMonths : '';
    runCheck = checking;
    if (lastPhotoTimer) {
      clearTimeout(lastPhotoTimer);
      lastPhotoTimer = null;
    }
    lastPhotoLoadedAt = 0;
    lastPhoto = null;
    failureShot = '';
    elapsedSeconds = 0;
    sinceProgressSeconds = 0;
    const now = Date.now();
    runStartedAt = now;
    lastProgressAt = now;
    events = [];
    totalEvents = 0;
    logFilter = 'all';
    frozenEvents = null;
    frozenTotal = 0;
    logScrolled = false;
    question = null;
    logFile = '';
    diagnosticsDir = '';
    status = 'starting';
    try {
      await callGo('Start', request);
      if (status === 'starting') status = 'running';
    } catch (error) {
      status = 'error';
      message = String(error);
    }
  }

  // The form as the desktop app's Start and CLICommand take it.
  function runRequest() {
    return {
      mode,
      serial: serial.trim(),
      adbPath: adbPath.trim(),
      output: output.trim(),
      date,
      startTime,
      until,
      profile,
      maxItems: Number(maxItems),
      downloadAttempts: Number(downloadAttempts),
      stallMinutes,
      pace: Number(pace),
      photoSource,
      alert: alertMode,
      includeWeekends: !skipWeekends,
      includeHolidays: !skipHolidays,
      continue: continueRun,
      monthFolders,
      feed: mode === 'activity' && feed,
      month: feedMonth,
      feedUntil,
      feedFrom,
      feedCheck: checking
    };
  }

  function flashToast(text) {
    toastNote = text;
    if (toastNoteTimer) clearTimeout(toastNoteTimer);
    toastNoteTimer = setTimeout(() => (toastNote = ''), 2400);
  }

  async function copyText(text, what = 'Copied') {
    try {
      await callGo('CopyText', text);
      flashToast(what);
    } catch (error) {
      flashToast(String(error));
    }
  }

  async function copyCLICommand() {
    try {
      const command = await callGo('CLICommand', runRequest());
      await callGo('CopyText', command);
      flashToast('CLI command copied');
    } catch (error) {
      flashToast(String(error));
    }
  }

  async function revealRunFile(file) {
    try {
      await callGo('RevealRunFile', file);
    } catch (error) {
      flashToast(String(error));
    }
  }

  function eventMenu(menuEvent, event) {
    menuEvent.preventDefault();
    const items = [{ label: 'Copy message', action: () => copyText(event.message) }];
    if (event.file) {
      items.push(
        { label: 'Copy path', action: () => copyText(event.file) },
        { label: 'Reveal in Explorer', action: () => revealRunFile(event.file) }
      );
    }
    if (event.current) {
      items.push({
        label: `Show ${shortDate(event.current)} in the calendar`,
        action: () => selectDate(event.current)
      });
    }
    menu = { x: menuEvent.clientX, y: menuEvent.clientY, items };
  }

  async function stop() {
    if (!busy) return;
    status = 'stopping';
    try {
      await callGo('Stop');
    } catch (error) {
      status = 'error';
      message = String(error);
    }
  }

  async function answerQuestion(answer) {
    if (!question || answering) return;
    answering = true;
    try {
      await callGo('AnswerMissingPhoto', question.runId, answer);
      question = null;
      if (viewer?.sources) viewer = null;
    } catch (error) {
      message = String(error);
    } finally {
      answering = false;
    }
  }

  async function testAlert() {
    testingAlert = true;
    try {
      await callGo('TestAlert', alertMode);
      testAlertNote = 'Test alert sent.';
    } catch (error) {
      testAlertNote = String(error);
    } finally {
      testingAlert = false;
    }
  }

  async function chooseOutput() {
    try {
      const chosen = await callGo('ChooseOutputFolder', output);
      if (chosen) {
        output = chosen;
        saveSettingsNow();
      }
    } catch (error) {
      message = String(error);
    }
  }

  async function openPath(target) {
    try {
      await callGo('OpenPath', target);
    } catch (error) {
      message = String(error);
    }
  }

  function resumeRun() {
    if (!resume || busy) return;
    // Read before feedFrom changes: resume is derived.
    const { continueRun: nextContinue, feedFrom: nextFrom } = resume;
    if (nextFrom !== undefined) feedFrom = nextFrom;
    // It goes back as far as the run it carries on from.
    start({
      ...runChanges,
      continue: nextContinue,
      ...(mode === 'attendance' && { until: runUntil })
    });
  }

  // Saves what the headline says is left, from today back to the earliest gap. The
  // date goes into the options too, unless the owner has one of their own there.
  function saveMissing() {
    if (busy || !ready || !headlineAction) return;
    const reach = headlineAction === 'gaps' ? gaps.target : todayISO();
    if (!until || until === filledUntil) {
      until = reach;
      filledUntil = reach;
    }
    // The date ends the run, so the limit for runs without one must not cut it short.
    const newest = gaps.newest;
    start({ until: reach, continue: false, maxItems: 10000 });
    // Set after start, which clears it, so Run again does not look for it.
    runNewest = newest;
  }

  // What Ctrl+Enter does: whatever is the one strong button.
  function runLead() {
    if (busy || !ready) return;
    if (lead === 'again') resumeRun();
    else if (lead === 'headline') saveMissing();
    else if (lead === 'start') start();
    else if (stockLoading) flashToast('Still reading the save folder');
    else if (gaps.pastYear && gaps.count) flashToast('Set the day to go back to first');
    else flashToast('Nothing left to save. Run with options still starts a run.');
  }

  function pickDateFromStocktake(chosenDate) {
    if (busy) return;
    if (mode === 'activity' && feed) {
      const month = chosenDate.slice(0, 7);
      if (month < feedOldest || month > feedMonth) {
        feedMonth = month;
        feedUntil = '';
      }
      feedFrom = chosenDate;
    } else if (mode === 'activity') {
      date = chosenDate;
    } else {
      until = chosenDate;
      filledUntil = '';
    }
  }

  function formatRunStart(iso) {
    const when = new Date(iso);
    if (Number.isNaN(when.getTime())) return '';
    const day = when.toLocaleDateString('en-GB', {
      weekday: 'short',
      day: 'numeric',
      month: 'short'
    });
    const time = when.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
    return `${day} ${time}`;
  }

  async function showRunLog(record) {
    try {
      const text = await callGo('ReadRunLog', record.logFile);
      historyLog = { record, text };
      sideTab = 'history';
    } catch (error) {
      flashToast(String(error));
    }
  }

  function runMenu(menuEvent, record) {
    menuEvent.preventDefault();
    const items = [{ label: 'Copy save folder path', action: () => copyText(record.output) }];
    if (record.output)
      items.push({ label: 'Open save folder', action: () => openPath(record.output) });
    if (record.logFile)
      items.push({ label: 'Open the log file', action: () => openPath(record.logFile) });
    if (record.diagnosticsDir) {
      items.push({ label: 'Open diagnostics', action: () => openPath(record.diagnosticsDir) });
    }
    menu = { x: menuEvent.clientX, y: menuEvent.clientY, items };
  }

  // Everything the window can do, for the command palette.
  let commands = $derived.by(() => {
    const folderSet = !!output.trim();
    const list = [
      busy
        ? { id: 'stop', group: 'Run', label: 'Stop the run', keys: 'Ctrl+.', run: stop }
        : {
            id: 'start',
            group: 'Run',
            label: checking
              ? 'Check saved photos'
              : lead === 'start'
                ? `Start ${mode} run`
                : 'Run with options',
            keys: lead === 'start' ? 'Ctrl+Enter' : '',
            disabled: !ready,
            detail: ready ? '' : 'Connect a ready device first',
            run: () => start()
          },
      ...(busy || !headlineAction
        ? []
        : [
            {
              id: 'save-missing',
              group: 'Run',
              label: headlineAction === 'gaps' ? 'Save missing days' : 'Save today',
              detail: headlineAction === 'gaps' ? `Goes back to ${shortDate(gaps.target)}` : '',
              keys: lead === 'headline' ? 'Ctrl+Enter' : '',
              disabled: !ready,
              run: saveMissing
            }
          ]),
      ...(blocker === 'failed' && resume
        ? [
            {
              id: 'again',
              group: 'Run',
              label: resume.label,
              detail: resume.note,
              keys: 'Ctrl+Enter',
              disabled: !ready,
              run: resumeRun
            }
          ]
        : []),
      {
        id: 'check',
        group: 'Run',
        label: 'Check the device screen',
        detail: 'Preflight check with the points the run will tap',
        disabled: busy || !ready,
        run: () => {
          setupCollapsed = false;
          runDoctor();
        }
      },
      {
        id: 'capture',
        group: 'Device',
        label: 'Show the device screen',
        disabled: !serial.trim(),
        run: captureDeviceScreen
      },
      {
        id: 'devices',
        group: 'Device',
        label: 'Refresh devices',
        keys: 'F5',
        disabled: busy,
        run: refreshDevices
      },
      {
        id: 'mode-activity',
        group: 'Mode',
        label: 'Switch to Activity',
        keys: 'Ctrl+1',
        disabled: busy || mode === 'activity',
        run: () => chooseMode('activity')
      },
      {
        id: 'mode-attendance',
        group: 'Mode',
        label: 'Switch to Attendance',
        keys: 'Ctrl+2',
        disabled: busy || mode === 'attendance',
        run: () => chooseMode('attendance')
      },
      {
        id: 'next-gap',
        group: 'Calendar',
        label: 'Jump to the next day to save',
        disabled: mode !== 'attendance' || !folderSet,
        run: () => {
          if (!stocktakeRef?.nextGap()) flashToast('No days left to save in this folder');
        }
      },
      {
        id: 'stocktake-photos',
        group: 'Calendar',
        label: stocktakePhotos ? 'Hide photos in the calendar' : 'Show photos in the calendar',
        detail: stocktakePhotos ? 'Deletes the small copies kept on this PC' : '',
        run: () => showStocktakePhotos(!stocktakePhotos)
      },
      {
        id: 'months',
        group: 'Calendar',
        label: 'Move photos into month folders',
        disabled: busy || !monthFolders || !folderSet,
        detail: monthFolders ? '' : 'Turn on month folders in Settings first',
        run: () => {
          if (!stocktakeRef?.moveIntoMonths())
            flashToast('Every photo is already in a month folder');
        }
      },
      {
        id: 'retime',
        group: 'Folder',
        label: 'Repair photo dates from filenames',
        detail: 'Rewrites each photo’s capture date and file times',
        disabled: busy || repairingDates || !folderSet,
        run: repairPhotoDates
      },
      {
        id: 'open-folder',
        group: 'Folder',
        label: 'Open the save folder',
        disabled: !folderSet,
        run: () => openPath(output.trim())
      },
      {
        id: 'choose-folder',
        group: 'Folder',
        label: 'Choose a save folder…',
        disabled: busy,
        run: chooseOutput
      },
      {
        id: 'log',
        group: 'Files',
        label: 'Open the run log',
        disabled: !logFile,
        run: () => openPath(logFile)
      },
      {
        id: 'diagnostics',
        group: 'Files',
        label: 'Open diagnostics',
        disabled: !diagnosticsDir,
        run: () => openPath(diagnosticsDir)
      },
      {
        id: 'cli',
        group: 'Copy',
        label: 'Copy the CLI command',
        detail: 'Runs these options with the command-line scraper',
        disabled: busy,
        run: copyCLICommand
      },
      {
        id: 'setup',
        group: 'View',
        label: setupCollapsed ? 'Show run options' : 'Hide run options',
        keys: 'Ctrl+B',
        run: toggleSetup
      },
      {
        id: 'side',
        group: 'View',
        label: sideTab === 'monitor' ? 'Show day details' : 'Show the run monitor',
        keys: 'Ctrl+3',
        run: () => (sideTab = sideTab === 'monitor' ? 'day' : 'monitor')
      },
      {
        id: 'history',
        group: 'View',
        label: 'Show past runs',
        run: () => (sideTab = 'history')
      },
      {
        id: 'settings',
        group: 'View',
        label: 'Open settings',
        keys: 'Ctrl+,',
        run: () => (settingsOpen = true)
      }
    ];
    return list;
  });

  function isEditableTarget(target) {
    if (!(target instanceof Element)) return false;
    return !!target.closest('input, textarea, select, [contenteditable="true"]');
  }

  function handleKeydown(event) {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k' && !viewer) {
      event.preventDefault();
      if (!settingsOpen) paletteOpen = !paletteOpen;
      return;
    }
    if (menu || viewer || paletteOpen) return;
    if (event.key === 'Escape') {
      if (settingsOpen) {
        event.preventDefault();
        settingsOpen = false;
        return;
      }
      if (!isEditableTarget(event.target)) {
        if (sideTab !== 'monitor') {
          event.preventDefault();
          sideTab = 'monitor';
          return;
        }
        if (selectedDate) {
          event.preventDefault();
          selectedDate = '';
        }
      }
      return;
    }
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'b') {
      if (!settingsOpen) {
        event.preventDefault();
        toggleSetup();
      }
      return;
    }
    if ((event.ctrlKey || event.metaKey) && event.key === '3') {
      if (!settingsOpen) {
        event.preventDefault();
        sideTab = sideTab === 'monitor' ? 'day' : 'monitor';
      }
      return;
    }
    if ((event.ctrlKey || event.metaKey) && event.key === '.') {
      if (busy && status !== 'stopping') {
        event.preventDefault();
        stop();
      }
      return;
    }
    if ((event.ctrlKey || event.metaKey) && (event.key === '1' || event.key === '2')) {
      if (!settingsOpen && !busy) {
        event.preventDefault();
        chooseMode(event.key === '1' ? 'activity' : 'attendance');
      }
      return;
    }
    if ((event.ctrlKey || event.metaKey) && event.key === ',') {
      event.preventDefault();
      settingsOpen = !settingsOpen;
      return;
    }
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter') {
      if (!settingsOpen && !busy && ready) {
        event.preventDefault();
        runLead();
      }
      return;
    }
    if (event.key === 'F5' && !settingsOpen && !busy) {
      event.preventDefault();
      refreshDevices();
      return;
    }
    if (
      question &&
      busy &&
      !answering &&
      !settingsOpen &&
      !viewer &&
      !event.ctrlKey &&
      !event.metaKey &&
      !event.altKey &&
      !isEditableTarget(event.target)
    ) {
      const key = event.key.toLowerCase();
      if (key === 'm') {
        event.preventDefault();
        answerQuestion('missing');
      } else if (key === 'r') {
        event.preventDefault();
        answerQuestion('retry');
      } else if (key === 's') {
        event.preventDefault();
        answerQuestion('stop');
      }
    }
  }

  function handleContextMenu(event) {
    if (!(event.target instanceof Element)) {
      event.preventDefault();
      return;
    }
    if (event.target.closest('input, textarea, .event-list, .path-text, .notice')) {
      return;
    }
    event.preventDefault();
  }
</script>

<svelte:window
  onfocus={handleWindowFocus}
  onkeydown={handleKeydown}
  oncontextmenu={handleContextMenu}
/>

<svelte:head>
  <title>Little Taps</title>
</svelte:head>

<!-- Past runs, newest first, each with its log. -->
{#snippet recentRunList()}
  <div class="recent-runs">
    <ol>
      {#each recentRuns as record, index (index)}
        <li class={`recent-${record.status}`} oncontextmenu={(event) => runMenu(event, record)}>
          <span class="recent-dot" aria-hidden="true"></span>
          <div class="recent-main">
            <strong>{record.mode === 'attendance' ? 'Attendance' : 'Activity'}</strong>
            <span class="recent-figure">{record.saved} saved</span>
            <span class="recent-figure">{formatElapsed(record.seconds)}</span>
            <span class="recent-meta">
              {runOutcomes[record.status] ?? record.status} · {formatRunStart(
                record.started
              )}{record.retries ? ` · ${countRetries(record.retries)}` : ''}
            </span>
            {#if record.status === 'error' && record.message}
              <span class="recent-message" title={describeFailure(record.message)}>
                {describeFailure(record.message)}
              </span>
            {/if}
          </div>
          {#if record.logFile}
            <button class="link-button" type="button" onclick={() => showRunLog(record)}>
              Log
            </button>
          {/if}
        </li>
      {/each}
    </ol>
  </div>
{/snippet}

<!-- The page behind a dialog or the viewer is inert, so Tab stays inside. -->
<div class="app-shell" inert={overlayOpen}>
  <header class="topbar">
    <h1 class="visually-hidden">Little Taps</h1>
    <div class="topbar-left">
      <button
        class={['rail-toggle', { active: !setupCollapsed }]}
        type="button"
        aria-expanded={!setupCollapsed}
        aria-controls="setup-pane"
        onclick={toggleSetup}
        title="Run options (Ctrl+B)"
      >
        <Icon name="panel" size={18} />
        <span>Run options</span>
      </button>
      <div class="mode-switch" role="group" aria-label="What to save">
        {#each modes as choice (choice.id)}
          <button
            type="button"
            class={{ selected: mode === choice.id }}
            aria-pressed={mode === choice.id}
            disabled={busy}
            onclick={() => chooseMode(choice.id)}
            title={choice.title}
          >
            {#if mode === choice.id}
              <Icon name="check" size={16} />
            {/if}
            {choice.label}
          </button>
        {/each}
      </div>
      <div
        class={[
          'run-state',
          {
            active: busy && !question,
            waiting: busy && !!question,
            success: status === 'finished',
            error: status === 'error'
          }
        ]}
        role="status"
      >
        {#if headerText}<span class="state-dot"></span>{headerText}{/if}
      </div>
    </div>

    {#if busy || setupCollapsed}
      <div class="topbar-center" aria-label={busy ? 'Active run summary' : 'Current run options'}>
        <span class="topbar-meta">{runSummary}</span>
        {#if output.trim()}
          <span class="path-text topbar-path keep-end" title={output}><bdi>{output}</bdi></span>
        {/if}
      </div>
    {/if}

    <div class="topbar-actions">
      {#if busy}
        <button
          class="button stop compact topbar-cta"
          type="button"
          onclick={stop}
          disabled={status === 'stopping'}
          title="Stop the run (Ctrl+.)"
        >
          <Icon name="stop" size={20} />
          <span>{status === 'stopping' ? 'Stopping…' : 'Stop run'}</span>
        </button>
      {:else if setupCollapsed && lead === 'start'}
        <button
          class="button primary compact topbar-cta"
          type="button"
          onclick={() => start()}
          disabled={!ready}
          title="Start run (Ctrl+Enter)"
        >
          <Icon name="play" size={20} />
          <span>{startLabel}</span>
        </button>
      {/if}
      <button
        class="palette-trigger"
        type="button"
        onclick={() => (paletteOpen = true)}
        title="Every action, from the keyboard (Ctrl+K)"
        aria-haspopup="dialog"
      >
        <Icon name="search" size={18} />
        <span>Commands</span>
        <kbd>Ctrl+K</kbd>
      </button>
      <button
        class="settings-trigger"
        type="button"
        onclick={() => (settingsOpen = true)}
        title={hasCustomSettings ? 'Settings (Ctrl+,) · some are changed' : 'Settings (Ctrl+,)'}
        aria-label={hasCustomSettings ? 'Settings, some are changed' : 'Settings'}
        aria-haspopup="dialog"
      >
        <Icon name="settings" size={18} />
        {#if hasCustomSettings}
          <span class="settings-dot" aria-hidden="true"></span>
        {/if}
      </button>
    </div>
  </header>

  <main
    class={[
      'workspace',
      {
        'setup-collapsed': setupCollapsed,
        'is-resizing': Boolean(draggingSplitter),
        'monitor-first': (busy && !question) || ['finished', 'stopped'].includes(status)
      }
    ]}
    style:--setup-w={`${setupWidth}px`}
    style:--side-w={`${sideWidth}px`}
  >
    {#if !setupCollapsed}
      <section id="setup-pane" class="setup" aria-labelledby="setup-heading">
        <div class="setup-heading-row">
          <h2 id="setup-heading">Run options</h2>
          {#if busy}
            <span class="setup-readonly-pill">Read-only</span>
          {/if}
        </div>

        <form
          class="setup-form"
          onsubmit={(event) => {
            event.preventDefault();
            start();
          }}
        >
          <div class="setup-scroll">
            <fieldset disabled={busy}>
              <div class="field-group">
                <div class="label-row">
                  <label class="field-label" for="device">Android device</label>
                  {#if showDeviceInput && devices.length}
                    <button class="link-button" type="button" onclick={pickDetectedDevice}>
                      Pick a detected device
                    </button>
                  {/if}
                </div>
                <div class="field-action">
                  {#if showDeviceInput}
                    <input
                      id="device"
                      class="path-input"
                      bind:value={serial}
                      placeholder="emulator-5554"
                      spellcheck="false"
                      autocomplete="off"
                      required
                    />
                  {:else}
                    <select
                      id="device"
                      class="path-input"
                      value={serial}
                      onchange={(event) => chooseDevice(event.currentTarget.value)}
                    >
                      {#each devices as device (device.serial)}
                        <option value={device.serial}>{describeDevice(device)}</option>
                      {/each}
                      <option value="">Enter a serial manually…</option>
                    </select>
                  {/if}
                  <button
                    class={['icon-button', { working: refreshing }]}
                    type="button"
                    onclick={refreshDevices}
                    disabled={refreshing}
                    aria-label="Refresh connected devices"
                    title="Refresh devices (F5)"
                  >
                    <Icon name="refresh" size={16} />
                  </button>
                </div>
              </div>
              <!-- A missing device is said once, at the top of the centre pane. -->
              {#if refreshing && !ready}
                <div class="device-note" role="status">
                  <span class="tiny-dot"></span>
                  Looking for a device
                </div>
              {/if}

              {#if mode === 'activity'}
                <div class="field-group">
                  <label class="switch" for="activity-feed">
                    <input id="activity-feed" type="checkbox" role="switch" bind:checked={feed} />
                    <span class="switch-track" aria-hidden="true"></span>
                    <span class="field-label">
                      Walk the feed <span class="optional">beta</span>
                    </span>
                  </label>
                  <p class="help">
                    {checking
                      ? 'Goes through the posts of these months in the Activities feed without opening them.'
                      : feed
                        ? 'Opens each post of these months in the Activities feed and saves all its photos, named by the post date and time.'
                        : 'Off: saves from the photo open in the app, swiping until the photos repeat.'}
                  </p>
                </div>
              {/if}
              {#if mode === 'activity' && feed}
                <div class="field-group">
                  <label class="switch" for="feed-check">
                    <input id="feed-check" type="checkbox" role="switch" bind:checked={feedCheck} />
                    <span class="switch-track" aria-hidden="true"></span>
                    <span class="field-label">Only check saved photos</span>
                  </label>
                  <p class="help">
                    {feedCheck
                      ? 'Compares how many photos each day has in the app with the save folder. Saves nothing.'
                      : 'Turn on to find days with missing photos, without saving any.'}
                  </p>
                </div>
                <div class="paired-fields">
                  <label class="field-group" for="feed-month">
                    <span class="field-label">Month</span>
                    <input
                      id="feed-month"
                      type="month"
                      {@attach opensPicker}
                      bind:value={feedMonth}
                      oninput={() => {
                        feedFrom = '';
                        if (feedUntil > feedMonth) feedUntil = '';
                      }}
                      required
                    />
                  </label>
                  <div class="field-group">
                    <div class="label-row">
                      <label class="field-label" for="feed-until">
                        Back to {#if !feedUntil}<span class="optional">optional</span>{/if}
                      </label>
                      {#if feedUntil}
                        <button
                          class="link-button"
                          type="button"
                          onclick={() => {
                            feedUntil = '';
                            feedFrom = '';
                          }}
                        >
                          Clear
                        </button>
                      {/if}
                    </div>
                    <div class="date-field" data-empty={feedUntil ? undefined : 'This month only'}>
                      <input
                        id="feed-until"
                        type="month"
                        {@attach opensPicker}
                        max={feedMonth}
                        bind:value={feedUntil}
                        oninput={() => (feedFrom = '')}
                      />
                    </div>
                  </div>
                </div>
                <div class="field-group paired-help">
                  <p class="help">
                    {feedUntil
                      ? `Goes from ${feedMonths} in one run.`
                      : 'Choose an older month to go through several in one run.'}
                  </p>
                </div>
                <div class="field-group">
                  <div class="label-row">
                    <label class="field-label" for="feed-from">
                      Resume from date <span class="optional">optional</span>
                    </label>
                    {#if feedFrom}
                      <button class="link-button" type="button" onclick={() => (feedFrom = '')}>
                        Clear
                      </button>
                    {/if}
                  </div>
                  <div class="date-field" data-empty={feedFrom ? undefined : 'The newest date'}>
                    <input
                      id="feed-from"
                      type="date"
                      {@attach opensPicker}
                      min={feedOldest && `${feedOldest}-01`}
                      max={feedMonth && monthEnd(feedMonth)}
                      bind:value={feedFrom}
                    />
                  </div>
                  <p class="help">
                    {feedFrom
                      ? `${feedCheck ? 'Checks' : 'Saves'} this day and older days. Scroll the feed to this day first to save time.`
                      : 'If the feed already shows the month, starts from the newest date on screen. Scroll above the month first to read all of it.'}
                  </p>
                </div>
              {:else if mode === 'activity'}
                <div class="paired-fields">
                  <label class="field-group" for="activity-date">
                    <span class="field-label">Photo date</span>
                    <input
                      id="activity-date"
                      type="date"
                      {@attach opensPicker}
                      bind:value={date}
                      required
                    />
                  </label>
                  <label class="field-group" for="start-time">
                    <span class="field-label">First photo time</span>
                    <input id="start-time" type="time" step="1" bind:value={startTime} required />
                  </label>
                </div>
                {#if activityForecast}
                  <p
                    class={['help', 'forecast', { problem: activityForecast.problem }]}
                    role="status"
                  >
                    {#if activityForecast.problem}
                      A run would not start: {humaniseDates(activityForecast.problem)}.
                    {:else if activityForecast.saved}
                      {activityForecast.saved} photo{activityForecast.saved === 1 ? '' : 's'} already
                      saved for this date. The run resumes at photo {activityForecast.saved + 1}.
                    {:else}
                      Nothing saved for this date yet. The run starts at photo 1.
                    {/if}
                  </p>
                {/if}
              {:else}
                <div class="field-group">
                  <div class="label-row">
                    <label class="field-label" for="until">
                      Go back to <span class="optional">optional</span>
                    </label>
                    {#if until}
                      <button
                        class="link-button"
                        type="button"
                        onclick={() => {
                          until = '';
                          filledUntil = '';
                        }}
                      >
                        Clear
                      </button>
                    {/if}
                  </div>
                  <div class="date-field" data-empty={until ? undefined : 'No set day'}>
                    <input
                      id="until"
                      type="date"
                      {@attach opensPicker}
                      bind:value={until}
                      oninput={() => (filledUntil = '')}
                    />
                  </div>
                </div>

                <div class="field-group">
                  <label class="switch" for="continue-run">
                    <input
                      id="continue-run"
                      type="checkbox"
                      role="switch"
                      bind:checked={continueRun}
                    />
                    <span class="switch-track" aria-hidden="true"></span>
                    <span class="field-label">Start from the oldest saved day</span>
                  </label>
                  <p class="help">
                    {continueRun
                      ? 'Jumps straight back to the oldest saved day in this folder and carries on from there.'
                      : 'Off: starts from the date the app shows, usually today.'}
                  </p>
                </div>
              {/if}

              <div class="field-group">
                <div class="label-row">
                  <label class="field-label" for="output">Save photos to</label>
                  <span class="optional">or drop a folder</span>
                </div>
                <div class="field-action">
                  <input
                    class="path-input"
                    id="output"
                    title={output}
                    bind:value={output}
                    spellcheck="false"
                    required
                  />
                  <button
                    class="icon-button"
                    type="button"
                    onclick={chooseOutput}
                    aria-label="Browse for a save folder"
                    title="Browse"
                  >
                    <Icon name="folder" size={16} />
                  </button>
                </div>
              </div>

              <div class="settings-summary-bar">
                <span class="settings-summary-text" title={settingsSummary}>{settingsSummary}</span>
                <button class="link-button" type="button" onclick={() => (settingsOpen = true)}>
                  Configure
                </button>
              </div>

              {#if doctor}
                <div class="doctor" role="status" bind:this={doctorList}>
                  {#if preflightShot}
                    <button
                      class="preflight-shot"
                      type="button"
                      onclick={() =>
                        viewScreenshot(
                          preflightShot.src,
                          'Device screen at the preflight check',
                          doctor.ok ? preflightShot.overlay : null
                        )}
                      title="Enlarge the device screen"
                    >
                      <img src={preflightShot.src} alt="Device screen at the preflight check" />
                      <!-- The taps mean nothing on another screen. -->
                      {#if doctor.ok}<svg
                          viewBox={`0 0 ${preflightShot.overlay.width} ${preflightShot.overlay.height}`}
                          preserveAspectRatio="none"
                          aria-hidden="true"
                        >
                          {#each preflightShot.overlay.targets as target (target.label)}
                            <g class="tap-target" transform={`translate(${target.x} ${target.y})`}>
                              <circle r="90" />
                              <path d="M-140 0h90M50 0h90M0 -140v90M0 50v90" />
                            </g>
                          {/each}
                        </svg>{/if}
                    </button>
                  {/if}
                  <div class="doctor-result">
                    <strong class={['doctor-title', doctor.ok ? 'doctor-ok' : 'doctor-fail']}>
                      <span class="doctor-icon" aria-hidden="true">
                        <Icon name={doctor.ok ? 'check' : 'close'} size={16} />
                      </span>
                      <span class="doctor-text">{doctor.title}</span>
                    </strong>
                    {#if doctor.text}<p>{doctor.text}</p>{/if}
                    {#if preflightShot && doctor.ok}
                      <p class="help">
                        The red marks are the points a run taps. Select the picture to enlarge it.
                      </p>
                    {/if}
                    {#if doctor.problems.length}
                      <ul class="doctor-list">
                        {#each doctor.problems as item, idx (idx)}
                          <li>
                            <strong>{item.label}</strong>
                            {asSentence(item.detail)}
                            {#if item.action === 'launch'}
                              <button
                                class="button secondary compact doctor-action"
                                type="button"
                                onclick={launchApp}
                                disabled={launchingApp || checkingDoctor}
                              >
                                {launchingApp ? 'Opening…' : 'Open Small Wonder'}
                              </button>
                            {/if}
                          </li>
                        {/each}
                      </ul>
                    {/if}
                    {#if doctor.rest.length}
                      <details class="doctor-rest">
                        <summary>
                          {doctor.passed}
                          {doctor.passed === 1 ? 'check' : 'checks'} passed
                        </summary>
                        <ul>
                          {#each doctor.rest as item, idx (idx)}
                            <li class={`doctor-${item.status}`}>
                              <span class="doctor-icon" aria-hidden="true">
                                <Icon name={item.status === 'ok' ? 'check' : 'remove'} size={16} />
                              </span>
                              <span class="doctor-text">
                                <strong>{item.label}:</strong>
                                {describeGrid(item.detail)
                                  ? `open on ${describeGrid(item.detail)}`
                                  : item.detail}
                              </span>
                            </li>
                          {/each}
                        </ul>
                      </details>
                    {/if}
                  </div>
                </div>
              {/if}
            </fieldset>
          </div>

          <div class="actions">
            {#if !busy}
              <!-- A passed check has just said that the right screen is open. -->
              {#if !doctor?.ok}<p class="help">
                  {mode === 'activity' && feed
                    ? `Open Activities in the Android app. The run finds the ${feedFrom ? 'date' : 'month'} in the feed.`
                    : mode === 'activity'
                      ? 'Open the first unsaved activity photo in the Android app.'
                      : 'Open the attendance grid in the Android app.'}
                </p>{/if}
              {#if !tipDismissed}
                <p class="help preflight-tip">
                  Turn off app notifications on the device.
                  <button class="link-button" type="button" onclick={dismissTip}>Got it</button>
                </p>
              {/if}
            {/if}
            <div class="actions-row">
              {#if busy}
                <button
                  class="button stop primary-cta"
                  type="button"
                  onclick={stop}
                  disabled={status === 'stopping'}
                >
                  <Icon name="stop" size={20} />
                  <span>{status === 'stopping' ? 'Stopping…' : 'Stop run'}</span>
                  <kbd>Ctrl+.</kbd>
                </button>
              {:else}
                <button
                  class={['button primary-cta', lead === 'start' ? 'primary' : 'secondary']}
                  type="submit"
                  disabled={!ready}
                  aria-describedby={blocker === 'device' ? 'blocker-text' : undefined}
                >
                  <Icon name="play" size={20} />
                  <span>{startLabel}</span>
                  {#if ready && lead === 'start'}<kbd>Ctrl+Enter</kbd>{/if}
                </button>
                <button
                  class="button secondary"
                  type="button"
                  onclick={runDoctor}
                  disabled={checkingDoctor || !ready}
                  title="Check the device and the screen a run starts from"
                >
                  {checkingDoctor ? 'Checking…' : 'Check screen'}
                </button>
              {/if}
            </div>
          </div>
        </form>
      </section>

      <button
        class={['pane-splitter', 'split-left', { dragging: draggingSplitter === 'setup' }]}
        type="button"
        aria-label="Resize run options (Left and Right arrows resize, double-click resets)"
        title="Drag to resize · Double-click to reset"
        onpointerdown={(event) => startSplitterDrag('setup', event)}
        ondblclick={() => resetSplitter('setup')}
        onkeydown={(event) => handleSplitterKey('setup', event)}
      >
        <span class="splitter-line" aria-hidden="true"></span>
      </button>
    {/if}

    <section
      class={['stock-pane', { asking: question && busy }]}
      aria-labelledby={question && busy ? 'question-title' : 'stock-heading'}
    >
      {#if question && busy}
        <div
          class={['question', { 'no-shot': !question.screenshot }]}
          bind:this={questionPanel}
          role="alertdialog"
          aria-labelledby="question-title"
          aria-describedby="question-text"
        >
          <div class="question-head">
            <h2 id="question-title">Is this photo missing in the app?</h2>
            <button
              class="question-refresh"
              type="button"
              disabled={capturingShot}
              onclick={refreshQuestionShot}
            >
              {capturingShot
                ? 'Capturing…'
                : question.screenshot
                  ? 'Refresh screen'
                  : 'Capture screen'}
            </button>
          </div>
          {#if question.screenshot}
            <button
              class="question-shot"
              type="button"
              onclick={() =>
                viewScreenshot(
                  question.screenshot,
                  `Device screen · ${shortDate(question.date)} ${question.side}`
                )}
              title="Click to enlarge screenshot"
            >
              <img src={question.screenshot} alt="Current emulator screen" />
              <span class="shot-zoom-label">Click to enlarge</span>
            </button>
          {/if}

          <div class="question-answer">
            <p id="question-text">
              The {question.side} photo for {shortDate(question.date)} ({question.time}) did not
              download. Check the screen, then choose.
            </p>
            <div class="question-actions">
              <button
                class="button secondary"
                type="button"
                disabled={answering}
                onclick={() => answerQuestion('missing')}
              >
                Photo is missing <kbd>M</kbd>
              </button>
              <button
                class="button secondary"
                type="button"
                disabled={answering}
                onclick={() => answerQuestion('retry')}
              >
                Try again <kbd>R</kbd>
              </button>
              <button
                class="button secondary"
                type="button"
                disabled={answering}
                onclick={() => answerQuestion('stop')}
              >
                Photo is there, stop <kbd>S</kbd>
              </button>
            </div>
            <p class="help">
              "Photo is missing" saves a note with the time and carries on. "Photo is there, stop"
              ends the run and saves diagnostics, to find out why it would not download.
            </p>
          </div>
        </div>
      {:else}
        {#if blocker === 'failed'}
          <div class="blocker failed" role="alert">
            <div class="blocker-text">
              <h2>{runMode === 'activity' ? 'The activity run' : 'The attendance run'} failed</h2>
              <p id="blocker-text">{describeFailure(message)}</p>
              {#if resume}
                <p class="blocker-hint">{ready ? resume.note : 'Connect a ready device first.'}</p>
              {/if}
              <div class="blocker-actions">
                {#if resume}
                  <button
                    class={['button', lead === 'again' ? 'primary' : 'secondary']}
                    type="button"
                    disabled={!ready}
                    onclick={resumeRun}
                  >
                    {resume.label}
                  </button>
                {/if}
                {#if diagnosticsDir}
                  <button
                    class="link-button"
                    type="button"
                    onclick={() => openPath(diagnosticsDir)}
                  >
                    Open diagnostics
                  </button>
                {/if}
                <button class="link-button" type="button" onclick={dismissFailure}>Dismiss</button>
              </div>
            </div>
            {#if failureShot}
              <button
                class="blocker-shot"
                type="button"
                onclick={() => viewScreenshot(failureShot, 'Device screen when the run failed')}
                title="Enlarge the device screen"
              >
                <img src={failureShot} alt="Device screen when the run failed" />
                <span>Enlarge</span>
              </button>
            {/if}
          </div>
        {:else if blocker === 'device'}
          <div class="blocker" role="status">
            <div class="blocker-text">
              <h2>No device ready</h2>
              <p id="blocker-text">{deviceNote}</p>
              <div class="blocker-actions">
                <button
                  class="button attention"
                  type="button"
                  disabled={refreshing}
                  onclick={refreshDevices}
                >
                  {refreshing ? 'Looking…' : 'Refresh devices'}
                </button>
                {#if !devices.length}
                  <button
                    class="link-button"
                    type="button"
                    onclick={() => openWebPage(SETUP_GUIDE)}
                  >
                    How to set up an emulator
                  </button>
                {/if}
              </div>
            </div>
          </div>
        {/if}
        {#if shownStock}
          <Headline
            {mode}
            stock={shownStock}
            {gaps}
            {busy}
            {ready}
            action={headlineAction}
            leads={lead === 'headline'}
            onSave={saveMissing}
            onJump={(kind) => stocktakeRef?.jumpToGap(kind)}
          />
        {:else}
          <h2 id="stock-heading" class="visually-hidden">Saved days</h2>
        {/if}
      {/if}
      <div class="stock-body" hidden={question && busy}>
        <Stocktake
          {mode}
          folder={output}
          {today}
          {gaps}
          {current}
          refresh={stockRefresh}
          {monthFolders}
          {busy}
          photos={stocktakePhotosShown}
          {skipWeekends}
          {skipHolidays}
          {selectedDate}
          bind:this={stocktakeRef}
          onSelect={selectDate}
          {readingSides}
          onLoaded={(next) => {
            stock = next;
            stockRead = `${mode}|${output.trim()}`;
          }}
          onUseDate={pickDateFromStocktake}
          onCopy={(text) => copyText(text)}
        />
      </div>
    </section>

    <button
      class={['pane-splitter', 'split-right', { dragging: draggingSplitter === 'side' }]}
      type="button"
      aria-label="Resize side pane (Left and Right arrows resize, double-click resets)"
      title="Drag to resize · Double-click to reset"
      onpointerdown={(event) => startSplitterDrag('side', event)}
      ondblclick={() => resetSplitter('side')}
      onkeydown={(event) => handleSplitterKey('side', event)}
    >
      <span class="splitter-line" aria-hidden="true"></span>
    </button>

    <section class="side-pane" aria-label="Run monitor and day details">
      <div class="side-tabs" role="tablist" aria-label="Side pane view">
        {#each sideTabs as tab (tab.id)}
          <button
            id={`side-tab-${tab.id}`}
            class="side-tab"
            type="button"
            role="tab"
            aria-selected={sideTab === tab.id}
            aria-controls={`side-panel-${tab.id}`}
            tabindex={sideTab === tab.id ? 0 : -1}
            onclick={() => (sideTab = tab.id)}
            onkeydown={handleTabKey}
            title={tab.id === 'history' ? tab.label : `${tab.label} (Ctrl+3)`}
          >
            <span>{tab.label}</span>
            {#if tab.id === 'monitor' && busy && sideTab !== 'monitor'}
              <span class="side-tab-badge live"><span class="tiny-dot"></span>{saved}</span>
            {:else if tab.id === 'day' && selectedDate}
              <span class="side-tab-badge">{dayMonth(selectedDate)}</span>
            {/if}
          </button>
        {/each}
      </div>

      <div
        id="side-panel-day"
        class="side-body inspector-pane"
        role="tabpanel"
        aria-labelledby="side-tab-day"
        hidden={sideTab !== 'day'}
      >
        {#if selectedDate}
          <DayInspector
            {mode}
            folder={output}
            date={selectedDate}
            record={inspectedRecord}
            holiday={inspectedHoliday}
            {busy}
            onPickDate={pickDateFromStocktake}
            onOpenPath={openPath}
            onView={(photos, index) => (viewer = { photos, index })}
            onCopy={(text) => copyText(text)}
            onChanged={() => (stockRefresh += 1)}
            onClose={() => {
              selectedDate = '';
              sideTab = 'monitor';
            }}
          />
        {:else}
          <div class="empty-events">
            <strong>No date selected</strong>
            <p>Select a day in the calendar to see its photos and notes.</p>
          </div>
        {/if}
      </div>

      <div
        id="side-panel-history"
        class="side-body monitor"
        role="tabpanel"
        aria-labelledby="side-tab-history"
        hidden={sideTab !== 'history'}
      >
        {#if historyLog}
          <div class="history-log">
            <div class="history-log-head">
              <button class="link-button" type="button" onclick={() => (historyLog = null)}>
                ← All runs
              </button>
              <span class="recent-meta">{formatRunStart(historyLog.record.started)}</span>
              <button
                class="link-button"
                type="button"
                onclick={() => openPath(historyLog.record.logFile)}
              >
                Open file
              </button>
            </div>
            <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
            <pre
              tabindex="0"
              aria-label="Run log"
              {@attach (log) => void (log.scrollTop = log.scrollHeight)}>{historyLog.text}</pre>
          </div>
        {:else if recentRuns.length}
          {@render recentRunList()}
        {:else}
          <div class="empty-events">
            <strong>No runs yet</strong>
            <p>Each run is listed here with its log once it ends.</p>
          </div>
        {/if}
      </div>

      <div
        id="side-panel-monitor"
        class="side-body monitor"
        role="tabpanel"
        aria-labelledby="side-tab-monitor"
        hidden={sideTab !== 'monitor'}
      >
        <!-- Its place is kept from the start, so nothing moves when it arrives. -->
        {#if lastPhoto || (busy && !runCheck)}
          <div class="last-photo">
            <button
              class="last-photo-thumb"
              type="button"
              disabled={!lastPhoto?.src}
              onclick={() => viewSavedFile(lastPhoto.file, lastPhoto.src)}
              title="Enlarge the last saved photo"
            >
              {#if lastPhoto?.src}
                <img src={lastPhoto.src} alt="Last saved" />
              {:else}
                <span class="thumb-fallback">{lastPhoto ? 'Loading…' : 'Nothing saved yet'}</span>
              {/if}
            </button>
            <div>
              {#if lastPhoto}
                <span class="path-text" title={lastPhoto.file}>{fileName(lastPhoto.file)}</span>
                <span class="summary-label">{lastPhoto.time}</span>
              {:else}
                <span class="summary-label">The last photo saved shows here.</span>
              {/if}
            </div>
          </div>
        {/if}

        <div class="run-card">
          {#if busy}
            <div class={['progress', { paused: question }]}>
              <span class="progress-step" title={currentStep}>{currentStep || headerText}</span>
              <div
                class={['progress-track', { indeterminate: progressPercent === null }]}
                role="progressbar"
                aria-label="Run progress"
                aria-valuetext={progressText}
                aria-valuenow={progressPercent ?? undefined}
                aria-valuemin="0"
                aria-valuemax="100"
              >
                <div class="progress-fill" style:width={`${progressPercent ?? 0}%`}></div>
              </div>
              <span class="progress-text">
                {progressText}{#if progressPercent !== null}<strong>{progressPercent}%</strong>{/if}
              </span>
            </div>
          {/if}

          {#if message && status !== 'error'}
            <div
              class={['notice', { 'success-message': status === 'finished', outcome }]}
              role="status"
            >
              <p>
                {#if outcome}
                  {#if status === 'finished'}<Icon name="check" size={18} />{/if}
                  {outcome.title}: {outcome.text}{:else}{humaniseDates(message)}{/if}
              </p>
              {#if resume}
                <button
                  class="button secondary compact"
                  type="button"
                  disabled={!ready}
                  onclick={resumeRun}
                >
                  {resume.label}
                </button>
              {/if}
              {#if status === 'finished' && output.trim()}
                <button class="link-button" type="button" onclick={() => openPath(output)}>
                  Open folder
                </button>
              {/if}
            </div>
          {/if}

          <!-- With nothing run yet, the recent runs below say all of this. -->
          {#if busy || events.length || !recentRuns.length}
            <div class="run-summary">
              <div>
                <span class="summary-label">Saved</span>
                <strong>{saved}</strong>
              </div>
              {#if runMode === 'attendance' && (busy || pagesRead)}
                <div>
                  <span class="summary-label">Dates read</span>
                  <strong>{pagesRead}</strong>
                </div>
              {/if}
              {#if current || busy}
                <div>
                  <span class="summary-label">{busy ? 'Current date' : 'Last date'}</span>
                  <strong>{current ? dayMonth(current) : '—'}</strong>
                </div>
              {/if}
              <div>
                <span class="summary-label">Elapsed</span>
                <strong class="summary-time">
                  {runStartedAt ? formatElapsed(elapsedSeconds) : '—'}
                </strong>
              </div>
            </div>{/if}
        </div>

        {#if throughputText || heartbeatText}
          <div class="run-pace-bar" role="status">
            {#if throughputText}<span>{throughputText}</span>{/if}
            {#if heartbeatText}
              <span class={{ 'heartbeat-warn': heartbeatWarn }}>{heartbeatText}</span>
            {/if}
          </div>
        {/if}

        {#if alreadyCount || skippedCount || notedCount || retryCount || issueCount || logFilter !== 'all'}
          <div class="telemetry-strip" role="group" aria-label="Filter run log">
            {#if logFilter !== 'all'}
              <button
                class="telemetry-chip"
                type="button"
                aria-pressed={false}
                onclick={() => (logFilter = 'all')}
              >
                All
              </button>
            {/if}
            {#if alreadyCount}
              <button
                class="telemetry-chip"
                type="button"
                aria-pressed={logFilter === 'already'}
                onclick={() => toggleLogFilter('already')}
              >
                {alreadyCount} already saved
              </button>
            {/if}
            {#if skippedCount}
              <button
                class="telemetry-chip"
                type="button"
                aria-pressed={logFilter === 'skipped'}
                onclick={() => toggleLogFilter('skipped')}
              >
                {skippedCount}
                {skippedCount === 1 ? 'day' : 'days'} skipped
              </button>
            {/if}
            {#if notedCount}
              <button
                class="telemetry-chip"
                type="button"
                aria-pressed={logFilter === 'noted'}
                onclick={() => toggleLogFilter('noted')}
              >
                {notedCount} with no photo
              </button>
            {/if}
            {#if retryCount}
              <button
                class="telemetry-chip"
                type="button"
                aria-pressed={logFilter === 'retry'}
                onclick={() => toggleLogFilter('retry')}
              >
                {countRetries(retryCount)}
              </button>
            {/if}
            {#if issueCount}
              <button
                class="telemetry-chip"
                type="button"
                aria-pressed={logFilter === 'issues'}
                onclick={() => toggleLogFilter('issues')}
              >
                {issueCount}
                {issueCount === 1 ? 'issue' : 'issues'}
              </button>
            {/if}
          </div>
        {/if}

        <div class="event-heading">
          {#if showRecent}
            <h3>Recent runs</h3>
          {:else}
            <h3>Run log</h3>
            <span>
              {totalEvents
                ? totalEvents > events.length
                  ? `${totalEvents} events, latest ${events.length} shown`
                  : `${totalEvents} ${totalEvents === 1 ? 'event' : 'events'}`
                : 'Waiting for a run'}
            </span>
          {/if}
          <button
            class="icon-button"
            type="button"
            onclick={openLogMenu}
            aria-label="Run log options"
            aria-haspopup="menu"
            title="Run log options"
          >
            <Icon name="more" size={18} />
          </button>
        </div>
        {#if shownEvents.length}
          <div
            class="event-list-wrap"
            role="presentation"
            onpointerenter={() => (logHovering = true)}
            onpointerleave={() => (logHovering = false)}
          >
            {#if pendingLogCount > 0}
              <button class="log-freeze-banner" type="button" onclick={resumeLiveLog}>
                {pendingLogCount} new {pendingLogCount === 1 ? 'event' : 'events'} — show latest
              </button>
            {/if}
            <ol
              class="event-list"
              bind:this={logListEl}
              onscroll={handleLogScroll}
              aria-live="polite"
              aria-relevant="additions"
            >
              {#each shownEvents as event (event.id)}
                <li
                  class={`event-${isDiagnosticsNote(event) ? 'progress' : event.kind}`}
                  oncontextmenu={(menuEvent) => eventMenu(menuEvent, event)}
                >
                  <span class="event-icon" aria-hidden="true">
                    <Icon
                      name={isDiagnosticsNote(event) ? 'dot' : (eventIcons[event.kind] ?? 'dot')}
                      size={14}
                    />
                  </span>
                  <div>
                    <p>
                      <span class="visually-hidden">
                        {isDiagnosticsNote(event)
                          ? eventLabels.progress
                          : (eventLabels[event.kind] ?? event.kind)}:
                      </span>
                      {logMode === 'verbose' ? event.message : describeEvent(event)}
                    </p>
                    {#if logMode === 'verbose' && event.file}
                      <small title={event.file}>{event.file}</small>
                    {/if}
                  </div>
                  <time>{event.time}</time>
                </li>
              {/each}
            </ol>
          </div>
        {:else if showRecent}
          {@render recentRunList()}
        {:else}
          <div class="empty-events">
            <div class="empty-lines" aria-hidden="true">
              <span></span><span></span><span></span>
            </div>
            <strong>
              {logFilter !== 'all'
                ? 'No matching events'
                : events.length
                  ? 'Nothing to show yet'
                  : 'Nothing running yet'}
            </strong>
            <p>
              {logFilter !== 'all'
                ? 'Clear the active filter to return to the full run log.'
                : events.length
                  ? 'Progress steps are hidden in the readable log. Turn on Verbose log in the menu above to see them.'
                  : 'Your saved photos, retries, and alerts will appear here.'}
            </p>
          </div>
        {/if}
      </div>
    </section>
  </main>
</div>

<SettingsModal
  open={settingsOpen}
  {busy}
  {outputYear}
  bind:profile
  bind:skipWeekends
  bind:skipHolidays
  bind:monthFolders
  bind:theme
  {stocktakePhotos}
  bind:pace
  bind:alertMode
  bind:stallEnabled
  bind:stallValue
  bind:activityMax
  bind:attendanceMax
  bind:downloadAttempts
  bind:photoSource
  bind:adbPath
  {testingAlert}
  {testAlertNote}
  onTestAlert={testAlert}
  onStocktakePhotos={showStocktakePhotos}
  onClose={() => {
    settingsOpen = false;
    testAlertNote = '';
  }}
/>

{#if toastNote}
  <div class="status-toast" role="status" aria-live="polite">{toastNote}</div>
{:else if repairingDates}
  <div class="status-toast working" role="status" aria-live="polite">
    <span class="toast-spinner" aria-hidden="true"></span>Repairing photo dates…
  </div>
{/if}

{#if viewer}
  <PhotoViewer
    folder={output}
    photos={viewer.photos ?? []}
    sources={viewer.sources ?? []}
    bind:index={viewer.index}
    onOpen={(path) =>
      openPath(`${output.trim().replace(/[\\/]+$/, '')}\\${path.replaceAll('/', '\\')}`)}
    onReveal={(path) => callGo('RevealInExplorer', output.trim(), path).catch(() => {})}
    onCopyPath={(path) =>
      copyText(`${output.trim().replace(/[\\/]+$/, '')}\\${path.replaceAll('/', '\\')}`)}
    onClose={() => (viewer = null)}
  />
{/if}

{#if paletteOpen}
  <CommandPalette {commands} onClose={() => (paletteOpen = false)} />
{/if}

{#if menu}
  <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={() => (menu = null)} />
{/if}
