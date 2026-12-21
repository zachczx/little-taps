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
}
