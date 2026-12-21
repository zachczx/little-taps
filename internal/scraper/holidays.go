package scraper

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// sgPublicHolidays are Singapore's gazetted public holidays, with the Monday
// given when one falls on a Sunday, from the Ministry of Manpower's yearly
// announcements. Add each year when MOM publishes it, usually in June for
// the year after.
//   - 2025: MOM press release 5 Aug 2024, and Polling Day from MOM's public
//     holidays page.
//   - 2026: MOM press release 16 Jun 2025.
//   - 2027: MOM press release 18 Jun 2026.
var sgPublicHolidays = map[string]string{
	"2025-01-01": "New Year's Day",
	"2025-01-29": "Chinese New Year",
	"2025-01-30": "Chinese New Year",
	"2025-03-31": "Hari Raya Puasa",
	"2025-04-18": "Good Friday",
	"2025-05-01": "Labour Day",
	"2025-05-03": "Polling Day",
	"2025-05-12": "Vesak Day",
	"2025-06-07": "Hari Raya Haji",
	"2025-08-09": "National Day",
	"2025-10-20": "Deepavali",
	"2025-12-25": "Christmas Day",

	"2026-01-01": "New Year's Day",
	"2026-02-17": "Chinese New Year",
	"2026-02-18": "Chinese New Year",
	"2026-03-21": "Hari Raya Puasa",
	"2026-04-03": "Good Friday",
	"2026-05-01": "Labour Day",
	"2026-05-27": "Hari Raya Haji",
	"2026-05-31": "Vesak Day",
	"2026-06-01": "Vesak Day (observed)",
	"2026-08-09": "National Day",
	"2026-08-10": "National Day (observed)",
	"2026-11-08": "Deepavali",
	"2026-11-09": "Deepavali (observed)",
	"2026-12-25": "Christmas Day",

	"2027-01-01": "New Year's Day",
	"2027-02-06": "Chinese New Year",
	"2027-02-07": "Chinese New Year",
	"2027-02-08": "Chinese New Year (observed)",
	"2027-03-10": "Hari Raya Puasa",
	"2027-03-26": "Good Friday",
	"2027-05-01": "Labour Day",
	"2027-05-17": "Hari Raya Haji",
	"2027-05-20": "Vesak Day",
	"2027-08-09": "National Day",
	"2027-10-28": "Deepavali",
	"2027-12-25": "Christmas Day",
}

// Holiday is a Singapore public holiday.
type Holiday struct {
	Date string `json:"date"`
	Name string `json:"name"`
}

// PublicHolidays lists the Singapore public holidays the scraper knows,
// oldest first.
func PublicHolidays() []Holiday {
	holidays := make([]Holiday, 0, len(sgPublicHolidays))
	for date, name := range sgPublicHolidays {
		holidays = append(holidays, Holiday{Date: date, Name: name})
	}
	sort.Slice(holidays, func(i, j int) bool { return holidays[i].Date < holidays[j].Date })
	return holidays
}

// publicHoliday names the Singapore public holiday on date, if it is one.
func publicHoliday(date time.Time) (string, bool) {
	name, ok := sgPublicHolidays[date.Format("2006-01-02")]
	return name, ok
}

// holidaysKnown reports whether the public holidays of year are listed.
func holidaysKnown(year int) bool {
	prefix := fmt.Sprintf("%04d-", year)
	for date := range sgPublicHolidays {
		if strings.HasPrefix(date, prefix) {
			return true
		}
	}
	return false
}

// maxSkippedDays bounds the days skipped at once, so a mistake in the
// holiday list cannot send a run far past the dates it should read.
const maxSkippedDays = 6

// skippedDays lists the days before date that a run skips on its way to the
// previous day it should read: weekends when skipWeekends, and public
// holidays when skipHolidays. The list runs backwards from the day before.
func skippedDays(date time.Time, skipWeekends, skipHolidays bool) []time.Time {
	var skipped []time.Time
	for day := date.AddDate(0, 0, -1); len(skipped) < maxSkippedDays; day = day.AddDate(0, 0, -1) {
		weekend := day.Weekday() == time.Saturday || day.Weekday() == time.Sunday
		_, holiday := publicHoliday(day)
		if !(skipWeekends && weekend) && !(skipHolidays && holiday) {
			break
		}
		skipped = append(skipped, day)
	}
	return skipped
}

// describeSkipped names skipped days for the run log, oldest first, such as
// "Sat 6 Feb (Chinese New Year), Sun 7 Feb (Chinese New Year)".
func describeSkipped(days []time.Time) string {
	parts := make([]string, 0, len(days))
	for i := len(days) - 1; i >= 0; i-- {
		part := days[i].Format("Mon 2 Jan")
		if name, ok := publicHoliday(days[i]); ok {
			part += " (" + name + ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, ", ")
}
