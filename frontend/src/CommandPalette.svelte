<script>
  import { untrack } from 'svelte';

  // A Ctrl+K list of every action in the window. commands are
  // { id, label, group, keys?, detail?, disabled?, run }. Typing filters by
  // every word, arrows move, Enter runs, Escape closes.
  let { commands = [], onClose = () => {} } = $props();

  let dialog = $state(null);
  let input = $state(null);
  let list = $state(null);
  let query = $state('');
  let active = $state(0);

  let matches = $derived.by(() => {
    const words = query.toLowerCase().split(/\s+/).filter(Boolean);
    return commands.filter((command) => {
      const text = `${command.group} ${command.label} ${command.detail ?? ''}`.toLowerCase();
      return words.every((word) => text.includes(word));
    });
  });

  // The matches under their group's heading. The commands come in group order, and
  // index is the place in the whole list, which the arrow keys move through.
  let groups = $derived.by(() => {
    const list = [];
    matches.forEach((command, index) => {
      let group = list.find((entry) => entry.name === command.group);
      if (!group) list.push((group = { name: command.group, items: [] }));
      group.items.push({ command, index });
    });
    return list;
  });

  $effect(() => {
    if (dialog && !dialog.open) {
      dialog.showModal();
      input?.focus();
    }
  });

  // A new query selects its first enabled match, so Enter always runs
  // something when anything can run.
  $effect(() => {
    void query;
    active = untrack(() =>
      Math.max(
        0,
        matches.findIndex((command) => !command.disabled)
      )
    );
  });

  $effect(() => {
    list?.querySelector(`[data-index="${active}"]`)?.scrollIntoView({ block: 'nearest' });
  });

  function run(command) {
    if (!command || command.disabled) return;
    onClose();
    command.run();
  }

  function move(by) {
    if (!matches.length) return;
    let next = active;
    for (let tries = 0; tries < matches.length; tries++) {
      next = (next + by + matches.length) % matches.length;
      if (!matches[next].disabled) break;
    }
    active = next;
  }

  function handleKeydown(event) {
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      move(1);
    } else if (event.key === 'ArrowUp') {
      event.preventDefault();
      move(-1);
    } else if (event.key === 'Enter') {
      event.preventDefault();
      run(matches[active]);
    } else if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      onClose();
    }
  }
</script>

<dialog
  class="palette-dialog"
  bind:this={dialog}
  aria-label="Command palette"
  onclose={onClose}
  onclick={(event) => {
    if (event.target === dialog) onClose();
  }}
>
  <div class="palette">
    <input
      class="palette-input"
      type="text"
      bind:this={input}
      bind:value={query}
      onkeydown={handleKeydown}
      placeholder="Type a command…"
      role="combobox"
      aria-expanded="true"
      aria-controls="palette-list"
      aria-activedescendant={matches[active] ? `palette-${matches[active].id}` : undefined}
      autocomplete="off"
      spellcheck="false"
    />
    <ul class="palette-list" id="palette-list" role="listbox" bind:this={list}>
      {#each groups as group (group.name)}
        <li class="palette-section" role="group" aria-label={group.name}>
          <span class="palette-heading" aria-hidden="true">{group.name}</span>
          <ul role="presentation">
            {#each group.items as { command, index } (command.id)}
              <li
                id={`palette-${command.id}`}
                class={['palette-item', { active: index === active, disabled: command.disabled }]}
                role="option"
                aria-selected={index === active}
                aria-disabled={command.disabled}
                data-index={index}
                onpointermove={() => (active = index)}
                onclick={() => run(command)}
                onkeydown={() => {}}
              >
                <span class="palette-label">
                  {command.label}
                  {#if command.detail}<small>{command.detail}</small>{/if}
                </span>
                {#if command.keys}<kbd>{command.keys}</kbd>{/if}
              </li>
            {/each}
          </ul>
        </li>
      {:else}
        <li class="palette-empty">No command matches “{query}”.</li>
      {/each}
    </ul>
  </div>
</dialog>
