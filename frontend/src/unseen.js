import { isVideo } from './bridge.js';

// The photos runs saved that have not been looked at yet. They are known by filename,
// which stays the same when a photo moves into its month folder.

// "2026-12-22_133105_007.jpg", from a path.
export function nameOf(path) {
  return path.split(/[\\/]/).pop();
}

// "2026-12-22", which every name the scraper gives starts with.
export function dateOf(path) {
  return nameOf(path).slice(0, 10);
}

// One name for a save folder however it is written.
export function folderKey(folder) {
  return folder.trim().replaceAll('/', '\\').replace(/\\+$/, '').toLowerCase();
}

// Whether a file is a document of the chat or a picture of an announcement, which have
// a name of their own after the number: 2026-12-21_165901_001_Medicine Form.pdf.
export function isDocument(path) {
  return /^\d{4}-\d{2}-\d{2}_\d{6}_\d+_/.test(nameOf(path));
}

// Whether it is a picture of an announcement's page.
export function isPage(path) {
  return isDocument(path) && /_\d+_page-\d+\.jpg$/.test(path);
}

// Whether it is a picture of a day's messages: 2026-12-21_165900_messages-01.jpg.
export function isChatPicture(path) {
  return /_\d{6}_messages-\d+\.jpg$/i.test(path);
}

// Whether a name can be one that a mode gives, since they may save to one folder.
// Photos of an activity and of the chat are named alike.
export function namedBy(mode, name) {
  if (/_sign-(in|out)\./.test(name)) return mode === 'attendance';
  return isDocument(name) || isChatPicture(name) ? mode === 'messages' : mode !== 'attendance';
}

// Every photo, video, document and picture of a post a stocktake holds, as paths,
// oldest day first.
export function savedFiles(stock) {
  if (!stock) return [];
  return [
    ...(stock.attendance ?? []).flatMap((day) =>
      [day.signIn, day.signOut].filter((side) => side?.status === 'photo').map((side) => side.file)
    ),
    ...(stock.activity ?? []).flatMap((day) => [
      ...(day.posts ?? []),
      ...(day.files ?? []),
      ...(day.documents ?? [])
    ])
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

// Whether a file is a feed run's picture of a post, not a photo from one.
export function isPost(path) {
  return /_post(-\d+)?\.jpg$/i.test(path);
}

// "3 new photos, 1 new video".
export function countNew(paths) {
  const documents = paths.filter(isDocument).length;
  const videos = paths.filter((path) => isVideo(path) && !isDocument(path)).length;
  const posts = paths.filter(isPost).length;
  const chat = paths.filter(isChatPicture).length;
  return [
    [paths.length - videos - posts - documents - chat, 'photo'],
    [videos, 'video'],
    [documents, 'document'],
    [posts, 'post'],
    [chat, 'picture', ' of messages']
  ]
    .filter(([count]) => count)
    .map(([count, what, rest = '']) => `${count} new ${what}${count === 1 ? '' : 's'}${rest}`)
    .join(', ');
}
