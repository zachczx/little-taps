package main

type runEvent struct {
	RunID          int    `json:"runId"`
	Kind           string `json:"kind"`
	Message        string `json:"message"`
	Current        string `json:"current,omitempty"`
	Saved          int    `json:"saved,omitempty"`
	File           string `json:"file,omitempty"`
	LogFile        string `json:"logFile,omitempty"`
	DiagnosticsDir string `json:"diagnosticsDir,omitempty"`
}
