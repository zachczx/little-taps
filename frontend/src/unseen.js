import { isVideo } from './bridge.js';

// The photos runs saved that have not been looked at yet. They are known by filename,
// which stays the same when a photo moves into its month folder.

// "2026-12-22_133105_007.jpg", from a path inside a save folder.
export function nameOf(path) {
  return path.split('/').pop();
}

// "2026-12-22", which every name the scraper gives starts with.
export function dateOf(path) {
  return nameOf(path).slice(0, 10);
}

// One name for a save folder however it is written.
export function folderKey(folder) {
  return folder.trim().replaceAll('/', '\\').replace(/\\+$/, '').toLowerCase();
}

// The mode a photo's name belongs to, since both may save to one folder.
export function modeOf(name) {
  return /_sign-(in|out)\./.test(name) ? 'attendance' : 'activity';
}

// Every photo and video a stocktake holds, as paths, oldest day first.
export function savedFiles(stock) {
  if (!stock) return [];
  return [
    ...(stock.attendance ?? []).flatMap((day) =>
      [day.signIn, day.signOut].filter((side) => side?.status === 'photo').map((side) => side.file)
    ),
    ...(stock.activity ?? []).flatMap((day) => day.files ?? [])
  ].filter(Boolean);
}

// The paths by day, in the order the days first come up.
export function byDay(paths) {
  const days = new Map();
  for (const path of paths) {
    const date = dateOf(path);
    if (!days.has(date)) days.set(date, []);
    days.get(date).push(path);
  }
  return [...days].map(([date, files]) => ({ date, files }));
}

// "3 new photos, 1 new video".
export function countNew(paths) {
  const videos = paths.filter(isVideo).length;
  return [
    [paths.length - videos, 'photo'],
    [videos, 'video']
  ]
    .filter(([count]) => count)
    .map(([count, what]) => `${count} new ${what}${count === 1 ? '' : 's'}`)
    .join(', ');
}
