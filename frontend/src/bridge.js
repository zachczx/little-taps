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
