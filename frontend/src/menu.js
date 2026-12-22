import { getContext, setContext } from 'svelte';

const key = Symbol('context-menu');

// The app provides one context menu; components open it with items
// { label, action, disabled?, checked? }, or { separator: true }. An item with
// checked, true or false, is an option that is on or off.
export function provideContextMenu(open) {
  setContext(key, open);
}

export function useContextMenu() {
  const open = getContext(key);
  return (event, items) => {
    event.preventDefault();
    event.stopPropagation();
    if (open) open(event.clientX, event.clientY, items);
  };
}
