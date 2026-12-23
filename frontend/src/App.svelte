<script>
  import { onMount, tick, untrack } from 'svelte';
  import Icon from './Icon.svelte';
  import {
    callGo,
    isPicture,
    isVideo,
    onFolderDrop,
    onScrapeEvent,
    openWebPage
  } from './bridge.js';
  import { opensPicker } from './dateField.js';
  import {
    asSentence,
    dayMonth,
    describeFailure,
    describeGrid,
    describeStep,
    hasClock,
    humaniseDates,
    monthEnd,
    monthName,
    shortDate
  } from './dates.js';
  import Headline from './Headline.svelte';
  import { isDiagnosticsNote, logText, modeName, parseRunLog } from './log.js';
  import NewPhotos from './NewPhotos.svelte';
  import RunReport from './RunReport.svelte';
  import Stocktake from './Stocktake.svelte';
  import SettingsModal from './SettingsModal.svelte';
  import DayInspector from './DayInspector.svelte';
  import CommandPalette from './CommandPalette.svelte';
  import ContextMenu from './ContextMenu.svelte';
  import PhotoViewer from './PhotoViewer.svelte';
  import RunSummary from './RunSummary.svelte';
  import { provideContextMenu } from './menu.js';
  import { nextMessages, takeGaps, todayISO } from './stock.js';
  import { checkResult, countPictured, countWarnings, runItem } from './summary.js';
  import { applyTheme, storedTheme } from './theme.js';
  import { dateOf, folderKey, isPost, namedBy, nameOf, savedFiles } from './unseen.js';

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
  let messagesOutput = $state('');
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
  // The date Resume set there, until the owner changes it. It goes when that run
  // finishes or another choice is made, so the next run does not leave days out.
  let filledFrom = '';
  // What a feed run saves: 'all' for photos and the posts themselves, 'posts' for
  // the posts only, each as a screenshot, or 'check' to compare photo counts with the save folder and
  // save nothing. It is not kept between sessions, so a run saves all by default.
  let feedSaves = $state('all');
  let checking = $derived(mode === 'activity' && feed && feedSaves === 'check');
  let postsOnly = $derived(mode === 'activity' && feed && feedSaves === 'posts');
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
  // The first and last day of the chat a messages run saves; without a last one it goes
  // on to the newest message. filledChatFrom is the first day the save folder suggests,
  // which the next stocktake may change until the owner picks another.
  let chatFrom = $state('');
  let chatUntil = $state('');
  let filledChatFrom = $state('');
  // Those of the current or last run, and what the form had then.
  let runChatFrom = $state('');
  let runChatUntil = '';
  let formChatFrom = $state('');
  let formChatUntil = $state('');
  // Where a messages run stopped at its limit of files, in the scraper's words.
  let runLimit = $state('');
  let profile = $state('emulator');
  let activityMax = $state(500);
  let attendanceMax = $state(100);
  let messagesMax = $state(500);
  let maxItems = $derived(
    Number({ activity: activityMax, attendance: attendanceMax, messages: messagesMax }[mode])
  );
  let downloadAttempts = $state(3);
  // The backend takes 0 minutes as off; the UI keeps a switch and remembers the minutes.
  let stallEnabled = $state(true);
  let stallValue = $state(1);
  let stallMinutes = $derived(stallEnabled ? Number(stallValue) || 1 : 0);
  let pace = $state(1);
  let photoSource = $state('original');
  let alertMode = $state('toast');
  // Puts a new photo in the toast that says a run finished.
  let alertPhoto = $state(false);
  let skipWeekends = $state(true);
  let skipHolidays = $state(true);
  let continueRun = $state(false);
  let monthFolders = $state(false);
  // Whether a messages run saves each day as pictures too.
  let chatPictures = $state(true);
  let settingsOpen = $state(false);
  let settingsSection = $state('general');
  let theme = $state(storedTheme());
  let stocktakePhotos = $state(false);
  // Follows the setting once the app is ready to store the thumbnails.
  let stocktakePhotosShown = $state(false);
  let stocktakePhotosQueue = Promise.resolve();
  // Counts the saved posts beside the photos.
  let postCounts = $state(false);
  // Lists the activity days in place of their calendar.
  let activityDetails = $state(false);
  let setupWidth = $state(368);
  let sideWidth = $state(400);
  let doctorList = $state(null);
  // Run options starts closed, since the headline's button needs nothing from it.
  // setupOpen is whether the owner left it open, and is what is saved.
  let setupCollapsed = $state(true);
  let setupOpen = $state(false);
  // What it was needed for when the owner closed it anyway.
  let needDismissed = '';
  let draggingSplitter = $state('');
  let sideTab = $state('log');
  // The open context menu { x, y, items } and the viewer: { photos, index }
  // for saved photos, or { sources: [{ src, label }], index } for screenshots.
  let menu = $state(null);
  let viewer = $state(null);
  let paletteOpen = $state(false);
  let stocktakeRef = $state(null);
  let repairingDates = $state(false);
  let launchingApp = $state(false);
  // The past run open in the History tab, and the last run, which the Log tab shows
  // until this window runs one: { record, events, problem }.
  let historyRun = $state.raw(null);
  let lastRun = $state.raw(null);
  // The last preflight screenshot with the points a run would tap on it.
  let preflightShot = $state(null);
  // Finished runs from earlier sessions, newest first.
  let recentRuns = $state([]);
  let runsLoaded = $state(false);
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
  let runStartedAt = $state(0);
  let lastProgressAt = $state(0);
  let sinceProgressSeconds = $state(0);
  // Counts the pulses of the dot beside the run's state, one for each piece of
  // progress, so a run that has stalled has a still dot.
  const pulseMs = 1400;
  let pulses = $state(0);
  let lastPulseAt = 0;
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
  // How far the run has got, and how far it has to go when a stop
  // date or year folder says where it ends; daysTotal is 0 otherwise.
  let daysDone = $state(0);
  let daysTotal = $state(0);
  // The mode of the last run, whose result the monitor shows.
  let runMode = $state('');
  // The months of the last run when it walked the feed, or empty.
  let runFeedMonths = $state('');
  // Whether the last run only checked the saved photos.
  let runCheck = $state(false);
  // Whether the last run saved only posts.
  let runPosts = $state(false);
  // The date inspected in the side pane, and the latest stocktake of the folder.
  let selectedDate = $state('');
  let stock = $state(null);
  let elapsedSeconds = $state(0);
  // How long the run has waited for answers, which says nothing about its speed.
  let waitedSeconds = $state(0);
  let questionSince = 0;
  // The seconds of work up to the first date read, and up to the newest one.
  let firstPageAt = 0;
  let lastPageAt = $state(0);
  let pagesRead = $state(0);
  // The photos the last run saved, as paths inside the folder it saved to, newest
  // day first as the run went.
  let runPhotos = $state([]);
  let runFolder = $state('');
  // What the run has added so far, and its summary once it is over. A finished run
  // opens the summary, as soon as nothing else is open over the window.
  let runItems = [];
  let runSummary = $state.raw(null);
  let summaryDue = $state(false);
  let summaryOpen = $state(false);
  // Whether the centre pane is of the folder and mode the last run saved to.
  let runHere = $derived(runFolder !== '' && runFolder === output.trim() && runMode === mode);
  // The names of the photos not looked at yet, by save folder. They are kept between
  // starts, so what a run saved while the owner was away is still marked.
  let unseen = $state.raw({});
  // Those looked at since the last run started, as folder|name. They stay in the strip,
  // so that it does not change under the pointer.
  let seenLately = $state.raw(new Set());
  // Hidden during a run, the strip comes back with what is new when the run ends.
  let stripHidden = $state(false);
  let unseenTimer = null;
  let unseenQueue = Promise.resolve();
  let hereKey = $derived(folderKey(output));
  let unseenHere = $derived(new Set(unseen[hereKey] ?? []));
  // Their filenames that a stocktake has held. One it no longer holds was deleted.
  let placedPhotos = new Set();

  // Newest first, capped so very long runs stay responsive; the log file keeps every event.
  const maxShownEvents = 5000;
  let events = $state.raw([]);
  let totalEvents = $state(0);
  let nextEventId = 0;
  let logFile = $state('');
  let diagnosticsDir = $state('');
  let testingAlert = $state(false);
  // The dialogs and the viewer make the page inert. The control
  // focused before one opened gets focus back when it closes.
  let overlayOpen = $derived(settingsOpen || paletteOpen || summaryOpen || !!viewer);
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
  $effect(() => {
    if (!summaryDue || overlayOpen || menu) return;
    summaryDue = false;
    summaryOpen = true;
  });
  // Shown in the Settings dialog, where the Test button is.
  let testAlertNote = $state('');
  let settingsLoaded = false;
  let formLoaded = $state(false);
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
    if (mode === 'messages' && !chatPictures) parts.push('No pictures of messages');
    if (photoSource === 'recompressed') parts.push('App copy');
    if (alertMode === 'off') parts.push('Alerts off');
    else if (alertMode !== 'toast') parts.push(`Alert: ${alertMode}`);
    else if (alertPhoto) parts.push('Photo in toast');
    if (!parts.length) parts.push(`Max ${maxItems} · Pace 1.0× · Windows toast`);
    return parts.join(' · ');
  });

  let hasCustomSettings = $derived(
    Number(pace) !== 1 ||
      monthFolders ||
      !chatPictures ||
      photoSource !== 'original' ||
      alertMode !== 'toast' ||
      alertPhoto ||
      !stallEnabled ||
      Number(stallValue) !== 1 ||
      !skipWeekends ||
      !skipHolidays ||
      adbPath.trim() !== ''
  );

  // The item limit is a safety cap, not the amount of work, so there is a bar only
  // when the run knows where it ends. It is empty until the first date is read.
  let progressPercent = $derived(
    busy && daysTotal > 0 ? Math.min(100, Math.round((daysDone / daysTotal) * 100)) : null
  );
  let progressBar = $derived(
    progressPercent !== null || (runMode === 'attendance' && Boolean(runUntil))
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
    if (runMode === 'messages') {
      return runChatUntil
        ? `Reads up to ${shortDate(runChatUntil)}`
        : 'Reads up to the newest message';
    }
    return `The number of ${runPosts ? 'posts' : 'photos'} in the app is not known in advance`;
  });

  // How the run ended, for the Log tab. Its photos are counted in the figures under
  // it and shown in the centre pane, so they are not repeated here.
  let outcome = $derived.by(() => {
    if (busy || runCheck || !['finished', 'stopped'].includes(status) || !runMode) return '';
    const how = `${modeName(runMode)} ${status}`;
    if (runLimit) return `${how}. ${humaniseDates(runLimit)}.`;
    return startedLate
      ? `${how}. The app was open on ${shortDate(startedLate)}, so newer days were not read.`
      : how;
  });

  const runOutcomes = { finished: 'Finished', stopped: 'Stopped', error: 'Failed' };

  // What the run is doing now: the day it is on with its times, or its step.
  let currentStep = $derived(
    busy && !question
      ? describeStep(
          events.find((event) => event.page && event.current === current)?.message ??
            events.find(
              ({ kind }) => kind === 'progress' || (kind === 'saved' && runMode !== 'attendance')
            )?.message ??
            ''
        )
      : ''
  );

  // The time left, once two days are read and the end is known. It is worked out
  // when a day is reached, so a slow day does not make it climb, and leaves out the
  // walk back to the first day.
  let timeLeft = $derived.by(() => {
    const left = daysTotal - daysDone;
    const worked = lastPageAt - firstPageAt;
    if (!busy || pagesRead < 3 || daysDone < 1 || left < 1 || worked < 1) return '';
    const minutes = Math.round(((worked / daysDone) * left) / 60);
    return minutes < 1 ? 'Under a minute left' : `About ${minutes} min left`;
  });
  // The progress block's first line is short enough for its size: the time left, or
  // the date being read. What the run is doing, which can be long, is under it.
  let progressLead = $derived(
    question || status !== 'running'
      ? headerText
      : timeLeft || (current && shortDate(current)) || headerText
  );
  let progressDetail = $derived.by(() => {
    if (question) return `${shortDate(question.date)}, ${question.side}`;
    const said = `${progressLead}: `;
    if (!currentStep.startsWith(said)) return currentStep;
    const rest = currentStep.slice(said.length);
    return rest[0].toUpperCase() + rest.slice(1);
  });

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
  let filesHere = $derived(savedFiles(shownStock));
  // How many photos of each day have not been looked at. A day with only new pictures
  // of posts is there too, with none.
  let newDays = $derived.by(() => {
    const days = new Map();
    for (const path of filesHere) {
      if (!unseenHere.has(nameOf(path))) continue;
      days.set(dateOf(path), (days.get(dateOf(path)) ?? 0) + (isPost(path) ? 0 : 1));
    }
    return days;
  });
  // The strip has the newest day first, and during a run the photo just saved first.
  let stripPhotos = $derived.by(() => {
    if (stripHidden) return [];
    const kept = filesHere.filter(
      (path) => unseenHere.has(nameOf(path)) || seenLately.has(`${hereKey}|${nameOf(path)}`)
    );
    const place = new Map(busy && runHere ? runPhotos.map((path, i) => [nameOf(path), i]) : []);
    const placed = (path) => place.get(nameOf(path)) ?? -1;
    return kept.sort(
      (a, b) =>
        placed(b) - placed(a) || (dateOf(a) < dateOf(b) ? 1 : dateOf(a) > dateOf(b) ? -1 : 0)
    );
  });

  // Opening a day is looking at its photos. Those that were new keep their mark in the
  // Day tab while it stays open; one saved into it meanwhile stays new.
  let openDay = $derived(
    sideTab === 'day' && selectedDate && shownStock ? `${mode}|${hereKey}|${selectedDate}` : ''
  );
  let openDayNew = $state.raw(new Set());
  $effect(() => {
    if (!openDay) return;
    untrack(() => {
      const names = filesHere
        .filter((path) => dateOf(path) === selectedDate)
        .map(nameOf)
        .filter((name) => unseenHere.has(name));
      openDayNew = new Set(names);
      markSeen(names);
    });
  });
  $effect(() => {
    const path = viewer?.photos?.[viewer.index];
    if (path) untrack(() => markSeen([nameOf(path)]));
  });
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
    const sameForm =
      mode === 'messages'
        ? (chatFrom === formChatFrom || chatFrom === filledChatFrom) && chatUntil === formChatUntil
        : until === formUntil && continueRun === formContinue;
    if (blocker === 'failed' && resume && (mode === 'activity' || sameForm)) return 'again';
    if (mode !== 'attendance' || ownerChose) return 'start';
    if (stockLoading) return '';
    if (!shownStock?.attendance.length) return 'start';
    return headlineAction ? 'headline' : '';
  });
  let startLabel = $derived(
    checking
      ? 'Check photos'
      : postsOnly
        ? 'Save posts'
        : lead === 'start'
          ? 'Start run'
          : 'Run with options'
  );

  let inspectedHoliday = $derived(
    (stock?.holidays ?? []).find((day) => day.date === selectedDate)?.name ?? ''
  );

  function selectDate(next) {
    selectedDate = next;
    sideTab = next ? 'day' : 'log';
  }

  // What the owner can say about a photo that did not download. None is stronger
  // than the others, since they have to look first.
  const answers = [
    {
      id: 'missing',
      key: 'M',
      label: 'Photo is missing',
      text: 'Saves a note with the time, and carries on.'
    },
    {
      id: 'retry',
      key: 'R',
      label: 'Try again',
      text: 'Taps Download once more.'
    },
    {
      id: 'stop',
      key: 'S',
      label: 'Photo is there, stop and report',
      text: 'Ends the run and saves its log and a screenshot, to find out why.'
    }
  ];

  const modes = [
    { id: 'activity', label: 'Activity', title: 'Activity photos (Ctrl+1)' },
    { id: 'attendance', label: 'Attendance', title: 'Attendance photos (Ctrl+2)' },
    { id: 'messages', label: 'Messages', title: 'The chat with the school (Ctrl+4)' }
  ];

  const sideTabs = [
    { id: 'log', label: 'Log' },
    { id: 'day', label: 'Day' },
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

  // A run folds Run options away. After it, it comes back if the owner had it open.
  function unfoldSetup() {
    if (setupOpen || (optionsNeed && optionsNeed !== needDismissed)) setupCollapsed = false;
  }

  function toggleSetup() {
    const inside = document.getElementById('setup-pane')?.contains(document.activeElement);
    setupCollapsed = !setupCollapsed;
    if (setupCollapsed && inside) document.getElementById('setup-toggle')?.focus();
    if (busy) return;
    setupOpen = !setupCollapsed;
    needDismissed = setupCollapsed ? optionsNeed : '';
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
      // Runs that save different things do not carry on from each other.
      const sameRun =
        runFeedMonths === feedMonths && runCheck === checking && runPosts === postsOnly;
      const month = current.slice(0, 7);
      const reached = sameRun && month >= feedOldest && month <= feedMonth ? current : '';
      const from = reached && (!feedFrom || reached < feedFrom) ? reached : feedFrom;
      return {
        label: `Resume ${from ? `from ${shortDate(from)}` : feedMonths}`,
        note: `Resuming skips the ${postsOnly ? 'posts' : 'photos'} already saved.`,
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
    if (mode === 'messages') {
      // The run reads from old to new, so the days before the one it was on are done.
      const from = current || runChatFrom;
      return {
        label: `Resume from ${shortDate(from)}`,
        note: 'Open the chat with the school in the app first. Files already saved are skipped.',
        continueRun: false,
        chatFrom: from
      };
    }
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
          : mode === 'messages'
            ? 'The chat with the school is open on the device.'
            : 'Small Wonder is open on the device.',
      problems,
      rest: items.filter((item) => !problems.includes(item)),
      passed: items.filter((item) => item.status === 'ok').length
    };
  });

  // What in Run options has to be seen to before a run, if anything: it has no save
  // folder, a device has to be picked from several, it is an activity run, whose date and
  // time are set for each one, or it is the first messages run, which needs a first day.
  let optionsNeed = $derived.by(() => {
    if (!formLoaded) return '';
    if (!output.trim()) return 'folder';
    if (mode === 'activity') return 'activity';
    if (mode === 'messages' && !stockLoading && !shownStock?.activity.length) return 'messages';
    return devicesChecked && !ready && devices.some(({ state }) => state === 'device')
      ? 'device'
      : '';
  });
  // Opens it when that comes up, but not again for something the owner closed it on.
  // The choice of a device is only settled once one is ready.
  $effect(() => {
    if (!optionsNeed) {
      if (needDismissed !== 'device' || ready) needDismissed = '';
    } else if (optionsNeed !== needDismissed && !untrack(() => busy)) {
      setupCollapsed = false;
    }
  });

  // What Start would do, said in the command bar while Run options is closed.
  let startPlan = $derived.by(() => {
    if (lead !== 'start') return '';
    if (mode === 'activity' && feed)
      return feedFrom ? `${feedMonths}, from ${shortDate(feedFrom)}` : feedMonths;
    if (mode === 'activity') return date ? `Photos of ${shortDate(date)}` : '';
    if (mode === 'messages') {
      const end = chatUntil ? shortDate(chatUntil) : 'the newest message';
      return chatFrom ? `From ${shortDate(chatFrom)} to ${end}` : '';
    }
    const back = until ? `back to ${shortDate(until)}` : '';
    if (continueRun) return `From the oldest saved day${back && `, ${back}`}`;
    return back && back[0].toUpperCase() + back.slice(1);
  });

  // What stops a run from starting or going on, shown at the top of the centre
  // pane. A missing-photo question has a screen of its own there.
  let blocker = $derived.by(() => {
    if (busy) return '';
    if (status === 'error') return 'failed';
    return devicesChecked && !ready ? 'device' : '';
  });

  let throughputText = $derived.by(() => {
    const parts = [];
    const worked = elapsedSeconds - waitedSeconds;
    if (saved > 0 && worked >= 2 && !question) {
      const rate = worked / saved;
      const each = runMode === 'messages' ? 'file' : runPosts ? 'post' : 'photo';
      parts.push(`${rate >= 10 ? Math.round(rate) : rate.toFixed(1)}s / ${each}`);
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

  // What a run's log shows and the files behind it, from the button beside its
  // heading. report has the log's filter; run has its events and its files.
  function openLogMenu(event, report, run) {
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
        checked: report.filter === 'saved',
        action: () => report.toggle('saved')
      },
      { separator: true },
      {
        label: 'Copy log',
        disabled: !run.events.length,
        action: () => copyText(logText(run.events))
      },
      { label: 'Open log', disabled: !run.logFile, action: () => openPath(run.logFile) },
      { label: 'Open folder', disabled: !run.output, action: () => openPath(run.output) }
    ];
    if (run.diagnosticsDir) {
      items.push({ label: 'Open diagnostics', action: () => openPath(run.diagnosticsDir) });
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

  // Photos of the chat and of activities are named alike, so one folder must not have both.
  let sharesFolder = $derived(
    mode === 'messages' && output.trim() !== '' && folderKey(output) === folderKey(activityOutput)
  );

  let chatFromPartial = $derived(
    mode === 'messages' &&
      Boolean(shownStock?.activity.find((day) => day.date === chatFrom)?.partial)
  );

  // Puts in the first day the save folder suggests, unless the owner has picked one.
  function fillChatFrom() {
    if (mode !== 'messages' || busy) return;
    if (chatFrom && chatFrom !== filledChatFrom) return;
    filledChatFrom = nextMessages(shownStock, today);
    chatFrom = filledChatFrom;
  }

  // A finished messages run is done with its dates, so the next one starts where it
  // ended. One that stopped at its limit has the rest of them to go.
  function releaseChatDates() {
    filledChatFrom = chatFrom;
    if (!runLimit) chatUntil = '';
  }

  // A file's path inside a folder, with forward slashes, or '' when it is not in it.
  function insideFolder(file, folder) {
    const root = folder.trim().replaceAll('/', '\\').replace(/\\+$/, '');
    const normal = file.replaceAll('/', '\\');
    return root && normal.toLowerCase().startsWith(`${root.toLowerCase()}\\`)
      ? normal.slice(root.length + 1).replaceAll('\\', '/')
      : '';
  }

  // Opens a file a run saved, given its full path, at full size when it is
  // inside the save folder.
  function viewSavedFile(file, fallbackSrc) {
    const path = insideFolder(file, output);
    if (path) {
      viewer = { photos: [path], index: 0 };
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
        messagesOutput = settings.messagesOutput || '';
        startTime = settings.startTime || '11:00:00';
        feed = Boolean(settings.activityFeed);
        profile = settings.profile || 'emulator';
        activityMax = settings.activityMax || 500;
        attendanceMax = settings.attendanceMax || 100;
        messagesMax = settings.messagesMax || 500;
        downloadAttempts = settings.downloadAttempts || 3;
        const loadedStall = settings.stallMinutes ?? 1;
        stallEnabled = loadedStall > 0;
        stallValue = loadedStall > 0 ? loadedStall : 1;
        pace = settings.pace || 1;
        photoSource = settings.photoSource || 'original';
        alertMode = settings.alert || 'toast';
        alertPhoto = Boolean(settings.alertPhoto);
        skipWeekends = !settings.includeWeekends;
        skipHolidays = !settings.includeHolidays;
        continueRun = Boolean(settings.continue);
        monthFolders = Boolean(settings.monthFolders);
        chatPictures = !settings.messagesTextOnly;
        theme = settings.theme || 'system';
        stocktakePhotos = Boolean(settings.stocktakePhotos);
        applyStocktakePhotos();
        postCounts = Boolean(settings.postCounts);
        activityDetails = Boolean(settings.activityDetails);
        logMode = settings.logMode === 'verbose' ? 'verbose' : 'readable';
        tipDismissed = Boolean(settings.notificationTipDismissed);
        if (settings.setupWidth >= 280 && settings.setupWidth <= 560) {
          setupWidth = settings.setupWidth;
        }
        if (settings.sideWidth >= 300 && settings.sideWidth <= 680) {
          sideWidth = settings.sideWidth;
        }
        output = outputOf(mode);
        setupOpen = Boolean(settings.setupOpen);
        setupCollapsed = !setupOpen;
        settingsLoaded = true;
        formLoaded = true;
        refreshDevices();
        loadRecentRuns();
        callGo('UnseenPhotos')
          .then((kept) => (unseen = { ...kept, ...unseen }))
          .catch(() => {});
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

  // The save folder of a mode. The one on show is in output, which the owner may change.
  function outputOf(which) {
    return {
      activity: activityOutput,
      attendance: attendanceOutput,
      messages: messagesOutput
    }[which];
  }

  function snapshotSettings() {
    const folderOf = (which) => (mode === which ? output : outputOf(which)).trim();
    return {
      mode,
      serial: serial.trim(),
      adbPath: adbPath.trim(),
      activityOutput: folderOf('activity'),
      attendanceOutput: folderOf('attendance'),
      messagesOutput: folderOf('messages'),
      startTime,
      activityFeed: feed,
      profile,
      activityMax: Number(activityMax),
      attendanceMax: Number(attendanceMax),
      messagesMax: Number(messagesMax),
      downloadAttempts: Number(downloadAttempts),
      stallMinutes,
      pace: Number(pace),
      photoSource,
      alert: alertMode,
      alertPhoto,
      includeWeekends: !skipWeekends,
      includeHolidays: !skipHolidays,
      continue: continueRun,
      monthFolders,
      messagesTextOnly: !chatPictures,
      theme,
      stocktakePhotos,
      postCounts,
      activityDetails,
      logMode,
      notificationTipDismissed: tipDismissed,
      setupOpen,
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
      messagesMax,
      downloadAttempts,
      stallMinutes,
      pace,
      photoSource,
      alertMode,
      alertPhoto,
      skipWeekends,
      skipHolidays,
      continueRun,
      monthFolders,
      chatPictures,
      theme,
      setupOpen,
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

  function showPostCounts(on) {
    postCounts = on;
    saveSettingsNow();
  }

  function showActivityDetails(on) {
    activityDetails = on;
    saveSettingsNow();
  }

  function chooseMode(next) {
    if (busy || next === mode) return;
    if (mode === 'activity') activityOutput = output;
    else if (mode === 'attendance') attendanceOutput = output;
    else messagesOutput = output;
    mode = next;
    output = outputOf(next);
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
    // The new photos may have been moved or deleted in Explorer.
    if (!busy && runPhotos.length) stockRefresh += 1;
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
      flashToast(String(error));
    } finally {
      capturingShot = false;
    }
  }

  // The seconds this run has worked, without the time it waited for answers. The
  // clock is read here, since a hidden window's timers run late.
  function workedSeconds() {
    return Math.max(0, (Date.now() - runStartedAt) / 1000 - waitedSeconds);
  }

  // The heading takes the focus, so that a screen reader reads the question and no
  // answer is chosen by a stray key. Someone typing is left alone.
  async function focusQuestion() {
    await tick();
    if (overlayOpen || menu || isEditableTarget(document.activeElement)) return;
    document.getElementById('question-title')?.focus({ preventScroll: true });
  }

  // Follows the run's photos to where a stocktake finds them, since moving them into
  // month folders keeps their names, and drops those deleted since the last one.
  function placeRunPhotos(taken) {
    if (!taken || taken.folder !== runFolder || taken.mode !== runMode) return;
    const base = (path) => path.split('/').pop();
    const now = new Map(savedFiles(taken).map((path) => [base(path), path]));
    const kept = runPhotos.filter((path) => now.has(base(path)) || !placedPhotos.has(base(path)));
    runPhotos = kept.map((path) => now.get(base(path)) ?? path);
    for (const path of runPhotos) if (now.has(base(path))) placedPhotos.add(base(path));
  }

  function setUnseen(key, names) {
    unseen = { ...unseen, [key]: names };
  }

  // Saves a folder's list, one at a time so that an older one never lands last. The
  // marks are a convenience, so a failure is not worth interrupting for.
  function saveUnseen(key) {
    const names = unseen[key] ?? [];
    unseenQueue = unseenQueue.then(() => callGo('SetUnseenPhotos', key, names)).catch(() => {});
  }

  function addUnseen(path) {
    const key = folderKey(runFolder);
    setUnseen(key, [...(unseen[key] ?? []).filter((name) => name !== nameOf(path)), nameOf(path)]);
    // A run can save several a second.
    unseenTimer ??= setTimeout(() => flushUnseen(key), 1000);
  }

  function flushUnseen(key) {
    if (!unseenTimer) return;
    clearTimeout(unseenTimer);
    unseenTimer = null;
    saveUnseen(key);
  }

  // Takes the mark off photos in the folder on show.
  function markSeen(names) {
    const seen = new Set(names.filter((name) => unseenHere.has(name)));
    if (!seen.size) return;
    seenLately = new Set([...seenLately, ...[...seen].map((name) => `${hereKey}|${name}`)]);
    setUnseen(
      hereKey,
      unseen[hereKey].filter((name) => !seen.has(name))
    );
    saveUnseen(hereKey);
  }

  function markAllSeen() {
    markSeen(filesHere.map(nameOf));
    seenLately = new Set();
    stripHidden = busy;
  }

  // Forgets the photos deleted since. A folder that lists none may only be out of
  // reach, and during a run a list can be older than the newest photo.
  function forgetDeleted(taken) {
    const files = savedFiles(taken);
    if (busy || !files.length) return;
    const key = folderKey(taken.folder);
    const there = new Set(files.map(nameOf));
    const names = unseen[key] ?? [];
    const kept = names.filter((name) => there.has(name) || !namedBy(taken.mode, name));
    if (kept.length === names.length) return;
    setUnseen(key, kept);
    saveUnseen(key);
  }

  function closeQuestion() {
    if (question) waitedSeconds += (Date.now() - questionSince) / 1000;
    question = null;
  }

  function noteProgress() {
    lastProgressAt = Date.now();
    sinceProgressSeconds = 0;
    // Progress in quick succession shares a pulse, so none is cut short.
    if (lastProgressAt - lastPulseAt < pulseMs) return;
    lastPulseAt = lastProgressAt;
    pulses += 1;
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
      lastPageAt = workedSeconds();
      if (event.page === 1) firstPageAt = lastPageAt;
      daysDone = event.daysDone ?? 0;
      daysTotal = event.daysTotal ?? 0;
      noteProgress();
    }
    if (event.page === 1 && runNewest && event.current < runNewest) startedLate = event.current;
    if (event.logFile) logFile = event.logFile;
    if (event.diagnosticsDir) diagnosticsDir = event.diagnosticsDir;
    const added = runItem(event);
    if (added) runItems.push(added);
    if (event.kind === 'saved') {
      saved += 1;
      noteProgress();
      if (event.file) {
        showLastPhoto(event.file, item.time);
        const path = insideFolder(event.file, runFolder);
        if (path) {
          runPhotos.push(path);
          addUnseen(path);
        }
      }
    }
    if (event.kind === 'progress') {
      noteProgress();
      const limit = /^Stopped at the \d+-file limit on \S+; start again to go on/;
      if (runMode === 'messages') runLimit = limit.exec(event.message)?.[0] ?? runLimit;
    }
    // The folder comes with the warning just before the error.
    if (event.kind === 'error' && diagnosticsDir) {
      loadFailureShot(diagnosticsDir);
    }
    if (event.kind === 'question' && event.photo) {
      question = { runId: event.runId, message: event.message, ...event.photo };
      questionSince = Date.now();
      focusQuestion();
    }
    if (
      event.kind === 'saved' ||
      (['warning', 'progress'].includes(event.kind) && event.file) ||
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
      closeQuestion();
      flushUnseen(folderKey(runFolder));
      stripHidden = false;
      if (viewer?.sources) viewer = null;
      unfoldSetup();
      if (event.kind === 'error' && event.preflight) {
        setupCollapsed = false;
        queueMicrotask(runDoctor);
      }
      loadRecentRuns();
    }
    if (event.kind === 'finished' || event.kind === 'stopped') {
      status = event.kind;
      message = event.message;
      runSummary = {
        mode: runMode,
        status: event.kind,
        items: runItems,
        startedAt: runStartedAt,
        endedAt: Date.now(),
        late: startedLate,
        limit: runLimit,
        // A check's warnings are the days with photos missing, which its result lists.
        warnings: runCheck ? 0 : countWarnings(events),
        check: runCheck ? checkResult(events) : null,
        posts: runPosts,
        pictured: runPosts ? 0 : countPictured(events)
      };
      // Whoever stopped a run is here already, and can open it from the log.
      summaryDue = event.kind === 'finished';
    }
    if (event.kind === 'finished' && runMode === 'activity') clearFilledFrom();
    if (event.kind === 'finished' && runMode === 'messages') releaseChatDates();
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
      if (target && isPicture(target)) fetchLastPhotoPreview(target);
      return;
    }
    lastPhotoTimer = setTimeout(
      () => {
        lastPhotoTimer = null;
        const target = lastPhoto?.file;
        if (target && isPicture(target)) fetchLastPhotoPreview(target);
      },
      Math.max(50, wait)
    );
  }

  function showLastPhoto(file, time) {
    if (!isPicture(file)) {
      // It has no picture to show, and the last photo's would pass for its own.
      lastPhoto = { file, time, src: '' };
      return;
    }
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
    runsLoaded = true;
    if (recentRuns.length) lastRun = await readRun(recentRuns[0]);
  }

  // A past run with the lines of its log, or why they cannot be read.
  async function readRun(record) {
    try {
      const text = record.logFile ? await callGo('ReadRunLog', record.logFile) : '';
      return { record, events: parseRunLog(text), problem: text ? '' : 'This run has no log.' };
    } catch (error) {
      return { record, events: [], problem: `${asSentence(String(error))}.` };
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
    setupCollapsed = true;
    sideTab = 'log';
    historyRun = null;
    message = '';
    current = '';
    saved = 0;
    daysDone = 0;
    daysTotal = 0;
    runMode = mode;
    runUntil = mode === 'attendance' ? request.until : '';
    runChatFrom = mode === 'messages' ? request.date : '';
    runChatUntil = mode === 'messages' ? request.until : '';
    formChatFrom = chatFrom;
    formChatUntil = chatUntil;
    runLimit = '';
    runChanges = changes;
    runContinue = request.continue;
    formUntil = until;
    formContinue = continueRun;
    runNewest = '';
    startedLate = '';
    runFilledUntil = runUntil && runUntil === filledUntil ? filledUntil : '';
    runFeedMonths = mode === 'activity' && feed ? feedMonths : '';
    runCheck = checking;
    runPosts = postsOnly;
    if (lastPhotoTimer) {
      clearTimeout(lastPhotoTimer);
      lastPhotoTimer = null;
    }
    lastPhotoLoadedAt = 0;
    lastPhoto = null;
    failureShot = '';
    elapsedSeconds = 0;
    waitedSeconds = 0;
    firstPageAt = 0;
    lastPageAt = 0;
    pagesRead = 0;
    runPhotos = [];
    placedPhotos = new Set();
    runFolder = request.output.trim();
    seenLately = new Set();
    stripHidden = false;
    runItems = [];
    runSummary = null;
    summaryDue = false;
    sinceProgressSeconds = 0;
    const now = Date.now();
    runStartedAt = now;
    lastProgressAt = now;
    pulses = 0;
    lastPulseAt = 0;
    events = [];
    totalEvents = 0;
    question = null;
    logFile = '';
    diagnosticsDir = '';
    status = 'starting';
    try {
      await callGo('Start', request);
      if (status === 'starting') status = 'running';
    } catch (error) {
      unfoldSetup();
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
      date: mode === 'messages' ? chatFrom : date,
      startTime,
      until: mode === 'messages' ? chatUntil : until,
      profile,
      maxItems: Number(maxItems),
      downloadAttempts: Number(downloadAttempts),
      stallMinutes,
      pace: Number(pace),
      photoSource,
      alert: alertMode,
      alertPhoto,
      includeWeekends: !skipWeekends,
      includeHolidays: !skipHolidays,
      continue: continueRun,
      monthFolders,
      messagesTextOnly: !chatPictures,
      feed: mode === 'activity' && feed,
      month: feedMonth,
      feedUntil,
      feedFrom,
      feedCheck: checking,
      feedPosts: postsOnly
    };
  }

  // Closing the summary goes back to what the run added: its photos, over the month
  // of the newest day.
  async function closeSummary() {
    summaryOpen = false;
    const newest = runHere && !busy ? runPhotos.map(dateOf).sort().at(-1) : '';
    if (!newest) return;
    await stocktakeRef?.reveal(newest);
    document.getElementById('new-photos-heading')?.scrollIntoView({ block: 'nearest' });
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

  async function revealRunFile(file, past) {
    try {
      const path = past && insideFolder(file, past.output);
      if (path) await callGo('RevealInExplorer', past.output, path);
      else await callGo('RevealRunFile', file);
    } catch (error) {
      flashToast(String(error));
    }
  }

  // past is the record of a run that is not this window's, whose files are found
  // through its own folder.
  function eventMenu(menuEvent, event, past = null) {
    menuEvent.preventDefault();
    const items = [{ label: 'Copy message', action: () => copyText(event.message) }];
    if (event.file) {
      items.push({ label: 'Copy path', action: () => copyText(event.file) });
      if (!past || insideFolder(event.file, past.output)) {
        items.push({
          label: 'Reveal in Explorer',
          action: () => revealRunFile(event.file, past)
        });
      }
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
      closeQuestion();
      if (viewer?.sources) viewer = null;
    } catch (error) {
      flashToast(String(error));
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
      flashToast(String(error));
    }
  }

  async function openPath(target) {
    try {
      await callGo('OpenPath', target);
    } catch (error) {
      flashToast(String(error));
    }
  }

  function clearFilledFrom() {
    if (filledFrom && feedFrom === filledFrom) feedFrom = '';
    filledFrom = '';
  }

  function resumeRun() {
    if (!resume || busy) return;
    // Read before feedFrom changes: resume is derived.
    const { continueRun: nextContinue, feedFrom: nextFrom, chatFrom: nextChatFrom } = resume;
    if (nextFrom !== undefined && nextFrom !== feedFrom) {
      feedFrom = nextFrom;
      filledFrom = nextFrom;
    }
    // It goes back as far as the run it carries on from.
    start({
      ...runChanges,
      continue: nextContinue,
      ...(mode === 'attendance' && { until: runUntil }),
      ...(mode === 'messages' && { date: nextChatFrom, until: runChatUntil })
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
    } else if (mode === 'messages') {
      chatFrom = chosenDate;
      if (chatFrom === filledChatFrom) filledChatFrom = '';
      if (chatUntil && chatUntil < chatFrom) chatUntil = '';
    } else {
      until = chosenDate;
      filledUntil = '';
    }
    // The date chosen is in Run options, beside the button that uses it.
    setupCollapsed = false;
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

  function pastResult(record) {
    const how = (runOutcomes[record.status] ?? record.status).toLowerCase();
    const why = record.status === 'error' && record.message ? describeFailure(record.message) : '';
    return `${modeName(record.mode)} ${how}${why ? `: ${why}` : ''}`;
  }

  async function openRun(record) {
    historyRun = await readRun(record);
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
              : postsOnly
                ? 'Save posts'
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
        id: 'mode-messages',
        group: 'Mode',
        label: 'Switch to Messages',
        keys: 'Ctrl+4',
        disabled: busy || mode === 'messages',
        run: () => chooseMode('messages')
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
        id: 'activity-view',
        group: 'Calendar',
        label: activityDetails ? 'Switch to the calendar view' : 'Switch to the details view',
        disabled: mode === 'attendance' || !folderSet,
        run: () => showActivityDetails(!activityDetails)
      },
      {
        id: 'stocktake-photos',
        group: 'Calendar',
        label: stocktakePhotos ? 'Hide photos in the calendar' : 'Show photos in the calendar',
        detail: stocktakePhotos ? 'Deletes the small copies kept on this PC' : '',
        run: () => showStocktakePhotos(!stocktakePhotos)
      },
      {
        id: 'post-counts',
        group: 'Calendar',
        label: postCounts ? 'Hide post counts in the calendar' : 'Show post counts in the calendar',
        disabled: mode !== 'activity',
        run: () => showPostCounts(!postCounts)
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
        label: sideTab === 'log' ? 'Show the day' : 'Show the log',
        keys: 'Ctrl+3',
        run: () => (sideTab = sideTab === 'log' ? 'day' : 'log')
      },
      {
        id: 'history',
        group: 'View',
        label: 'Show the history of runs',
        run: () => (sideTab = 'history')
      },
      {
        id: 'summary',
        group: 'View',
        label: 'Show the run summary',
        detail: 'What the last run in this window added',
        disabled: busy || !runSummary,
        run: () => (summaryOpen = true)
      },
      {
        id: 'seen',
        group: 'View',
        label: 'Mark all new photos as seen',
        disabled: !newDays.size,
        run: markAllSeen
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
    if (
      (event.ctrlKey || event.metaKey) &&
      event.key.toLowerCase() === 'k' &&
      !viewer &&
      !summaryOpen
    ) {
      event.preventDefault();
      if (!settingsOpen) paletteOpen = !paletteOpen;
      return;
    }
    if (menu || viewer || paletteOpen || summaryOpen) return;
    if (event.key === 'Escape') {
      if (settingsOpen) {
        event.preventDefault();
        settingsOpen = false;
        return;
      }
      if (!isEditableTarget(event.target)) {
        if (sideTab !== 'log') {
          event.preventDefault();
          sideTab = 'log';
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
        sideTab = sideTab === 'log' ? 'day' : 'log';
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
    const numbered = { 1: 'activity', 2: 'attendance', 4: 'messages' }[event.key];
    if ((event.ctrlKey || event.metaKey) && numbered) {
      if (!settingsOpen && !busy) {
        event.preventDefault();
        chooseMode(numbered);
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
      const answer = answers.find(({ key }) => key === event.key.toUpperCase());
      if (answer) {
        event.preventDefault();
        answerQuestion(answer.id);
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

<!-- Past runs, newest first. Each opens to its result, figures and log. -->
{#snippet recentRunList()}
  <div class="recent-runs">
    <ol>
      {#each recentRuns as record, index (index)}
        <li class={`recent-${record.status}`} oncontextmenu={(event) => runMenu(event, record)}>
          <button class="recent-row" type="button" onclick={() => openRun(record)}>
            <span class="recent-dot" aria-hidden="true"></span>
            <span class="recent-main">
              <strong>{modeName(record.mode)}</strong>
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
            </span>
            <span class="recent-arrow" aria-hidden="true">
              <Icon name="chevronRight" size={16} />
            </span>
          </button>
        </li>
      {/each}
    </ol>
  </div>
{/snippet}

<!-- A run read back from its log: its result, figures and every line. -->
{#snippet pastRun({ record, events: lines, problem })}
  {const day = $derived(lines.find((line) => line.current)?.current ?? '')}
  <RunReport
    mode={record.mode}
    events={lines}
    saved={record.saved}
    current={day}
    elapsed={formatElapsed(record.seconds)}
    verbose={logMode === 'verbose'}
    onMenu={(event, report) => openLogMenu(event, report, { ...record, events: lines })}
    onEventMenu={(menuEvent, event) => eventMenu(menuEvent, event, record)}
  >
    {#snippet head()}
      <div class={['notice', 'outcome', 'past-result', { failed: record.status === 'error' }]}>
        <p>
          {#if record.status === 'finished'}<Icon name="check" size={18} />{/if}
          {pastResult(record)}
        </p>
      </div>
    {/snippet}
  </RunReport>
  {#if problem}<p class="help-text">{problem}</p>{/if}
{/snippet}

<!-- The page behind a dialog or the viewer is inert, so Tab stays inside. -->
<div class="app-shell" inert={overlayOpen}>
  <header class="topbar">
    <h1 class="visually-hidden">Little Taps</h1>
    <div class="topbar-left">
      <button
        id="setup-toggle"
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
            <span>
              {#if mode === choice.id}
                <Icon name="check" size={16} />
              {/if}
              {choice.label}
            </span>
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
        {#if headerText}
          <span
            class={['state-dot', pulses && (pulses % 2 ? 'pulse-odd' : 'pulse-even')]}
            style:--pulse={`${pulseMs}ms`}
          ></span>{headerText}
        {/if}
      </div>
    </div>

    {#if !busy && setupCollapsed && output.trim()}
      <div class="topbar-center">
        {#if startPlan}<span class="topbar-plan">{startPlan}</span>{/if}
        <span class="path-text topbar-path keep-end" title={`Saving to ${output}`}>
          <bdi>{output}</bdi>
        </span>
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
          title={`${startPlan || startLabel} (Ctrl+Enter)`}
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
                    {checking || postsOnly
                      ? 'Goes through the posts of these months in the Activities feed without opening them.'
                      : feed
                        ? 'Opens each post of these months in the Activities feed and saves all its photos, named by the post date and time.'
                        : 'Off: saves from the photo open in the app, swiping until the photos repeat.'}
                  </p>
                </div>
              {/if}
              {#if mode === 'activity' && feed}
                <div class="field-group">
                  <label class="field-label" for="feed-saves">What to save</label>
                  <select id="feed-saves" bind:value={feedSaves} onchange={clearFilledFrom}>
                    <option value="all">Photos and posts</option>
                    <option value="posts">Posts only</option>
                    <option value="check">Nothing, only check saved photos</option>
                  </select>
                  <p class="help">
                    {checking
                      ? 'Compares how many photos each day has in the app with the save folder.'
                      : postsOnly
                        ? 'Saves a screenshot of each post, for its text. Photos already saved are left as they are.'
                        : 'Also saves a screenshot of each post, for its text.'}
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
                      ? `${checking ? 'Checks' : 'Saves'} this day and older days. Scroll the feed to this day first to save time.`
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
              {:else if mode === 'messages'}
                <div class="paired-fields">
                  <label class="field-group" for="chat-from">
                    <span class="field-label">First day</span>
                    <input
                      id="chat-from"
                      type="date"
                      {@attach opensPicker}
                      max={today}
                      bind:value={chatFrom}
                      required
                    />
                  </label>
                  <div class="field-group">
                    <div class="label-row">
                      <label class="field-label" for="chat-until">
                        Last day {#if !chatUntil}<span class="optional">optional</span>{/if}
                      </label>
                      {#if chatUntil}
                        <button class="link-button" type="button" onclick={() => (chatUntil = '')}>
                          Clear
                        </button>
                      {/if}
                    </div>
                    <div class="date-field" data-empty={chatUntil ? undefined : 'The newest'}>
                      <input
                        id="chat-until"
                        type="date"
                        {@attach opensPicker}
                        min={chatFrom}
                        bind:value={chatUntil}
                      />
                    </div>
                  </div>
                </div>
                <div class="field-group paired-help">
                  <p class="help">
                    {chatFromPartial
                      ? 'A run stopped part-way through this day, so the next one starts there.'
                      : chatFrom && chatFrom === filledChatFrom && shownStock?.activity.length
                        ? 'Starts from the last day saved, which may have had more messages since.'
                        : 'Saves the messages of these days, with the photos, videos and documents from the staff.'}
                  </p>
                </div>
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
                  <label class="field-label" for="output">
                    Save {mode === 'messages' ? 'messages' : 'photos'} to
                  </label>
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
                {#if sharesFolder}
                  <p class="help shares-folder" role="status">
                    Activity photos are saved here too, and are named like those of the chat. Choose
                    another folder, so that a run does not take one for the other.
                  </p>
                {/if}
              </div>

              <div class="settings-summary-bar">
                <span class="settings-summary-text" title={settingsSummary}>{settingsSummary}</span>
                <button
                  class="link-button"
                  type="button"
                  onclick={() => {
                    settingsSection = mode === 'attendance' ? 'attendance' : 'alerts';
                    settingsOpen = true;
                  }}
                >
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
                    {#if preflightShot?.overlay.targets.length && doctor.ok}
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
                      : mode === 'messages'
                        ? 'Open the chat with the school in the Android app, under Message.'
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
                  <!-- The longer labels leave no room for the shortcut. -->
                  {#if ready && lead === 'start' && !checking && !postsOnly}
                    <kbd>Ctrl+Enter</kbd>
                  {/if}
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
            <h2 id="question-title" tabindex="-1">
              Is the {shortDate(question.date)}
              {question.side} photo missing?
            </h2>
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
              The app shows {question.time}, but its photo did not download. Look at the screen,
              then choose.
            </p>
            <div class="question-actions">
              {#each answers as answer (answer.id)}
                <button
                  class="answer"
                  type="button"
                  disabled={answering}
                  aria-keyshortcuts={answer.key}
                  onclick={() => answerQuestion(answer.id)}
                >
                  <strong>{answer.label}</strong>
                  <kbd aria-hidden="true">{answer.key}</kbd>
                  <span>{answer.text}</span>
                </button>
              {/each}
            </div>
          </div>
        </div>
      {:else}
        {#if blocker === 'failed'}
          <div class="blocker failed" role="alert">
            <div class="blocker-text">
              <h2>The {runMode} run failed</h2>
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
            {postCounts}
            action={headlineAction}
            leads={lead === 'headline'}
            onSave={saveMissing}
            onJump={(kind) => stocktakeRef?.jumpToGap(kind)}
          />
        {:else}
          <h2 id="stock-heading" class="visually-hidden">Saved days</h2>
        {/if}
        {#if stripPhotos.length}
          <NewPhotos
            folder={output}
            photos={stripPhotos}
            unseen={unseenHere}
            live={busy}
            onView={(photos, index) => (viewer = { photos, index })}
            onOpenFile={(path) => {
              markSeen([nameOf(path)]);
              openPath(`${output.trim().replace(/[\\/]+$/, '')}\\${path.replaceAll('/', '\\')}`);
            }}
            onOpenFolder={() => openPath(output)}
            onDay={(day) => {
              selectDate(day);
              stocktakeRef?.reveal(day);
            }}
            onClose={markAllSeen}
          />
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
          {postCounts}
          details={activityDetails}
          onDetails={showActivityDetails}
          {skipWeekends}
          {skipHolidays}
          {selectedDate}
          {newDays}
          bind:this={stocktakeRef}
          onSelect={selectDate}
          {readingSides}
          onLoaded={(next) => {
            stock = next;
            placeRunPhotos(next);
            if (next) forgetDeleted(next);
            stockRead = `${mode}|${output.trim()}`;
            fillChatFrom();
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

    <section class="side-pane" aria-label="Log, day and history">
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
            {#if tab.id === 'log' && busy && sideTab !== 'log'}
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
            isNew={(path) => openDayNew.has(nameOf(path)) || unseenHere.has(nameOf(path))}
            {busy}
            onPickDate={pickDateFromStocktake}
            onOpenPath={openPath}
            onView={(photos, index) => (viewer = { photos, index })}
            onCopy={(text) => copyText(text)}
            onChanged={() => (stockRefresh += 1)}
            onClose={() => {
              selectedDate = '';
              sideTab = 'log';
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
        {#if historyRun}
          <div class="history-head">
            <button class="link-button" type="button" onclick={() => (historyRun = null)}>
              ← All runs
            </button>
            <h3>{formatRunStart(historyRun.record.started)}</h3>
          </div>
          {#key historyRun}{@render pastRun(historyRun)}{/key}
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
        id="side-panel-log"
        class="side-body monitor"
        role="tabpanel"
        aria-labelledby="side-tab-log"
        hidden={sideTab !== 'log'}
      >
        {#if message && !busy && !events.length && status !== 'error'}
          <div class="notice" role="status"><p>{humaniseDates(message)}</p></div>
        {/if}
        {#if busy || events.length}
          {#if !busy && runStartedAt}
            <h3 class="run-when">
              Last run, {formatRunStart(new Date(runStartedAt).toISOString())}
            </h3>
          {/if}
          <!-- A new run starts with its own filter, open days and scroll position. -->
          {#key runStartedAt}
            <RunReport
              mode={runMode}
              {events}
              total={totalEvents}
              {saved}
              {current}
              elapsed={runStartedAt ? formatElapsed(elapsedSeconds) : ''}
              live={busy}
              posts={runPosts}
              verbose={logMode === 'verbose'}
              onMenu={(event, report) =>
                openLogMenu(event, report, {
                  events,
                  output: output.trim(),
                  logFile,
                  diagnosticsDir
                })}
              onEventMenu={eventMenu}
            >
              {#snippet head()}
                <!-- Its place is kept from the start, so nothing moves when it arrives. -->
                {#if busy && !runCheck && !question}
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
                        <span class="thumb-fallback">
                          {!lastPhoto
                            ? 'Nothing saved yet'
                            : isVideo(lastPhoto.file)
                              ? 'Video'
                              : isPicture(lastPhoto.file)
                                ? 'Loading…'
                                : 'Document'}
                        </span>
                      {/if}
                    </button>
                    <div>
                      {#if lastPhoto}
                        <span class="path-text" title={lastPhoto.file}>
                          {fileName(lastPhoto.file)}
                        </span>
                        <span class="summary-label">{lastPhoto.time}</span>
                      {:else}
                        <span class="summary-label">
                          The last {runMode === 'messages' ? 'file' : runPosts ? 'post' : 'photo'} saved
                          shows here.
                        </span>
                      {/if}
                    </div>
                  </div>
                {/if}

                <div class="run-card">
                  {#if busy}
                    <div class={['progress', { paused: question }]}>
                      <span class="progress-step" title={progressLead}>{progressLead}</span>
                      <span class="progress-detail" title={progressDetail}>{progressDetail}</span>
                      {#if progressBar}
                        <div
                          class="progress-track"
                          role="progressbar"
                          aria-label="Run progress"
                          aria-valuetext={progressText}
                          aria-valuenow={progressPercent ?? undefined}
                          aria-valuemin="0"
                          aria-valuemax="100"
                        >
                          <div class="progress-fill" style:width={`${progressPercent ?? 0}%`}></div>
                        </div>
                      {/if}
                      <span class="progress-text">
                        {progressText}{#if progressPercent !== null}<strong>
                            {progressPercent}%
                          </strong>{/if}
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
                          {outcome}{:else}{humaniseDates(message)}{/if}
                      </p>
                      {#if !busy && runSummary}
                        <button
                          class="button secondary compact"
                          type="button"
                          aria-haspopup="dialog"
                          onclick={() => (summaryOpen = true)}
                        >
                          Summary
                        </button>
                      {/if}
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
                    </div>
                  {/if}
                </div>
              {/snippet}
              {#snippet pace()}
                {#if throughputText || heartbeatText}
                  <div class="run-pace-bar" role="status">
                    {#if throughputText}<span>{throughputText}</span>{/if}
                    {#if heartbeatText}
                      <span class={{ 'heartbeat-warn': heartbeatWarn }}>{heartbeatText}</span>
                    {/if}
                  </div>
                {/if}
              {/snippet}
            </RunReport>
          {/key}
        {:else if lastRun}
          <h3 class="run-when">Last run, {formatRunStart(lastRun.record.started)}</h3>
          {@render pastRun(lastRun)}
        {:else if runsLoaded && !recentRuns.length}
          <p class="help-text">No runs yet. Each run’s progress and log show here.</p>
        {/if}
      </div>
    </section>
  </main>
</div>

<SettingsModal
  open={settingsOpen}
  bind:section={settingsSection}
  {busy}
  {outputYear}
  bind:profile
  bind:skipWeekends
  bind:skipHolidays
  bind:monthFolders
  bind:chatPictures
  bind:theme
  {stocktakePhotos}
  {postCounts}
  bind:pace
  bind:alertMode
  bind:alertPhoto
  bind:stallEnabled
  bind:stallValue
  bind:activityMax
  bind:attendanceMax
  bind:messagesMax
  bind:downloadAttempts
  bind:photoSource
  bind:adbPath
  {testingAlert}
  {testAlertNote}
  onTestAlert={testAlert}
  onStocktakePhotos={showStocktakePhotos}
  onPostCounts={showPostCounts}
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
    onClose={() => {
      summaryOpen = Boolean(viewer.fromSummary);
      viewer = null;
    }}
  />
{/if}

{#if summaryOpen && runSummary}
  <RunSummary
    run={runSummary}
    folder={runFolder}
    photos={runHere ? runPhotos : []}
    onView={(photos, index) => {
      summaryOpen = false;
      viewer = { photos, index, fromSummary: true };
    }}
    onDay={runHere
      ? (day) => {
          summaryOpen = false;
          selectDate(day);
          stocktakeRef?.reveal(day);
        }
      : null}
    onOpenFolder={() => openPath(runFolder)}
    onShowLog={() => {
      summaryOpen = false;
      sideTab = 'log';
    }}
    onClose={closeSummary}
  />
{/if}

{#if paletteOpen}
  <CommandPalette {commands} onClose={() => (paletteOpen = false)} />
{/if}

{#if menu}
  <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={() => (menu = null)} />
{/if}
