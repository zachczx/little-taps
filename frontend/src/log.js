import { countSkippedDays, shortDate } from './dates.js';

// What the lines of a run's log mean, for the live log and one read from a file.
// Events are { id, kind, message, time, current?, file? }, newest first.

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
    ['error', 'alert', 'question'].includes(event.kind) ||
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
      events.push({ id, time: '', kind: 'info', message: raw });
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

// Progress lines worth a row of their own outside a day.
const readableProgress = /^(Skipped|Already|Reached|Stopped|Starting|Continuing|Checked|Nothing)/;

// Lines about the whole run, not the day it was on when they came.
function isAboutRun(event) {
  return (
    ['error', 'finished', 'stopped', 'info'].includes(event.kind) ||
    isDiagnosticsNote(event) ||
    (event.kind === 'progress' && !event.current && readableProgress.test(event.message)) ||
    (event.kind === 'alert' && /^(Attendance|Activity) /.test(event.message))
  );
}

function isReadable(event) {
  if (['finished', 'stopped', 'info', 'timing'].includes(event.kind)) return false;
  return event.kind !== 'progress' || readableProgress.test(event.message);
}

// The readable log: a row for each day a run was on, holding its steps, and a row
// for each line about the run itself. Newest first, like the events. A line with
// no date of its own belongs to the day before it. The result of the run is left
// out, since it is shown above the log.
export function groupByDay(events) {
  const rows = [];
  let day = null;
  for (let i = events.length - 1; i >= 0; i--) {
    const event = events[i];
    if (event.kind === 'timing') continue;
    if (isAboutRun(event) || (!event.current && !day)) {
      if (isReadable(event)) rows.push({ id: event.id, event });
      // The day it failed on is where to look.
      if (event.kind === 'error' && day) day.failed = true;
      continue;
    }
    if (event.current && event.current !== day?.date) {
      day = { id: event.id, date: event.current, steps: [] };
      rows.push(day);
    }
    day.steps.unshift(event);
  }
  for (const row of rows) if (row.steps) Object.assign(row, describeDay(row));
  return rows.reverse();
}

const sides = { signIn: 'sign-in', signOut: 'sign-out' };

// How a day went, such as "both saved", and whether it has a line to look at.
function describeDay({ steps, failed = false }) {
  const retries = steps.filter(logFilters.retry).length;
  const issue = steps.some(isIssue);
  const attention = failed || issue || retries > 0 || steps.some(isNotedMissing);
  const results = [];
  const attendance = steps.some(
    (step) => /^Attendance \S+: /.test(step.message) || /(sign-in|sign-out) /.test(step.message)
  );
  if (attendance) {
    const outcome = (side) => {
      if (steps.some((step) => step.kind === 'saved' && step.message.includes(side)))
        return 'saved';
      if (steps.some((step) => isNotedMissing(step) && step.message.includes(side))) {
        return 'has no photo';
      }
      return steps.some((step) => isAlreadySaved(step) && step.message.startsWith(side))
        ? 'already saved'
        : '';
    };
    const [first, second] = [outcome(sides.signIn), outcome(sides.signOut)];
    if (first && first === second) {
      results.push({ saved: 'both saved', 'already saved': 'already saved' }[first] ?? 'no photos');
    } else {
      if (first) results.push(`sign-in ${first}`);
      if (second) results.push(`sign-out ${second}`);
    }
  } else {
    const saved = steps.filter(logFilters.saved).length;
    if (saved) results.push(`${saved} photo${saved === 1 ? '' : 's'} saved`);
    else if (steps.some(isAlreadySaved)) results.push('already saved');
    else if (steps.every((step) => step.message.startsWith('Passing '))) results.push('passed');
  }
  if (retries) results.push(`${retries} ${retries === 1 ? 'retry' : 'retries'}`);
  return {
    outcome: results.join(', '),
    settled: results.length > (retries ? 1 : 0),
    attention,
    time: steps[0].time
  };
}

// A day's row as one line of text.
export function dayTitle(row, reading) {
  const rest = row.outcome || (reading ? 'reading' : 'nothing saved');
  return `${shortDate(row.date)}, ${rest}`;
}
