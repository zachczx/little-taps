<script>
  import { untrack } from 'svelte';
  import Icon from './Icon.svelte';
  let {
    open = false,
    section = $bindable('general'),
    busy = false,
    outputYear = '',
    profile = $bindable('emulator'),
    skipWeekends = $bindable(true),
    skipHolidays = $bindable(true),
    monthFolders = $bindable(false),
    chatPictures = $bindable(true),
    theme = $bindable('system'),
    stocktakePhotos = false,
    postCounts = false,
    pace = $bindable(1),
    alertMode = $bindable('toast'),
    alertPhoto = $bindable(false),
    stallEnabled = $bindable(true),
    stallValue = $bindable(1),
    activityMax = $bindable(500),
    attendanceMax = $bindable(100),
    messagesMax = $bindable(500),
    downloadAttempts = $bindable(3),
    photoSource = $bindable('original'),
    adbPath = $bindable(''),
    testingAlert = false,
    testAlertNote = '',
    onTestAlert = () => {},
    onStocktakePhotos = () => {},
    onPostCounts = () => {},
    onClose = () => {}
  } = $props();

  let dialogEl = $state(null);
  let titleEl = $state(null);

  $effect(() => {
    if (!dialogEl) return;
    if (open && !dialogEl.open) {
      dialogEl.showModal();
      // The title takes the focus, so no control opens with a ring around it.
      titleEl?.focus();
    } else if (!open && dialogEl.open) {
      dialogEl.close();
    }
  });

  const sections = [
    { id: 'general', label: 'General' },
    { id: 'alerts', label: 'Alerts & pace' },
    { id: 'attendance', label: 'Attendance' },
    { id: 'files', label: 'Files' },
    { id: 'advanced', label: 'Advanced' }
  ];

  // Up and Down move along the list, Home and End to its ends.
  function handleTabKey(event) {
    const index = sections.findIndex(({ id }) => id === section);
    const last = sections.length - 1;
    const previous = index ? index - 1 : last;
    const following = index < last ? index + 1 : 0;
    const next = {
      ArrowUp: previous,
      ArrowLeft: previous,
      ArrowDown: following,
      ArrowRight: following,
      Home: 0,
      End: last
    }[event.key];
    if (next === undefined) return;
    event.preventDefault();
    section = sections[next].id;
    document.getElementById(`settings-tab-${section}`)?.focus();
  }

  // A number left empty goes back to the usual one, and one out of range to the
  // nearest allowed, so none is saved that a run would refuse.
  function settle(value, min, max, usual) {
    if (value === null || value === '' || !Number.isFinite(Number(value))) return usual;
    return Math.min(max, Math.max(min, Math.round(Number(value))));
  }

  function settleNumbers() {
    stallValue = settle(stallValue, 1, 1440, 1);
    activityMax = settle(activityMax, 1, 10000, 500);
    attendanceMax = settle(attendanceMax, 1, 10000, 100);
    messagesMax = settle(messagesMax, 1, 10000, 500);
    downloadAttempts = settle(downloadAttempts, 1, 10, 3);
  }

  // Esc closes the dialog without a change event from the field being typed in.
  $effect(() => {
    if (!open) untrack(settleNumbers);
  });

  function handleDialogClose() {
    if (open) onClose();
  }

  function handleBackdropClick(event) {
    if (event.target === dialogEl) {
      onClose();
    }
  }
</script>

{#if open}
  <dialog
    class="modal-dialog"
    bind:this={dialogEl}
    aria-labelledby="settings-title"
    onclose={handleDialogClose}
    onclick={handleBackdropClick}
  >
    <div class="modal">
      <div class="modal-header">
        <div>
          <h2 id="settings-title" tabindex="-1" bind:this={titleEl}>Settings</h2>
          <p>Saved automatically between sessions.</p>
        </div>
        <button
          class="icon-button"
          type="button"
          onclick={onClose}
          aria-label="Close settings"
          title="Close (Esc)"
        >
          <Icon name="close" size={18} />
        </button>
      </div>

      <div class="settings-layout">
        <div
          class="settings-tabs"
          role="tablist"
          aria-label="Settings sections"
          aria-orientation="vertical"
        >
          {#each sections as { id, label } (id)}
            <button
              id={`settings-tab-${id}`}
              type="button"
              role="tab"
              aria-selected={section === id}
              aria-controls="settings-panel"
              tabindex={section === id ? 0 : -1}
              onclick={() => (section = id)}
              onkeydown={handleTabKey}
            >
              {label}
            </button>
          {/each}
        </div>
        <div
          id="settings-panel"
          class="modal-body"
          role="tabpanel"
          tabindex={busy ? 0 : undefined}
          aria-labelledby={`settings-tab-${section}`}
        >
          {#if busy}
            <p class="modal-busy-note" role="status">
              A run is in progress. General settings and the alert test still work; stop the run to
              change the rest.
            </p>
          {/if}

          {#if section === 'general'}
            <section class="settings-section">
              <div class="field-group">
                <label class="field-label" for="settings-theme">Theme</label>
                <select id="settings-theme" bind:value={theme}>
                  <option value="system">Same as Windows</option>
                  <option value="light">Light</option>
                  <option value="dark">Dark</option>
                </select>
              </div>
              <div class="field-group">
                <label class="switch" for="settings-stocktake-photos">
                  <input
                    id="settings-stocktake-photos"
                    type="checkbox"
                    role="switch"
                    checked={stocktakePhotos}
                    onchange={(event) => onStocktakePhotos(event.currentTarget.checked)}
                  />
                  <span class="switch-track" aria-hidden="true"></span>
                  <span class="field-label">Show photos in the calendar</span>
                </label>
                <p class="help">
                  {stocktakePhotos
                    ? 'Keeps small copies of the photos on this PC so they load quickly. Turning this off deletes the copies.'
                    : 'Off: shows plain marks. A day’s details still show its photos.'}
                </p>
              </div>
              <div class="field-group">
                <label class="switch" for="settings-post-counts">
                  <input
                    id="settings-post-counts"
                    type="checkbox"
                    role="switch"
                    checked={postCounts}
                    onchange={(event) => onPostCounts(event.currentTarget.checked)}
                    aria-describedby="settings-post-counts-help"
                  />
                  <span class="switch-track" aria-hidden="true"></span>
                  <span class="field-label">Show post counts in the calendar</span>
                </label>
                <p class="help" id="settings-post-counts-help">
                  Shows how many posts are saved beside the number of photos, for each activity day
                  and in the totals.
                </p>
              </div>
            </section>
          {:else if section === 'alerts'}
            <section class="settings-section">
              <fieldset disabled={busy}>
                <div class="field-group">
                  <div class="label-row">
                    <label class="field-label" for="settings-pace">Pace</label>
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
                    id="settings-pace"
                    class="slider"
                    type="range"
                    min="0.5"
                    max="3"
                    step="0.1"
                    list="settings-pace-marks"
                    bind:value={pace}
                    aria-describedby="settings-pace-help"
                    aria-valuetext={`${Number(pace).toFixed(1)} times the normal waits`}
                  />
                  <datalist id="settings-pace-marks"><option value="1"></option></datalist>
                  <div class="slider-scale" aria-hidden="true">
                    <span>Faster</span><span class="normal-mark">Normal</span><span>Slower</span>
                  </div>
                  <p class="help" id="settings-pace-help">
                    Slow it down if a slow device misses taps or photos.
                  </p>
                </div>
              </fieldset>

              <div class="field-group">
                <label class="field-label" for="settings-alert">Alert method</label>
                <div class="output-row">
                  <select id="settings-alert" bind:value={alertMode} disabled={busy}>
                    <option value="toast">Windows toast</option>
                    <option value="sound">Sound</option>
                    <option value="popup">Popup</option>
                    <option value="terminal">Log only</option>
                    <option value="off">Off</option>
                  </select>
                  <button
                    class="button secondary"
                    type="button"
                    onclick={onTestAlert}
                    disabled={testingAlert || alertMode === 'off'}
                  >
                    {testingAlert ? 'Sending…' : 'Test'}
                  </button>
                </div>
                {#if testAlertNote}
                  <p class="help" role="status">{testAlertNote}</p>
                {/if}
              </div>

              {#if alertMode === 'toast'}
                <div class="field-group">
                  <label class="switch" for="settings-alert-photo">
                    <input
                      id="settings-alert-photo"
                      type="checkbox"
                      role="switch"
                      bind:checked={alertPhoto}
                      disabled={busy}
                    />
                    <span class="switch-track" aria-hidden="true"></span>
                    <span class="field-label">Show a new photo in the finished toast</span>
                  </label>
                  <p class="help">
                    {alertPhoto
                      ? 'Anyone who can see this screen, or its notifications, sees the photo.'
                      : 'Off: the toast has words only.'}
                  </p>
                </div>
              {/if}

              <fieldset disabled={busy}>
                <div class="field-group">
                  <div class="switch-row">
                    <label class="switch" for="settings-stall-enabled">
                      <input
                        id="settings-stall-enabled"
                        type="checkbox"
                        role="switch"
                        bind:checked={stallEnabled}
                      />
                      <span class="switch-track" aria-hidden="true"></span>
                      <span class="field-label">Alert when the run stalls</span>
                    </label>
                    <label class="stall-minutes" for="settings-stall">
                      <span class="visually-hidden">Minutes without progress</span>
                      <span aria-hidden="true">after</span>
                      <input
                        id="settings-stall"
                        type="number"
                        min="1"
                        max="1440"
                        bind:value={stallValue}
                        onchange={settleNumbers}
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
              </fieldset>
            </section>
          {:else if section === 'attendance'}
            <fieldset disabled={busy}>
              <section class="settings-section">
                <label class="field-group" for="settings-profile">
                  <span class="field-label">Screen profile</span>
                  <select id="settings-profile" bind:value={profile}>
                    <option value="emulator">Pixel 8 Pro emulator</option>
                    <option value="pixel8pro">Pixel 8 Pro (physical)</option>
                  </select>
                </label>

                <div class="field-group">
                  <label class="switch" for="settings-skip-weekends">
                    <input
                      id="settings-skip-weekends"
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
                  <label class="switch" for="settings-skip-holidays">
                    <input
                      id="settings-skip-holidays"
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
              </section>
            </fieldset>
          {:else if section === 'files'}
            <fieldset disabled={busy}>
              <section class="settings-section">
                <div class="field-group">
                  <label class="switch" for="settings-month-folders">
                    <input
                      id="settings-month-folders"
                      type="checkbox"
                      role="switch"
                      bind:checked={monthFolders}
                    />
                    <span class="switch-track" aria-hidden="true"></span>
                    <span class="field-label">Save into month folders</span>
                  </label>
                  <p class="help">
                    {#if !monthFolders}
                      Saves every photo straight into the save folder.
                    {:else if outputYear}
                      Saves into 01 to 12 inside this {outputYear} folder, and stops at a date from another
                      year.
                    {:else}
                      Saves into subfolders 01 to 12 by month. Choose a year folder, such as
                      Photos\2026.
                    {/if}
                  </p>
                </div>

                <div class="field-group">
                  <label class="switch" for="settings-chat-pictures">
                    <input
                      id="settings-chat-pictures"
                      type="checkbox"
                      role="switch"
                      bind:checked={chatPictures}
                    />
                    <span class="switch-track" aria-hidden="true"></span>
                    <span class="field-label">Save messages as pictures too</span>
                  </label>
                  <p class="help">
                    {chatPictures
                      ? 'Each day of the chat is saved as pictures dated that day, for a photo library, and as text.'
                      : 'The chat is saved as text, with the photos and documents from the staff.'}
                  </p>
                </div>

                <label class="field-group" for="settings-photo-source">
                  <span class="field-label">Photo to save</span>
                  <select id="settings-photo-source" bind:value={photoSource}>
                    <option value="original">Original from server</option>
                    <option value="recompressed">App's recompressed copy</option>
                  </select>
                </label>
              </section>
            </fieldset>
          {:else}
            <fieldset disabled={busy}>
              <section class="settings-section">
                <div class="paired-fields">
                  <label class="field-group" for="settings-activity-max">
                    <span class="field-label">Max activity photos</span>
                    <input
                      id="settings-activity-max"
                      type="number"
                      min="1"
                      max="10000"
                      bind:value={activityMax}
                      onchange={settleNumbers}
                      required
                    />
                  </label>
                  <label class="field-group" for="settings-attendance-max">
                    <span class="field-label">Max attendance dates</span>
                    <input
                      id="settings-attendance-max"
                      type="number"
                      min="1"
                      max="10000"
                      bind:value={attendanceMax}
                      onchange={settleNumbers}
                      required
                    />
                  </label>
                </div>

                <div class="paired-fields">
                  <label class="field-group" for="settings-messages-max">
                    <span class="field-label">Max files from messages</span>
                    <input
                      id="settings-messages-max"
                      type="number"
                      min="1"
                      max="10000"
                      bind:value={messagesMax}
                      onchange={settleNumbers}
                      required
                    />
                  </label>
                  <label class="field-group" for="settings-attempts">
                    <span class="field-label">Download attempts</span>
                    <input
                      id="settings-attempts"
                      type="number"
                      min="1"
                      max="10"
                      bind:value={downloadAttempts}
                      onchange={settleNumbers}
                      required
                    />
                  </label>
                </div>

                <label class="field-group" for="settings-adb">
                  <span class="field-label">
                    ADB executable <span class="optional">auto if empty</span>
                  </span>
                  <input
                    id="settings-adb"
                    class="path-input"
                    bind:value={adbPath}
                    spellcheck="false"
                    placeholder="auto-detected"
                  />
                </label>
              </section>
            </fieldset>
          {/if}
        </div>
      </div>
    </div>
  </dialog>
{/if}
