<script>
  import { onMount } from 'svelte';
  import { callGo, onScrapeEvent } from './bridge.js';
  import mark from './assets/mark.svg';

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
  let stallMinutes = $state(1);
  let pace = $state(1);
  let photoSource = $state('original');
  let alertMode = $state('toast');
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
  let ready = $derived(
    devices.some((device) => device.serial === serial && device.state === 'device')
  );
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
        stallMinutes = settings.stallMinutes ?? 1;
        pace = settings.pace || 1;
        photoSource = settings.photoSource || 'original';
        alertMode = settings.alert || 'toast';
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
      stallMinutes: Number(stallMinutes),
      pace: Number(pace),
      photoSource,
      alert: alertMode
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
      alertMode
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

  async function refreshDevices() {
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
    if (event.kind === 'progress' && status === 'starting') status = 'running';
    if (event.kind === 'error') {
      status = 'error';
      message = event.message;
    }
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
        stallMinutes: Number(stallMinutes),
        pace: Number(pace),
        photoSource,
        alert: alertMode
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
    <div class={['run-state', { active: busy, error: status === 'error' }]} role="status">
      <span class="state-dot"></span>{statusText}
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
            <label class="field-group" for="device">
              <span class="field-label">Android device</span>
              <input
                id="device"
                list="connected-devices"
                bind:value={serial}
                spellcheck="false"
                autocomplete="off"
                required
              />
              <datalist id="connected-devices">
                {#each devices as device}
                  <option value={device.serial}>{device.state}</option>
                {/each}
              </datalist>
            </label>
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
          <div class={['device-note', { problem: !!deviceError || !ready }]}>
            <span class="tiny-dot"></span>
            {#if deviceError}{deviceError}{:else if ready}Device connected and ready{:else if devices.length}Selected
              device is not ready{:else}No connected device found. Start your emulator, then
              refresh.{/if}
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
              <button
                class="button secondary"
                type="button"
                onclick={() => openPath(output)}
                disabled={!output.trim()}
              >
                Open folder
              </button>
            </div>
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
              <label class="field-group" for="stall">
                <span class="field-label">
                  Alert after idle <span class="optional">minutes; 0 turns off</span>
                </span><input
                  id="stall"
                  type="number"
                  min="0"
                  max="1440"
                  bind:value={stallMinutes}
                  required
                />
              </label>
              <label class="field-group" for="pace">
                <span class="field-label">
                  Pace <span class="optional">above 1 waits longer for a slow device</span>
                </span><input
                  id="pace"
                  type="number"
                  min="0.5"
                  max="3"
                  step="0.1"
                  bind:value={pace}
                  required
                />
              </label>
              <label class="field-group" for="photo-source">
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
              <label class="field-group" for="alert">
                <span class="field-label">Alert method</span><select
                  id="alert"
                  bind:value={alertMode}
                >
                  <option value="toast">Windows toast</option><option value="sound">
                    Sound
                  </option><option value="popup">Popup</option><option value="terminal">
                    Log only
                  </option><option value="off">Off</option>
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
            <button class="button primary" type="submit">
              Start {mode === 'activity' ? 'activity' : 'attendance'} run
            </button>
          {/if}
          <button
            class="button text-button"
            type="button"
            onclick={testAlert}
            disabled={testingAlert || busy}
          >
            Test alert
          </button>
        </div>
      </form>
    </section>

    <section class="monitor" aria-labelledby="monitor-heading">
      <div class="section-heading monitor-heading">
        <div>
          <h2 id="monitor-heading">Run monitor</h2>
          <p>Live status from the scraper</p>
        </div>
        {#if busy}<span class="live-label"><span></span>Live</span>{/if}
      </div>

      <div class="run-summary">
        <div><span class="summary-label">Photos saved this run</span><strong>{saved}</strong></div>
        <div>
          <span class="summary-label">Current date</span><strong class="summary-date">
            {current || '—'}
          </strong>
        </div>
      </div>

      {#if message}
        <div
          class={['notice', { 'error-message': status === 'error' }]}
          role={status === 'error' ? 'alert' : 'status'}
        >
          {message}
        </div>
      {/if}

      <div class="event-heading">
        <h3>Run log</h3>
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
      {#if events.length}
        <ol class="event-list" aria-live="polite" aria-relevant="additions">
          {#each events as event (event.id)}
            <li class={{ 'alert-event': event.kind === 'alert' || event.kind === 'error' }}>
              <time>{event.time}</time>
              <div>
                <span class="event-kind">{event.kind}</span>
                <p>{event.message}</p>
                {#if event.file}<small title={event.file}>{event.file}</small>{/if}
              </div>
            </li>
          {/each}
        </ol>
      {:else}
        <div class="empty-events">
          <div class="empty-lines" aria-hidden="true"><span></span><span></span><span></span></div>
          <strong>Nothing running yet</strong>
          <p>Your saved photos, retries, and alerts will appear here.</p>
        </div>
      {/if}
    </section>
  </main>
</div>
