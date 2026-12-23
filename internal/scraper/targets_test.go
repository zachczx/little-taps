package scraper

import "testing"

func TestTapTargetsFollowProfiles(t *testing.T) {
	emulator, w, h, err := TapTargets(AttendanceMode, "emulator")
	if err != nil || len(emulator) != 4 || w != 1344 || h != 2992 {
		t.Fatalf("emulator targets = %v %dx%d %v", emulator, w, h, err)
	}
	pixel, _, _, err := TapTargets(AttendanceMode, "pixel8pro")
	if err != nil || pixel[0] == emulator[0] {
		t.Fatalf("pixel profile should tap a different sign-in point, got %v %v", pixel, err)
	}
	if _, _, _, err := TapTargets(AttendanceMode, "tablet"); err == nil {
		t.Fatal("unknown profile must fail")
	}
	activity, _, _, err := TapTargets(ActivityMode, "")
	if err != nil || activity[0].Label != "Download" {
		t.Fatalf("activity targets = %v %v", activity, err)
	}
	if messages, _, _, err := TapTargets(MessagesMode, ""); err != nil || messages == nil || len(messages) != 0 {
		t.Fatalf("a messages run has no set points, got %v %v", messages, err)
	}
	for _, target := range append(emulator, activity...) {
		if target.X <= 0 || target.X >= w || target.Y <= 0 || target.Y >= h {
			t.Fatalf("target %v is off the %dx%d screen", target, w, h)
		}
	}
}
