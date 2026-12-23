export function callGo(method, ...args) {
  const fn = window.go?.desktop?.App?.[method];
  if (!fn) {
    return Promise.reject(new Error('Desktop bridge unavailable. Open this window through Wails.'));
  }
  return fn(...args);
}

// Opens a web page in the user's own browser.
export function openWebPage(url) {
  window.runtime?.BrowserOpenURL?.(url);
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
// keep lets the app store the thumbnail on disk.
export function photoURL(kind, folder, path, width, keep = false) {
  const query = new URLSearchParams({ folder: folder.trim(), path });
  if (width) query.set('w', String(width));
  if (keep) query.set('keep', '1');
  return `/${kind}?${query}`;
}

// Whether a saved file is a video, which has no thumbnail and opens in the default app.
export function isVideo(path) {
  return /\.(mp4|mov|3gp)$/i.test(path);
}

// Whether the window can show a saved file itself. Others open in the default app.
export function isPicture(path) {
  return /\.(jpe?g|png|gif)$/i.test(path);
}
