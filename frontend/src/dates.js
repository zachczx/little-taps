// Dates as the window writes them for people. ISO dates stay in filenames, the
// run log and Copy date. Each function takes an ISO date such as 2026-12-10 and
// returns anything else unchanged.

function format(iso, options) {
  const date = new Date(`${iso}T00:00:00`);
  if (Number.isNaN(date.getTime())) return iso;
  const year = date.getFullYear() === new Date().getFullYear() ? undefined : 'numeric';
  return date.toLocaleDateString('en-GB', { year, ...options }).replace(',', '');
}

// "Thursday 10 December", with the year when it is not this year.
export function longDate(iso) {
  return format(iso, { weekday: 'long', day: 'numeric', month: 'long' });
}

// "Thu 10 Dec", with the year when it is not this year.
export function shortDate(iso) {
  return format(iso, { weekday: 'short', day: 'numeric', month: 'short' });
}

// "10 Dec", with the year when it is not this year.
export function dayMonth(iso) {
  return format(iso, { day: 'numeric', month: 'short' });
}

// "Fri 18", for a day listed under its month.
export function dayInMonth(iso) {
  const date = new Date(`${iso}T00:00:00`);
  if (Number.isNaN(date.getTime())) return iso;
  return `${date.toLocaleDateString('en-GB', { weekday: 'short' })} ${date.getDate()}`;
}

// "December 2026", from a month such as 2026-12.
export function monthName(month) {
  return month && format(`${month}-01`, { month: 'long', year: 'numeric' });
}

// The last day of a month such as 2026-12, as 2026-12-31.
export function monthEnd(month) {
  const [year, number] = month.split('-').map(Number);
  return `${month}-${new Date(year, number, 0).getDate()}`;
}

// Rewrites the ISO dates inside a message, and leaves those that are part of a
// filename or a path.
export function humaniseDates(text) {
  return text.replace(/(?<![\w\\/.-])\d{4}-\d{2}-\d{2}(?![\w\\/-]|\.\w)/g, (iso) => shortDate(iso));
}

// A message from the Go side as a sentence. Its errors start in lower case.
export function asSentence(text) {
  const plain = humaniseDates(text);
  return plain.charAt(0).toUpperCase() + plain.slice(1);
}

const failures = [
  [
    /^the app is open on (\S+), before the requested end date \S+;.*$/,
    'The app is open on $1, so it has no newer days to read. Go to today in it, then run again.'
  ],
  [
    /^attendance date (?:did not change after Previous from|stayed at) (\S+?)(?: after Previous)?;.*$/,
    'The app stayed on $1 after tapping Previous. Check the app, then run again.'
  ],
  [
    /^attendance grid disappeared$/,
    'The attendance grid went off the screen. Open it in the app, then run again.'
  ],
  [
    /^could not return to attendance grid;.*$/,
    'The run could not get back to the attendance grid. Open it in the app, then run again.'
  ]
];

// Why a run failed, in the owner's words where the scraper's are terse. One
// that is not listed is shown as it came.
export function describeFailure(message) {
  const known = failures.find(([pattern]) => pattern.test(message));
  return asSentence(known ? message.replace(...known) : message);
}

// What the preflight check read off the attendance grid, as a line of text.
export function describeGrid(detail) {
  const read = /^visible \(date="(.*?)", sign-in="(.*?)", sign-out="(.*?)"\)$/.exec(detail);
  if (!read) return '';
  const day = new Date(read[1].replaceAll('--', '-'));
  if (Number.isNaN(day.getTime())) return read[1];
  return shortDate(
    [day.getFullYear(), day.getMonth() + 1, day.getDate()]
      .map((part) => String(part).padStart(2, '0'))
      .join('-')
  );
}

// Whether the app shows a time for a side. These are its ways to show none, as
// attendanceTimestamp in the scraper reads them.
export function hasClock(clock) {
  return !['', '00:00', '--:--', 'null', 'none'].includes(clock.trim().toLowerCase());
}

// A run's step as a headline. The attendance step quotes the times it read, and
// an empty one means the app shows none for that side.
export function describeStep(message) {
  const done = /^(sign-in|sign-out) photo already saved or noted as missing; skipping$/.exec(
    message
  );
  if (done) return `${done[1] === 'sign-in' ? 'Sign-in' : 'Sign-out'} already saved or noted`;
  const post = readPost(message);
  if (post?.does === 'saved') {
    return `${post.name}, ${post.what} ${post.number} of ${post.total}`;
  }
  if (post?.does === 'opening') return `Opening ${post.name}, ${post.holds}`;
  if (post?.does === 'already') return `${post.name}, ${post.holds} already saved`;
  if (post?.does === 'pictured') return `${post.name}, post saved`;
  if (post?.does === 'kept') return `${post.name}, post already saved`;
  if (post?.does === 'empty') return `${post.name}, no photos`;
  const read = /^Attendance (\S+): sign-in "(.*?)", sign-out "(.*?)"$/.exec(message);
  if (!read) return humaniseDates(message);
  const [, date, signIn, signOut] = read;
  return `${shortDate(date)}: ${hasClock(signIn) ? `in ${signIn}` : 'no sign-in'}, ${hasClock(signOut) ? `out ${signOut}` : 'no sign-out'}`;
}

const post = String.raw`(?<clock>\d{1,2}:\d{2}) (?<quoted>"(?:[^"\\]|\\.)*")`;
const postLines = Object.entries({
  saved: `^Saved (?<what>photo|video) (?<number>\\d+) of (?<total>\\d+) from ${post}$`,
  opening: `^Opening ${post} on \\S+: (?<holds>.+)$`,
  already: `^Already saved ${post} on \\S+ \\((?<holds>.+)\\)$`,
  pictured: `^(?:Saved|Pictured) the post ${post}$`,
  kept: `^Already saved the (?:post|picture of) ${post}$`,
  empty: `^${post} on \\S+ has no photos$`
}).map(([does, pattern]) => [does, new RegExp(pattern)]);

// The post a feed run's line is about, or null: { does, key, name, what, number, total,
// holds }. The scraper quotes a post as 13:31 "Water play", and one without a title is
// named by its time.
export function readPost(message) {
  for (const [does, pattern] of postLines) {
    const read = pattern.exec(message)?.groups;
    if (!read) continue;
    let title = read.quoted.slice(1, -1);
    try {
      title = JSON.parse(read.quoted);
    } catch {
      // Go escapes a few characters in ways JSON does not. The text still reads.
    }
    return {
      does,
      key: read.clock + read.quoted,
      name: title === 'untitled post' ? `Post at ${read.clock}` : title,
      what: read.what,
      number: Number(read.number),
      total: Number(read.total),
      holds: read.holds
    };
  }
  return null;
}

// A row of the readable log. A failure reads as it does in the centre pane, and a
// saved attendance photo names its day, which the scraper's message leaves out.
export function describeEvent(event) {
  if (event.kind === 'error') return describeFailure(event.message);
  if (['saved', 'pictured'].includes(readPost(event.message)?.does)) {
    return describeStep(event.message);
  }
  const activity = /^Saved activity photo (\d+)(, a video)?$/.exec(event.message);
  if (activity) return `${activity[2] ? 'Video' : 'Photo'} ${activity[1]}`;
  const read = /^Saved (sign-in|sign-out) attendance photo$/.exec(event.message);
  if (!read || !event.current) return event.message;
  return `${read[1] === 'sign-in' ? 'Sign-in' : 'Sign-out'} saved, ${event.current}`;
}

// How many days a "Skipped Sat 19 Dec, Sun 20 Dec" message names.
export function countSkippedDays(message) {
  if (!message.startsWith('Skipped ')) return 0;
  return message.match(/\b(Mon|Tue|Wed|Thu|Fri|Sat|Sun) \d{1,2} [A-Z][a-z]{2}\b/g)?.length ?? 0;
}

// When something ran, as "Wed 23 Dec, 10:04 to 10:11", with both days when it went
// past midnight. Takes times in milliseconds.
export function timeSpan(start, end) {
  const day = (time) =>
    new Date(time)
      .toLocaleDateString('en-GB', { weekday: 'short', day: 'numeric', month: 'short' })
      .replace(',', '');
  const clock = (time) =>
    new Date(time).toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
  const until = day(start) === day(end) ? clock(end) : `${day(end)}, ${clock(end)}`;
  return `${day(start)}, ${clock(start)} to ${until}`;
}

// "45 s", "7 min 12 s" or "1 h 5 min".
export function duration(milliseconds) {
  const seconds = Math.max(0, Math.round(milliseconds / 1000));
  const minutes = Math.floor(seconds / 60);
  if (minutes >= 60) return `${Math.floor(minutes / 60)} h ${minutes % 60} min`;
  return minutes ? `${minutes} min ${seconds % 60} s` : `${seconds} s`;
}
