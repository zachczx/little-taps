import { countSkippedDays, hasClock, readPost, shortDate } from './dates.js';

// What the lines of a run's log mean, for the live log and one read from a file.
// Events are { id, kind, message, time, current?, file? }, newest first.

const modeNames = { activity: 'Activity', attendance: 'Attendance', messages: 'Messages' };

export function modeName(mode) {
  return modeNames[mode] ?? mode;
}

export function isSkippedDays(event) {
  return event.kind === 'progress' && countSkippedDays(event.message) > 0;
}

export function isAlreadySaved(event) {
  return event.kind === 'progress' && /already saved/i.test(event.message);
}

// The line that says where a failed run's diagnostics are. It is a warning to
// the scraper, but the failure itself is the line to look at.
export function isDiagnosticsNote(event) {
  return event.kind === 'warning' && event.message === 'Saved failure diagnostics';
}

export function isNotedMissing(event) {
  return event.kind === 'warning' && Boolean(event.file?.endsWith('.no-photo.txt'));
}

export function isIssue(event) {
  return (
    ['error', 'question'].includes(event.kind) ||
    (event.kind === 'alert' && !isClosing(event)) ||
    (event.kind === 'warning' && !isNotedMissing(event) && !isDiagnosticsNote(event))
  );
}

// The log's filters, and what each one's button counts.
export const logFilters = {
  saved: (event) => event.kind === 'saved',
  skipped: isSkippedDays,
  already: isAlreadySaved,
  noted: isNotedMissing,
  retry: (event) => event.kind === 'retry',
  issues: isIssue
};

// Whether a run counts the posts it saves, as one for only those does.
export function savedPosts(events) {
  return events.some(
    (event) =>
      (event.kind === 'saved' && readPost(event.message)?.does === 'pictured') ||
      // One that had them all already says so only as it ends.
      (event.kind === 'alert' && /: \d+ post(?: picture)?\(s\) saved\./.test(event.message))
  );
}

export function countEvents(events) {
  const count = (test) => events.filter(test).length;
  return {
    already: count(isAlreadySaved),
    skipped: events.reduce(
      (sum, event) => sum + (isSkippedDays(event) ? countSkippedDays(event.message) : 0),
      0
    ),
    noted: count(isNotedMissing),
    retry: count(logFilters.retry),
    issues: count(isIssue),
    pages: count((event) => event.kind === 'progress' && /^Attendance \S+: /.test(event.message))
  };
}

// Reads a run's log file. A line is "2026-12-22 18:04:05.100 [saved] message",
// then " | current=…", " | saved=…" and " | file=…" where it has them. A message
// can go on over more lines, and a long log starts with a line that says it is cut.
export function parseRunLog(text) {
  const events = [];
  const line =
    /^\d{4}-\d{2}-\d{2} (\d{2}:\d{2}:\d{2})\.\d+ \[(\w+)\] (.*?)(?: \| current=(\d{4}-\d{2}-\d{2}))?(?: \| saved=\d+)?(?: \| file=(.*))?$/;
  text.split(/\r?\n/).forEach((raw, id) => {
    const read = line.exec(raw);
    if (read) {
      const [, time, kind, message, current, file] = read;
      events.push({ id, time, kind, message, current, file });
    } else if (raw && events.length) {
      events[events.length - 1].message += `\n${raw}`;
    } else if (raw) {
      events.push({ id, time: '', kind: 'info', message: raw, cut: true });
    }
  });
  return events.reverse();
}

// Every line of a log as text, oldest first, as Copy log gives it.
export function logText(events) {
  return [...events]
    .reverse()
    .map((event) =>
      [`${event.time} [${event.kind}] ${event.message}`, event.file].filter(Boolean).join(' | ')
    )
    .join('\n');
}

// How a run says that it is over, which the result above the log says too. The
// other alerts are about something on the way.
const closing = /^(Attendance|Activity|Messages|Checked) /;

// The alert a run ends with. A failure also has an error line of its own.
export function isClosing(event) {
  return event.kind === 'alert' && closing.test(event.message);
}

// Steps between days, or about where the run starts and ends. Some name a day that
// the run did not read.
const betweenDays =
  /^(Continuing from|Starting from|Reached|Stopped|Already have|Finding|The app lists|Nothing saved yet|Going back to|Read \d+ messages)\b/;

// How a messages run went. The alert it ends with says it again, unless alerts are off.
const messagesTotal = /^(Read \d+ messages and saved|Stopped at the \d+-file limit on) /;

// Lines about the whole run, not the day it was on when they came.
function isAboutRun(event) {
  if (['error', 'finished', 'stopped', 'info'].includes(event.kind)) return true;
  if (event.kind === 'progress') {
    return (
      betweenDays.test(event.message) ||
      /ExifTool/.test(event.message) ||
      (!event.current && closing.test(event.message))
    );
  }
  return (
    isDiagnosticsNote(event) ||
    isClosing(event) ||
    /^Could not write capture dates into|ExifTool/.test(event.message)
  );
}

// Whether a line outside any day is worth a row in the readable log.
function isReadable(event) {
  if (event.cut) return true;
  if (['finished', 'stopped', 'info', 'timing'].includes(event.kind)) return false;
  if (isClosing(event)) return !/ stopped: /.test(event.message);
  return event.kind !== 'progress' || isAboutRun(event);
}

// The readable log: a row for each day a run was on, holding its steps, and a row
// for each line about the run itself. Newest first, like the events. A line with
// no date of its own belongs to the day before it. The result of the run is left
// out, since it is shown above the log.
export function groupByDay(events) {
  const told = events.some((event) => event.message.startsWith('Messages finished: '));
  const rows = [];
  let day = null;
  let last = null; // the newest day, also once the run has said it is over
  for (let i = events.length - 1; i >= 0; i--) {
    const event = events[i];
    if (event.kind === 'timing') continue;
    if (isAboutRun(event) || (!event.current && !day)) {
      const repeated = event.kind === 'progress' && messagesTotal.test(event.message) && told;
      if (isReadable(event) && !repeated) rows.push({ id: event.id, event });
      // The day it failed on is where to look.
      if (event.kind === 'error' && last) last.failed = true;
      // What comes after the end is not about the last day.
      if (isClosing(event)) day = null;
      continue;
    }
    if (event.current && event.current !== day?.date) {
      day = { id: event.id, date: event.current, steps: [] };
      last = day;
      rows.push(day);
    }
    day.steps.unshift(event);
  }
  for (const row of rows) if (row.steps) Object.assign(row, describeDay(row));
  return rows.reverse();
}

// The photos a post or an activity saved are one line in an open day, in the place of
// the newest: "Water play, photo 7 of 21", then "Water play, 21 photos". The line that
// opened the post goes, since this one says as much. Each photo has its own line in
// the verbose log. Steps are newest first.
export function condense(steps) {
  const groups = new Map();
  const lines = [];
  for (const step of steps) {
    const post = readPost(step.message);
    const activity = step.kind === 'saved' && /^Saved activity photo \d+/.test(step.message);
    const key = post?.key ?? 'activity';
    if (post?.does === 'opening' && groups.has(key)) continue;
    if (post?.does !== 'saved' && !activity) {
      lines.push(step);
      continue;
    }
    let group = groups.get(key);
    if (!group) {
      group = { step, post, photos: 0, videos: 0, id: step.id };
      groups.set(key, group);
      lines.push(group);
    }
    if (post?.what === 'video' || /, a video$/.test(step.message)) group.videos += 1;
    else group.photos += 1;
    // The oldest line's, so that the row stays the same one as more are saved.
    group.id = step.id;
  }
  return lines.map((line) =>
    line.step ? { ...line.step, id: line.id, text: savedText(line) } : line
  );
}

function savedText({ post, photos, videos }) {
  const count = [
    photos && `${photos} photo${photos === 1 ? '' : 's'}`,
    videos && `${videos} video${videos === 1 ? '' : 's'}`
  ]
    .filter(Boolean)
    .join(', ');
  if (!post) return `${count} saved`;
  return post.number < post.total
    ? `${post.name}, ${post.what} ${post.number} of ${post.total}`
    : `${post.name}, ${count}`;
}

const sides = { signIn: 'sign-in', signOut: 'sign-out' };

// How a day went, such as "both saved", and whether it has a line to look at.
function describeDay({ steps, failed = false }) {
  const retries = steps.filter(logFilters.retry).length;
  const chat = steps.some((step) => /^(Reading|Saved) the messages of /.test(step.message));
  const outcome = chat
    ? chatOutcome(steps)
    : checkOutcome(steps) || attendanceOutcome(steps) || photoOutcome(steps);
  return {
    outcome,
    // A day of the chat that has not changed says nothing more once it is read.
    quiet: chat ? 'nothing new' : '',
    retries,
    attention: failed || retries > 0 || steps.some(isIssue) || steps.some(isNotedMissing),
    time: steps[0].time
  };
}

// A check of the saved photos counts them: "3 of 5 saved".
function checkOutcome(steps) {
  const counted = /^(?:Checked|Missing photos on|More photos on) .*?: (.+)$/;
  return steps.map((step) => counted.exec(step.message)?.[1]).find(Boolean) ?? '';
}

function attendanceOutcome(steps) {
  const read = steps
    .map((step) => /^Attendance \S+: sign-in "(.*?)", sign-out "(.*?)"$/.exec(step.message))
    .find(Boolean);
  const outcome = (side) => {
    const about = (test) => steps.some((step) => test(step) && step.message.includes(side));
    if (about(logFilters.saved)) return 'saved';
    if (about(isNotedMissing)) return 'has no photo';
    return about(isAlreadySaved) ? 'already saved' : '';
  };
  const [signIn, signOut] = [outcome(sides.signIn), outcome(sides.signOut)];
  if (signIn && signIn === signOut) {
    return { saved: 'both saved', 'already saved': 'already saved' }[signIn] ?? 'no photos';
  }
  if (signIn || signOut) {
    return [signIn && `sign-in ${signIn}`, signOut && `sign-out ${signOut}`]
      .filter(Boolean)
      .join(', ');
  }
  return read && !hasClock(read[1]) && !hasClock(read[2]) ? 'no times in the app' : '';
}

// A day of the chat: its files, and its text if that changed.
function chatOutcome(steps) {
  const saved = steps.filter(logFilters.saved).length;
  if (saved) return `${saved} file${saved === 1 ? '' : 's'} saved`;
  if (steps.some((step) => step.message.startsWith('Saved the messages of '))) return 'text saved';
  return steps.some(isAlreadySaved) ? 'already saved' : '';
}

function photoOutcome(steps) {
  const saved = steps.filter(logFilters.saved).length;
  if (savedPosts(steps)) {
    return `${saved} post${saved === 1 ? '' : 's'} saved`;
  }
  if (saved) return `${saved} photo${saved === 1 ? '' : 's'} saved`;
  if (steps.some(isAlreadySaved)) return 'already saved';
  if (steps.some((step) => / has no photos$/.test(step.message))) return 'no photos in the app';
  const others = steps.filter((step) => !logFilters.retry(step));
  return others.every((step) => step.message.startsWith('Passing ')) ? 'passed' : '';
}

// A day's row as one line of text.
export function dayTitle({ date, outcome, quiet, retries }, reading) {
  const parts = [shortDate(date), outcome || (reading ? 'reading' : quiet || 'nothing saved')];
  if (retries) parts.push(`${retries} ${retries === 1 ? 'retry' : 'retries'}`);
  return parts.join(', ');
}
