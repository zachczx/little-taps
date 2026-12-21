export function callGo(method, ...args) {
  const fn = window.go?.desktop?.App?.[method];
  if (!fn) {
    return Promise.reject(new Error('Desktop bridge unavailable. Open this window through Wails.'));
  }
  return fn(...args);
}

export function onScrapeEvent(callback) {
  const runtime = window.runtime;
  if (!runtime?.EventsOnMultiple) return () => {};
  runtime.EventsOnMultiple('scrape:event', callback, -1);
  return () => runtime.EventsOff('scrape:event');
}

export function onFolderDrop(callback) {
  const runtime = window.runtime;
  if (!runtime?.EventsOnMultiple) return () => {};
  runtime.EventsOnMultiple('desktop:folder-dropped', callback, -1);
  return () => runtime.EventsOff('desktop:folder-dropped');
}

// A saved photo served by the desktop app's asset handler: kind 'thumb' is a
// small cached JPEG at most width pixels wide, 'photo' is the original file.
export function photoURL(kind, folder, path, width) {
  const query = new URLSearchParams({ folder: folder.trim(), path });
  if (width) query.set('w', String(width));
  return `/${kind}?${query}`;
}

// The ISO date the window shows everywhere, with the weekday when asked:
// "Wed 2026-12-09".
export function formatDate(iso, withWeekday = false) {
  if (!withWeekday) return iso;
  const weekday = new Date(`${iso}T00:00:00`).toLocaleDateString('en-GB', { weekday: 'short' });
  return `${weekday} ${iso}`;
}
