//go:build desktop

package main

import "testing"

func TestParseDevices(t *testing.T) {
	devices := parseDevices("List of devices attached\n" +
		"emulator-5554\tdevice\n" +
		"phone-123\tunauthorized\n" +
		"* daemon started successfully\n")
	if len(devices) != 2 || devices[0].Serial != "emulator-5554" || devices[0].State != "device" || devices[1].State != "unauthorized" {
		t.Fatalf("unexpected devices: %+v", devices)
	}
}

func TestValidateScrapeRequest(t *testing.T) {
	valid := scrapeRequest{
		Mode: "activity", Serial: "emulator-5554", Output: "photos",
		Date: "2025-12-19", StartTime: "11:00:00", MaxItems: 10,
		DownloadAttempts: 3, StallMinutes: 1, Alert: "sound",
	}
	if err := validateScrapeRequest(valid); err != nil {
		t.Fatalf("valid activity request: %v", err)
	}
	invalid := valid
	invalid.DownloadAttempts = 11
	if err := validateScrapeRequest(invalid); err == nil {
		t.Fatal("unbounded download attempts must fail")
	}
	invalid = valid
	invalid.Date = ""
	if err := validateScrapeRequest(invalid); err == nil {
		t.Fatal("activity without a date must fail")
	}
	attendance := valid
	attendance.Mode = "attendance"
	attendance.Profile = "emulator"
	attendance.Until = "2025-12-01"
	if err := validateScrapeRequest(attendance); err != nil {
		t.Fatalf("valid attendance request: %v", err)
	}
	attendance.Profile = "unknown"
	if err := validateScrapeRequest(attendance); err == nil {
		t.Fatal("unknown coordinate profile must fail")
	}
}
