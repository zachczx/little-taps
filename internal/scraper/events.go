package scraper

// Event is a progress, warning, alert or result message from a run.
type Event struct {
	RunID          int    `json:"runId"`
	Kind           string `json:"kind"`
	Message        string `json:"message"`
	Current        string `json:"current,omitempty"`
	Saved          int    `json:"saved,omitempty"`
	File           string `json:"file,omitempty"`
	LogFile        string `json:"logFile,omitempty"`
	DiagnosticsDir string `json:"diagnosticsDir,omitempty"`
	// Photo names the attendance photo a question is about.
	Photo *MissingPhoto `json:"photo,omitempty"`
	// Page counts the attendance dates read so far, from 1, on the event
	// that starts each date.
	Page int `json:"page,omitempty"`
	// DaysTotal is the number of calendar days from the first date read to
	// the date the run will end at, when that end is known: a stop date or
	// the start of a year folder. DaysDone is how many of them are behind
	// the date being read. Both are 0 when the end is not known.
	DaysDone  int `json:"daysDone,omitempty"`
	DaysTotal int `json:"daysTotal,omitempty"`
	// Preflight is set on an error event when the run stopped at its
	// start-of-run screen check, before reading any photo.
	Preflight bool `json:"preflight,omitempty"`
}
