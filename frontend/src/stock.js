// What a save folder still needs, worked out from its stocktake. The headline,
// the calendar and the shortcut that saves the missing days all read it here,
// so they cannot disagree.

function pad(value) {
  return String(value).padStart(2, '0');
}

export function isoDate(date) {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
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
// that year. target is the earliest date a run from today has to reach.
export function takeGaps(stock, today, settings) {
  const days = stock?.attendance ?? [];
  const gaps = { missing: [], half: [], noted: [], count: 0, target: '', todayOpen: false };
  if (stock?.mode !== 'attendance') return gaps;
  const holidays = new Set((stock.holidays ?? []).map((day) => day.date));
  const byDate = new Map(days.map((day) => [day.date, day]));
  const inYear = (iso) => !stock.year || iso.startsWith(`${stock.year}-`);

  const now = byDate.get(today);
  gaps.todayOpen =
    inYear(today) && expects(today, holidays, settings) && !(now?.signIn && now?.signOut);
  if (!days.length) return gaps;

  let first = days[0].date;
  let last = shiftDate(today, -1);
  if (stock.year) {
    if (first < `${stock.year}-01-01`) first = `${stock.year}-01-01`;
    if (last > `${stock.year}-12-31`) last = `${stock.year}-12-31`;
  }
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
  return gaps;
}
