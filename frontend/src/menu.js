import { getContext, setContext } from 'svelte';

const key = Symbol('context-menu');

// The app provides one context menu; components open it with items
// { label, action, disabled? }, or { separator: true }.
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
