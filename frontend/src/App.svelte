<script>
  import { onMount } from 'svelte';
  import { callGo, onScrapeEvent } from './bridge.js';
  import mark from './assets/mark.svg';
  import Stocktake from './Stocktake.svelte';

  let mode = $state('activity');
  let serial = $state('emulator-5554');
  let adbPath = $state('');
  let devices = $state([]);
  let deviceError = $state('');
  let refreshing = $state(false);
  let activityOutput = $state('');
  let attendanceOutput = $state('');
  let output = $state('');
  let date = $state('');
  let startTime = $state('11:00:00');
  let until = $state('');
  let profile = $state('emulator');
  let activityMax = $state(500);
  let attendanceMax = $state(100);
  let maxItems = $state(500);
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
  // Readable hides step-by-step progress and file paths; verbose shows all.
  let logMode = $state(localStorage.getItem('logMode') === 'verbose' ? 'verbose' : 'readable');
  let questionPanel = $state(null);
  // Bumped when the save folder may have changed, so the stocktake reloads.
  let stockRefresh = $state(0);
  let status = $state('idle');
  let message = $state('');
  let current = $state('');
  let saved = $state(0);
  // Newest first, capped so long runs stay responsive; the log file keeps every event.
  const maxShownEvents = 300;
  let events = $state.raw([]);
  let totalEvents = $state(0);
  let nextEventId = 0;
  let logFile = $state('');
  let diagnosticsDir = $state('');
  let testingAlert = $state(false);
  let settingsLoaded = false;
  let saveTimer = null;

  let busy = $derived(['starting', 'running', 'stopping'].includes(status));
  let manualDevice = $state(false);
  let selectedDevice = $derived(devices.find((device) => device.serial === serial));
  let ready = $derived(selectedDevice?.state === 'device');
  let showDeviceInput = $derived(manualDevice || !devices.length || !selectedDevice);
  let deviceNote = $derived.by(() => {
    if (deviceError) return deviceError;
    if (ready) return 'Device connected and ready';
    if (selectedDevice) return describeState(selectedDevice.state);
    if (devices.length) return 'This device is not connected. Pick a detected device or refresh.';
    return 'No connected device found. Start your emulator, then refresh.';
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
  // Progress lines worth keeping in the readable log.
  const readableProgress = /^(Skipped|Reached|Stopped|Starting|Already)/;
  let shownEvents = $derived(
    logMode === 'verbose'
      ? events
      : events.filter((event) => event.kind !== 'progress' || readableProgress.test(event.message))
  );

  function chooseLogMode(next) {
    logMode = next;
    localStorage.setItem('logMode', next);
  }

  // A question can appear below the fold when the panes are stacked.
  $effect(() => {
    if (question && questionPanel) questionPanel.scrollIntoView({ block: 'nearest' });
  });

  let statusText = $derived(
    {
      idle: 'Ready to start',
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
    callGo('LoadSettings')
      .then((settings) => {
        mode = settings.mode || 'activity';
        serial = settings.serial || 'emulator-5554';
        adbPath = settings.adbPath || '';
        activityOutput = settings.activityOutput || '';
        attendanceOutput = settings.attendanceOutput || '';
        startTime = settings.startTime || '11:00:00';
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
        output = mode === 'activity' ? activityOutput : attendanceOutput;
        maxItems = mode === 'activity' ? activityMax : attendanceMax;
        settingsLoaded = true;
        refreshDevices();
      })
      .catch((error) => {
        message = String(error);
        refreshDevices();
      });
    return () => {
      if (saveTimer) clearTimeout(saveTimer);
      unsubscribe();
    };
  });

  function snapshotSettings() {
    const nextActivityOutput = mode === 'activity' ? output.trim() : activityOutput.trim();
    const nextAttendanceOutput = mode === 'attendance' ? output.trim() : attendanceOutput.trim();
    const nextActivityMax = mode === 'activity' ? Number(maxItems) : Number(activityMax);
    const nextAttendanceMax = mode === 'attendance' ? Number(maxItems) : Number(attendanceMax);
    return {
      mode,
      serial: serial.trim(),
      adbPath: adbPath.trim(),
      activityOutput: nextActivityOutput,
      attendanceOutput: nextAttendanceOutput,
      startTime,
      profile,
      activityMax: nextActivityMax,
      attendanceMax: nextAttendanceMax,
      downloadAttempts: Number(downloadAttempts),
      stallMinutes,
      pace: Number(pace),
      photoSource,
      alert: alertMode,
      includeWeekends: !skipWeekends,
      includeHolidays: !skipHolidays,
      continue: continueRun,
      monthFolders
    };
  }

  function scheduleSaveSettings() {
    if (!settingsLoaded) return;
    if (saveTimer) clearTimeout(saveTimer);
    saveTimer = setTimeout(() => {
      callGo('SaveSettings', snapshotSettings()).catch(() => {});
    }, 300);
  }

  function saveSettingsNow() {
    if (!settingsLoaded) return;
    if (saveTimer) clearTimeout(saveTimer);
    callGo('SaveSettings', snapshotSettings()).catch(() => {});
  }

  $effect(() => {
    void [
      mode,
      serial,
      adbPath,
      output,
      startTime,
      profile,
      maxItems,
      downloadAttempts,
      stallMinutes,
      pace,
      photoSource,
      alertMode,
      skipWeekends,
      skipHolidays,
      continueRun,
      monthFolders
    ];
    scheduleSaveSettings();
  });

  function chooseMode(next) {
    if (busy || next === mode) return;
    if (mode === 'activity') {
      activityOutput = output;
      activityMax = Number(maxItems);
    } else {
      attendanceOutput = output;
      attendanceMax = Number(maxItems);
    }
    mode = next;
    output = next === 'activity' ? activityOutput : attendanceOutput;
    maxItems = next === 'activity' ? activityMax : attendanceMax;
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

  // Picks up a device connected while the window was in the background.
  function refreshOnFocus() {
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
    if (event.logFile) logFile = event.logFile;
    if (event.diagnosticsDir) diagnosticsDir = event.diagnosticsDir;
    if (event.kind === 'saved') {
      saved += 1;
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
    if (['finished', 'stopped', 'error'].includes(event.kind)) question = null;
    if (event.kind === 'finished' || event.kind === 'stopped') {
      status = event.kind;
      message = event.message;
    }
  }

  async function start() {
    if (busy) return;
    saveSettingsNow();
    message = '';
    current = '';
    saved = 0;
    events = [];
    totalEvents = 0;
    question = null;
    logFile = '';
    diagnosticsDir = '';
    status = 'starting';
    try {
      await callGo('Start', {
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
        monthFolders
      });
      if (status === 'starting') status = 'running';
    } catch (error) {
      status = 'error';
      message = String(error);
    }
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
      message = alertMode === 'off' ? 'Alerts are off.' : 'Test alert sent.';
    } catch (error) {
      message = String(error);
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
</script>

<svelte:window onfocus={refreshOnFocus} />

<svelte:head>
  <title>Small Wonder Scraper</title>
</svelte:head>

<div class="app-shell">
  <header class="topbar">
    <div class="brand">
      <img class="brand-mark" src={mark} alt="" />
      <div>
        <h1>Small Wonder Scraper</h1>
        <p>Photo downloads from your Android app</p>
      </div>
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
      <span class="state-dot"></span>{headerText}
    </div>
  </header>

  <main class="workspace">
    <section class="setup" aria-labelledby="setup-heading">
      <div class="section-heading">
        <h2 id="setup-heading">Set up a run</h2>
        <p>Choose what to save, then prepare the app screen.</p>
      </div>

      <form
        onsubmit={(event) => {
          event.preventDefault();
          start();
        }}
      >
        <fieldset disabled={busy}>
          <div class="field-group">
            <span class="field-label">Save from</span>
            <div class="mode-switch" aria-label="Scrape mode">
              <button
                type="button"
                class={{ selected: mode === 'activity' }}
                aria-pressed={mode === 'activity'}
                onclick={() => chooseMode('activity')}
              >
                Activity photos
              </button>
              <button
                type="button"
                class={{ selected: mode === 'attendance' }}
                aria-pressed={mode === 'attendance'}
                onclick={() => chooseMode('attendance')}
              >
                Attendance
              </button>
            </div>
          </div>

          <div class="device-row">
            <div class="field-group">
              <div class="label-row">
                <label class="field-label" for="device">Android device</label>
                {#if showDeviceInput && devices.length}
                  <button class="link-button" type="button" onclick={pickDetectedDevice}>
                    Pick a detected device
                  </button>
                {/if}
              </div>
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
            </div>
            <button
              class="button secondary refresh"
              type="button"
              onclick={refreshDevices}
              disabled={refreshing}
              aria-label="Refresh connected devices"
            >
              {refreshing ? 'Checking…' : 'Refresh'}
            </button>
          </div>
          <div class={['device-note', { problem: !ready }]} role="status">
            <span class="tiny-dot"></span>{deviceNote}
          </div>

          {#if mode === 'activity'}
            <div class="paired-fields">
              <label class="field-group" for="activity-date">
                <span class="field-label">Photo date</span><input
                  id="activity-date"
                  type="date"
                  bind:value={date}
                  required
                />
              </label>
              <label class="field-group" for="start-time">
                <span class="field-label">First photo time</span><input
                  id="start-time"
                  type="time"
                  step="1"
                  bind:value={startTime}
                  required
                />
              </label>
            </div>
          {:else}
            <div class="paired-fields">
              <label class="field-group" for="profile">
                <span class="field-label">Screen profile</span><select
                  id="profile"
                  bind:value={profile}
                >
                  <option value="emulator">Pixel 8 Pro emulator</option><option value="pixel8pro">
                    Pixel 8 Pro (physical)
                  </option>
                </select>
              </label>
              <label class="field-group" for="until">
                <span class="field-label">
                  Stop at date <span class="optional">optional</span>
                </span><input id="until" type="date" bind:value={until} />
              </label>
            </div>
            <div class="field-group">
              <label class="switch" for="continue-run">
                <input id="continue-run" type="checkbox" role="switch" bind:checked={continueRun} />
                <span class="switch-track" aria-hidden="true"></span>
                <span class="field-label">Continue from the earliest saved date</span>
              </label>
              <p class="help">
                {continueRun
                  ? 'Goes straight back to the oldest date in the save folder, without reading the dates after it, and carries on from there.'
                  : 'Starts from the date the app shows, usually today.'}
              </p>
            </div>
            <div class="field-group">
              <label class="switch" for="skip-weekends">
                <input
                  id="skip-weekends"
                  type="checkbox"
                  role="switch"
                  bind:checked={skipWeekends}
                />
                <span class="switch-track" aria-hidden="true"></span>
                <span class="field-label">Skip weekends</span>
              </label>
              <p class="help">
                {skipWeekends
                  ? 'Goes from Monday straight to Friday. Turn off if there was weekend attendance.'
                  : 'Opens Saturdays and Sundays too.'}
              </p>
            </div>
            <div class="field-group">
              <label class="switch" for="skip-holidays">
                <input
                  id="skip-holidays"
                  type="checkbox"
                  role="switch"
                  bind:checked={skipHolidays}
                />
                <span class="switch-track" aria-hidden="true"></span>
                <span class="field-label">Skip public holidays</span>
              </label>
              <p class="help">
                {skipHolidays
                  ? 'Goes past Singapore public holidays, 2025 to 2027, without opening them.'
                  : 'Opens public holidays too.'}
              </p>
            </div>
          {/if}

          <div class="field-group">
            <label class="field-label" for="output">Save photos to</label>
            <div class="output-row">
              <input
                class="path-input"
                id="output"
                bind:value={output}
                spellcheck="false"
                required
              />
              <button class="button secondary" type="button" onclick={chooseOutput}>Browse</button>
            </div>
            <label class="switch" for="month-folders">
              <input id="month-folders" type="checkbox" role="switch" bind:checked={monthFolders} />
              <span class="switch-track" aria-hidden="true"></span>
              <span class="field-label">Save into month folders</span>
            </label>
            <p class="help">
              {#if !monthFolders}
                Saves every photo straight into this folder.
              {:else if outputYear}
                Saves into 01 to 12 inside this {outputYear} folder, and stops at a date from another
                year.
              {:else}
                Saves into subfolders 01 to 12 by month. Choose a year folder, such as Photos\2026.
              {/if}
            </p>
          </div>

          <div class="prepare">
            <div class="prepare-mark" aria-hidden="true"></div>
            <div>
              <strong>Before you start</strong>
              <p>
                {mode === 'activity'
                  ? 'Open the first unsaved activity photo in the Android app.'
                  : 'Open the attendance grid in the Android app.'}
              </p>
            </div>
          </div>

          <div class="run-options">
            <h3 class="group-heading">While it runs</h3>
            <div class="field-group">
              <div class="label-row">
                <label class="field-label" for="pace">Pace</label>
                <span class="pace-value">
                  {Number(pace).toFixed(1)}×
                  {#if Number(pace) !== 1}
                    <button class="link-button" type="button" onclick={() => (pace = 1)}>
                      Reset
                    </button>
                  {/if}
                </span>
              </div>
              <input
                id="pace"
                class="slider"
                type="range"
                min="0.5"
                max="3"
                step="0.1"
                list="pace-marks"
                bind:value={pace}
                aria-describedby="pace-help"
                aria-valuetext={`${Number(pace).toFixed(1)} times the normal waits`}
              />
              <datalist id="pace-marks"><option value="1"></option></datalist>
              <div class="slider-scale" aria-hidden="true">
                <span>Faster</span><span class="normal-mark">Normal</span><span>Slower</span>
              </div>
              <p class="help" id="pace-help">
                Slow it down if a slow device misses taps or photos.
              </p>
            </div>

            <div class="field-group">
              <label class="field-label" for="alert">Alert method</label>
              <div class="output-row two">
                <select id="alert" bind:value={alertMode}>
                  <option value="toast">Windows toast</option>
                  <option value="sound">Sound</option>
                  <option value="popup">Popup</option>
                  <option value="terminal">Log only</option>
                  <option value="off">Off</option>
                </select>
                <button
                  class="button secondary"
                  type="button"
                  onclick={testAlert}
                  disabled={testingAlert || alertMode === 'off'}
                >
                  {testingAlert ? 'Sending…' : 'Test'}
                </button>
              </div>
            </div>

            <div class="field-group">
              <div class="switch-row">
                <label class="switch" for="stall-enabled">
                  <input
                    id="stall-enabled"
                    type="checkbox"
                    role="switch"
                    bind:checked={stallEnabled}
                  />
                  <span class="switch-track" aria-hidden="true"></span>
                  <span class="field-label">Alert when the run stalls</span>
                </label>
                <label class="stall-minutes" for="stall">
                  <span class="visually-hidden">Minutes without progress</span>
                  <span aria-hidden="true">after</span>
                  <input
                    id="stall"
                    type="number"
                    min="1"
                    max="1440"
                    bind:value={stallValue}
                    disabled={!stallEnabled}
                    required={stallEnabled}
                  />
                  <span aria-hidden="true">min</span>
                </label>
              </div>
              <p class="help">
                {stallEnabled
                  ? `Alerts if the run makes no progress for ${stallValue || '…'} minute${Number(stallValue) === 1 ? '' : 's'}.`
                  : 'No alert if the run stops making progress.'}
              </p>
            </div>
          </div>

          <details class="advanced">
            <summary>Advanced settings</summary>
            <div class="advanced-fields">
              <label class="field-group" for="max-items">
                <span class="field-label">
                  {mode === 'activity' ? 'Maximum photos' : 'Maximum dates'}
                </span><input
                  id="max-items"
                  type="number"
                  min="1"
                  max="10000"
                  bind:value={maxItems}
                  required
                />
              </label>
              <label class="field-group" for="attempts">
                <span class="field-label">Download attempts</span><input
                  id="attempts"
                  type="number"
                  min="1"
                  max="10"
                  bind:value={downloadAttempts}
                  required
                />
              </label>
              <label class="field-group wide" for="photo-source">
                <span class="field-label">Photo to save</span><select
                  id="photo-source"
                  bind:value={photoSource}
                >
                  <option value="original">Original from server</option><option
                    value="recompressed"
                  >
                    App's recompressed copy
                  </option>
                </select>
              </label>
              <label class="field-group wide" for="adb-path">
                <span class="field-label">
                  ADB executable <span class="optional">auto-detected if empty</span>
                </span><input
                  id="adb-path"
                  class="path-input"
                  bind:value={adbPath}
                  spellcheck="false"
                />
              </label>
            </div>
          </details>
        </fieldset>
        <div class="actions">
          {#if busy}
            <button
              class="button stop"
              type="button"
              onclick={stop}
              disabled={status === 'stopping'}
            >
              {status === 'stopping' ? 'Stopping…' : 'Stop run'}
            </button>
          {:else}
            <button
              class="button primary"
              type="submit"
              disabled={!ready}
              aria-describedby="start-hint"
            >
              Start {mode === 'activity' ? 'activity' : 'attendance'} run
            </button>
            {#if !ready}
              <span class="start-hint" id="start-hint">Connect a ready device to start.</span>
            {/if}
          {/if}
        </div>
      </form>
    </section>

    <section class="stock-pane" aria-labelledby="stock-heading">
      <div class="pane-heading">
        <h2 id="stock-heading">Stocktake</h2>
        <p>
          What <span class="path-text">{output.trim() || 'the save folder'}</span> already holds,
          read from the {mode === 'activity' ? 'activity' : 'attendance'} filenames.
        </p>
      </div>
      <Stocktake {mode} folder={output} {current} refresh={stockRefresh} {monthFolders} {busy} />
    </section>

    <section class="monitor" aria-labelledby="monitor-heading">
      <div class="pane-heading monitor-heading">
        <h2 id="monitor-heading">Run monitor</h2>
        {#if busy}<span class="live-label"><span></span>Live</span>{/if}
      </div>
      <div class="run-summary">
        <div>
          <span class="summary-label">Photos saved this run</span><strong>{saved}</strong>
        </div>
        <div>
          <span class="summary-label">Current date</span><strong class="summary-date">
            {current || '—'}
          </strong>
        </div>
      </div>

      {#if question && busy}
        <div
          class="question"
          bind:this={questionPanel}
          role="alertdialog"
          aria-labelledby="question-title"
          aria-describedby="question-text"
        >
          <strong id="question-title">Is this photo missing in the app?</strong>
          <p id="question-text">
            The {question.side} photo for {question.date} ({question.time}) did not download. Check
            the photo on the device, then choose.
          </p>
          <div class="question-actions">
            <button
              class="button primary"
              type="button"
              disabled={answering}
              onclick={() => answerQuestion('missing')}
            >
              Photo is missing
            </button>
            <button
              class="button secondary"
              type="button"
              disabled={answering}
              onclick={() => answerQuestion('retry')}
            >
              Try again
            </button>
            <button
              class="button secondary"
              type="button"
              disabled={answering}
              onclick={() => answerQuestion('stop')}
            >
              Stop run
            </button>
          </div>
          <p class="help">
            "Photo is missing" saves a note with the time and carries on. "Stop run" saves
            diagnostics, for a photo the app shows that would not download.
          </p>
        </div>
      {/if}

      {#if message}
        <div
          class={[
            'notice',
            {
              'error-message': status === 'error',
              'success-message': status === 'finished'
            }
          ]}
          role={status === 'error' ? 'alert' : 'status'}
        >
          {message}
        </div>
      {/if}

      <div class="event-heading">
        <h3>Run log</h3>
        <div class="log-mode" role="group" aria-label="Run log detail">
          <button
            type="button"
            aria-pressed={logMode === 'readable'}
            onclick={() => chooseLogMode('readable')}
          >
            Readable
          </button>
          <button
            type="button"
            aria-pressed={logMode === 'verbose'}
            onclick={() => chooseLogMode('verbose')}
          >
            Verbose
          </button>
        </div>
        <div class="event-tools">
          <span>
            {totalEvents
              ? totalEvents > events.length
                ? `${totalEvents} events, latest ${events.length} shown`
                : `${totalEvents} events`
              : 'Waiting for a run'}
          </span>
          {#if output.trim()}
            <button class="link-button" type="button" onclick={() => openPath(output)}>
              Open folder
            </button>
          {/if}
          {#if logFile}
            <button class="link-button" type="button" onclick={() => openPath(logFile)}>
              Open log
            </button>
          {/if}
          {#if diagnosticsDir}
            <button class="link-button" type="button" onclick={() => openPath(diagnosticsDir)}>
              Open diagnostics
            </button>
          {/if}
        </div>
      </div>
      {#if shownEvents.length}
        <ol class={['event-list', logMode]} aria-live="polite" aria-relevant="additions">
          {#each shownEvents as event (event.id)}
            <li class={`event-${event.kind}`}>
              <time>{event.time}</time>
              <div>
                <span class="event-kind">{eventLabels[event.kind] ?? event.kind}</span>
                <p>{event.message}</p>
                {#if logMode === 'verbose' && event.file}
                  <small title={event.file}>{event.file}</small>
                {:else if logMode === 'readable' && event.current && event.kind !== 'progress'}
                  <small>{event.current}</small>
                {/if}
              </div>
            </li>
          {/each}
        </ol>
      {:else}
        <div class="empty-events">
          <div class="empty-lines" aria-hidden="true">
            <span></span><span></span><span></span>
          </div>
          <strong>{events.length ? 'Nothing to show yet' : 'Nothing running yet'}</strong>
          <p>
            {events.length
              ? 'Progress steps are hidden in the readable log. Choose Verbose to see them.'
              : 'Your saved photos, retries, and alerts will appear here.'}
          </p>
        </div>
      {/if}
    </section>
  </main>
</div>
