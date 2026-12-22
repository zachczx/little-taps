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

// "Thu 10", for a row under a month heading.
export function dayInMonth(iso) {
  return `${format(iso, { weekday: 'short', year: undefined })} ${Number(iso.slice(8))}`;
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

// A run's step as a headline. The attendance step quotes the times it read, and
// an empty one means the app shows none for that side.
export function describeStep(message) {
  const read = /^Attendance (\S+): sign-in "(.*?)", sign-out "(.*?)"$/.exec(message);
  if (!read) return humaniseDates(message);
  const [, date, signIn, signOut] = read;
  return `${shortDate(date)}: ${signIn ? `in ${signIn}` : 'no sign-in'}, ${signOut ? `out ${signOut}` : 'no sign-out'}`;
}
