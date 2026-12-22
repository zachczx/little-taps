package alert

import "testing"

func TestSplitMessage(t *testing.T) {
	long := "The attendance grid did not come back after the photo closed and the run could not find any of its cells: retry"
	for _, test := range []struct{ message, title, detail string }{
		{"This is a test alert from Little Taps.", "This is a test alert from Little Taps", ""},
		{"Attendance stopped: open D:\\a.b: denied", "Attendance stopped", "Open D:\\a.b: denied"},
		{"The sign-in photo for 2026-12-01 (08:31) did not download. Is it missing in the app?", "The sign-in photo for 2026-12-01 (08:31) did not download", "Is it missing in the app?"},
		{"Ready? Press Start.", "Ready?", "Press Start."},
		{long, "Little Taps", long},
	} {
		title, detail := splitMessage(test.message)
		if title != test.title || detail != test.detail {
			t.Errorf("%q: got %q and %q", test.message, title, detail)
		}
	}
}
