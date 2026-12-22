<script>
  // A context menu at x, y. Arrow keys move between items, Enter runs one,
  // Escape or a click elsewhere closes it.
  let { x = 0, y = 0, items = [], onClose = () => {} } = $props();

  let menuEl = $state(null);
  // Focus goes back to where it was, such as the button that opened the menu.
  const opener = document.activeElement;
  let left = $state(0);
  let top = $state(0);

  // Keep the menu inside the window.
  $effect(() => {
    if (!menuEl) return;
    const rect = menuEl.getBoundingClientRect();
    left = Math.max(4, Math.min(x, window.innerWidth - rect.width - 4));
    top = Math.max(4, Math.min(y, window.innerHeight - rect.height - 4));
    menuEl.querySelector('button:not(:disabled)')?.focus();
  });

  function close() {
    onClose();
    if (opener instanceof HTMLElement && opener.isConnected) opener.focus();
  }

  function run(item) {
    close();
    item.action();
  }

  function handleKeydown(event) {
    const buttons = [...menuEl.querySelectorAll('button:not(:disabled)')];
    const index = buttons.indexOf(document.activeElement);
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      const step = event.key === 'ArrowDown' ? 1 : -1;
      buttons[(index + step + buttons.length) % buttons.length]?.focus();
    } else if (event.key === 'Escape' || event.key === 'Tab') {
      event.preventDefault();
      event.stopPropagation();
      close();
    }
  }
</script>

<svelte:window onblur={onClose} onresize={onClose} />

<div
  class="context-backdrop"
  role="presentation"
  onpointerdown={onClose}
  oncontextmenu={(event) => {
    event.preventDefault();
    onClose();
  }}
></div>
<div
  class="context-menu"
  role="menu"
  tabindex="-1"
  bind:this={menuEl}
  style:left={`${left}px`}
  style:top={`${top}px`}
  onkeydown={handleKeydown}
>
  {#each items as item, index (index)}
    {#if item.separator}
      <div class="context-separator" role="separator"></div>
    {:else}
      <button
        type="button"
        role={item.checked === undefined ? 'menuitem' : 'menuitemcheckbox'}
        aria-checked={item.checked}
        disabled={item.disabled}
        onclick={() => run(item)}
      >
        {item.label}
        {#if item.checked}
          <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true">
            <path
              d="M3.6 8.4l2.8 2.8 6-6.2"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
            />
          </svg>
        {/if}
      </button>
    {/if}
  {/each}
</div>
