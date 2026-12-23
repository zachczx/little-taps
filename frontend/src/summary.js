import { isVideo } from './bridge.js';
import { readPost } from './dates.js';
import { countEvents, isNotedMissing } from './log.js';

// What a run added, for the dialog that opens when it finishes.

function sideOf(text) {
  return /sign-(?:in|out)/.exec(text)?.[0] ?? '';
}

// What one event adds to the summary, or null: { date, what, side, count }. what is
// 'photo', 'video', 'post' for a picture of a post, 'noted' for a photo the app does not have, or 'unsaved' for one
// that is there and could not be saved. It is kept as each event comes, since the
// window lets go of the oldest events of a very long run.
export function runItem(event) {
  const item = { date: event.current ?? '', side: sideOf(event.message), count: 1 };
  if (event.kind === 'saved') {
    if (readPost(event.message)?.does === 'pictured') return { ...item, what: 'post' };
    return { ...item, what: event.file && isVideo(event.file) ? 'video' : 'photo' };
  }
  if (isNotedMissing(event)) return { ...item, what: 'noted' };
  if (event.kind === 'warning' && /^Could not save .*; carrying on$/s.test(event.message)) {
    const [, first, last] = /^Could not save items (\d+) to (\d+) /.exec(event.message) ?? [];
    return { ...item, what: 'unsaved', count: first ? last - first + 1 : 1 };
  }
  return null;
}

function tally(items) {
  const count = (what) =>
    items.reduce((sum, item) => sum + (item.what === what ? item.count : 0), 0);
  return {
    photos: count('photo'),
    videos: count('video'),
    posts: count('post'),
    noted: count('noted'),
    unsaved: count('unsaved')
  };
}

function groupBy(items, key) {
  const groups = new Map();
  for (const item of items) {
    const name = key(item);
    if (!groups.has(name)) groups.set(name, []);
    groups.get(name).push(item);
  }
  return [...groups].sort(([a], [b]) => (a < b ? 1 : -1));
}

export const added = (group) => group.photos + group.videos + group.posts;

// The items by month and day, both newest first, with the totals of each. days counts
// the ones something was saved for.
export function summarise(items) {
  const dated = items.filter((item) => item.date);
  const months = groupBy(dated, (item) => item.date.slice(0, 7)).map(([month, inMonth]) => {
    const days = groupBy(inMonth, (item) => item.date).map(([date, onDay]) => ({
      date,
      ...tally(onDay),
      text: describeDay(onDay)
    }));
    return { month, ...tally(inMonth), list: days, days: days.filter(added).length };
  });
  const saved = months.flatMap((month) => month.list.filter(added));
  return {
    ...tally(items),
    months,
    days: saved.length,
    first: saved.at(-1)?.date ?? '',
    last: saved[0]?.date ?? ''
  };
}

export function countSaved({ photos, videos, posts }) {
  return [
    [photos, 'photo'],
    [videos, 'video'],
    [posts, 'post']
  ]
    .filter(([count]) => count)
    .map(([count, what]) => `${count} ${what}${count === 1 ? '' : 's'}`)
    .join(', ');
}

// "Sign-in and sign-out", "Sign-in, no sign-out photo" or "12 photos, 1 video".
function describeDay(items) {
  const sides = (what) =>
    ['sign-in', 'sign-out'].filter((side) =>
      items.some((item) => item.what === what && item.side === side)
    );
  const counts = tally(items);
  const saved = sides('photo').join(' and ') || countSaved(counts);
  const noted = sides('noted');
  const text = [
    saved,
    noted.length && `no ${noted.join(' or ')} photo`,
    counts.unsaved && `${counts.unsaved} not saved`
  ]
    .filter(Boolean)
    .join(', ');
  return text.charAt(0).toUpperCase() + text.slice(1);
}

// How a check of the saved photos came out, from the line it ends with.
export function checkResult(events) {
  const text =
    events.find(
      (event) => event.kind === 'progress' && /^Checked .* photos in the app/.test(event.message)
    )?.message ?? '';
  const missing = Number(/, (\d+) missing: /.exec(text)?.[1] ?? 0);
  return { text, missing };
}

// How many pictures of posts a run saved beside the photos.
export function countPictured(events) {
  return events.filter(
    (event) => event.kind === 'progress' && readPost(event.message)?.does === 'pictured'
  ).length;
}

// The lines of the log that still need a look: not the questions, which were
// answered, nor what the summary counts itself.
export function countWarnings(events) {
  return countEvents(events.filter((event) => event.kind !== 'question' && !runItem(event))).issues;
}
