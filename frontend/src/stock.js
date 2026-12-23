// What a save folder still needs, worked out from its stocktake. The headline,
// the calendar and the shortcut that saves the missing days all read it here,
// so they cannot disagree.

function pad(value) {
  return String(value).padStart(2, '0');
}

export function isoDate(date) {
  return `${String(date.getFullYear()).padStart(4, '0')}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

export function todayISO() {
  return isoDate(new Date());
}

// The date some days after one, or before it.
export function shiftDate(iso, days) {
  const date = new Date(`${iso}T00:00:00`);
  date.setDate(date.getDate() + days);
  return isoDate(date);
}

export function isWeekend(iso) {
  const weekday = new Date(`${iso}T00:00:00`).getDay();
  return weekday === 0 || weekday === 6;
}

// Whether an attendance run reads a date, given the weekend and holiday settings.
export function expects(iso, holidays, { skipWeekends, skipHolidays }) {
  return !(skipWeekends && isWeekend(iso)) && !(skipHolidays && holidays.has(iso));
}

// The attendance days still to save, newest first in each list:
//   missing  nothing saved
//   half     nothing for one side, which a run can still save
//   noted    settled, with a note that the app has no photo for a side
// They run from the earliest saved date to yesterday. Dates before the earliest
// have not been reached, and today is not over, so it is told apart: todayOpen is
// whether today still has a side to save. A folder named for a year holds only
// that year, and pastYear says that the year is over: a run from today would start
// outside it. target is the earliest date a run from today has to reach, and newest
// the latest one it should start on or after.
export function takeGaps(stock, today, settings) {
  const days = stock?.attendance ?? [];
  const gaps = {
    missing: [],
    half: [],
    noted: [],
    count: 0,
    target: '',
    newest: '',
    todayOpen: false
  };
  gaps.pastYear = Boolean(stock?.year) && today > `${stock.year}-12-31`;
  if (stock?.mode !== 'attendance') return gaps;
  const holidays = new Set((stock.holidays ?? []).map((day) => day.date));
  const byDate = new Map(days.map((day) => [day.date, day]));
  const inYear = (iso) => !stock.year || iso.startsWith(`${stock.year}-`);

  const now = byDate.get(today);
  gaps.todayOpen =
    inYear(today) && expects(today, holidays, settings) && !(now?.signIn && now?.signOut);
  // A misplaced file from another year says nothing about this one.
  const first = days.find((day) => inYear(day.date))?.date;
  if (!first) return gaps;

  const last = gaps.pastYear ? `${stock.year}-12-31` : shiftDate(today, -1);
  for (let iso = last; iso >= first; iso = shiftDate(iso, -1)) {
    const day = byDate.get(iso);
    if (day?.signIn && day?.signOut) {
      if (day.signIn.status === 'missing' || day.signOut.status === 'missing') gaps.noted.push(iso);
    } else if (expects(iso, holidays, settings)) {
      (day ? gaps.half : gaps.missing).push(iso);
      gaps.target = iso;
    }
  }
  gaps.count = gaps.missing.length + gaps.half.length;
  gaps.newest = gaps.todayOpen ? today : [...gaps.missing, ...gaps.half].sort().at(-1);
  return gaps;
}

// The files of an activity day or a day of the chat: its photos and videos, and the
// documents of the chat.
export function filesOn(day) {
  return (day?.photos ?? 0) + (day?.documents?.length ?? 0);
}

// The day a messages run should start from, going by the save folder: the first one a
// run stopped in, else the last one saved, which may have had more messages since. An
// empty folder has none, and gets the start of this month or of the folder's own year.
export function nextMessages(stock, today) {
  const year = stock?.year ? String(stock.year) : '';
  const days = (stock?.activity ?? []).filter((day) => day.date.startsWith(year));
  const next = days.find((day) => day.partial) ?? days.at(-1);
  if (next) return next.date;
  return year && year !== today.slice(0, 4) ? `${year}-01-01` : `${today.slice(0, 7)}-01`;
}

function plural(count, word) {
  return `${count} ${word}${count === 1 ? '' : 's'}`;
}

// What days of the chat hold: the days, and "34 photos, 12 documents", or nothing where
// they have only text.
export function countChat(days) {
  const photos = days.reduce((sum, day) => sum + day.photos, 0);
  const documents = days.reduce((sum, day) => sum + (day.documents?.length ?? 0), 0);
  return {
    days: plural(days.length, 'day'),
    items: [photos && plural(photos, 'photo'), documents && plural(documents, 'document')]
      .filter(Boolean)
      .join(', ')
  };
}

// What activity days hold: "166 photos" and the 14 days they are on, or the posts
// where no day has a photo. A day whose posts had only text is not one with photos.
// withPosts counts the posts beside the photos, and then such a day too.
export function countActivity(days, withPosts = false) {
  const total = (count) => days.reduce((sum, day) => sum + count(day), 0);
  const photos = total((day) => day.photos);
  const posts = total((day) => day.posts?.length ?? 0);
  const onlyPosts = !photos && posts > 0;
  const showPosts = onlyPosts || (withPosts && posts > 0);
  return {
    days: plural(
      days.filter((day) => day.photos || (showPosts && day.posts?.length)).length,
      'day'
    ),
    items: [!onlyPosts && plural(photos, 'photo'), showPosts && plural(posts, 'post')]
      .filter(Boolean)
      .join(', ')
  };
}
