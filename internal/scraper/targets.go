package scraper

// TapTarget is a screen point a run taps or swipes through, in device pixels.
type TapTarget struct {
	Label string `json:"label"`
	X     int    `json:"x"`
	Y     int    `json:"y"`
}

// TapTargets lists the points a run in mode taps on a screen of the returned
// width and height, so an interface can draw them over a screenshot.
func TapTargets(mode Mode, profile string) (targets []TapTarget, width, height int, err error) {
	if mode == AttendanceMode {
		if profile == "" {
			profile = "emulator"
		}
		coords, err := attendanceProfile(profile)
		if err != nil {
			return nil, 0, 0, err
		}
		return []TapTarget{
			{Label: "Sign-in", X: coords.signIn.x, Y: coords.signIn.y},
			{Label: "Sign-out", X: coords.signOut.x, Y: coords.signOut.y},
			{Label: "Download", X: coords.download.x, Y: coords.download.y},
			{Label: "Previous", X: coords.previous.x, Y: coords.previous.y},
		}, coords.screen.width, coords.screen.height, nil
	}
	if mode == MessagesMode {
		// It finds everything it taps on the screen as it goes.
		return []TapTarget{}, activityScreenSize.width, activityScreenSize.height, nil
	}
	return []TapTarget{
		{Label: "Download", X: activityCoordinates.download.x, Y: activityCoordinates.download.y},
		{Label: "Close", X: activityCoordinates.close.x, Y: activityCoordinates.close.y},
		{Label: "Swipe", X: activityCoordinates.swipeFrom.x, Y: activityCoordinates.swipeFrom.y},
		{Label: "Swipe end", X: activityCoordinates.swipeTo.x, Y: activityCoordinates.swipeTo.y},
	}, activityScreenSize.width, activityScreenSize.height, nil
}
