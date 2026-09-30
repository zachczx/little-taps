package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func buildScriptFixture(t *testing.T) string {
	t.Helper()
	script, err := os.ReadFile("build.ps1")
	if err != nil {
		t.Fatal(err)
	}
	fixture := t.TempDir()
	if err := os.WriteFile(filepath.Join(fixture, "build.ps1"), script, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fixture, ".tmp", "build"), 0o700); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func openExclusiveBuildLock(t *testing.T, filename string) syscall.Handle {
	t.Helper()
	name, err := syscall.UTF16PtrFromString(filename)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	return handle
}

func runFixtureBuild(t *testing.T, fixture string) (string, error) {
	t.Helper()
	shell, err := exec.LookPath("pwsh")
	if err != nil {
		shell, err = exec.LookPath("powershell")
	}
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, shell, "-NoProfile", "-ExecutionPolicy", "Bypass",
		"-File", filepath.Join(fixture, "build.ps1"), "-Target", "cli")
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("fixture build did not finish: %v", ctx.Err())
	}
	return string(output), err
}

func TestBuildRejectsConcurrentOwnerWithoutDeletingScratch(t *testing.T) {
	fixture := buildScriptFixture(t)
	marker := filepath.Join(fixture, ".tmp", "build", "owned.txt")
	if err := os.WriteFile(marker, []byte("active build"), 0o600); err != nil {
		t.Fatal(err)
	}
	lock := openExclusiveBuildLock(t, filepath.Join(fixture, ".tmp", "build.lock"))
	defer syscall.CloseHandle(lock)
	output, err := runFixtureBuild(t, fixture)
	if err == nil || !strings.Contains(output, "Another build owns") {
		t.Fatalf("competing build did not reject the owner: %v, %s", err, output)
	}
	contents, err := os.ReadFile(marker)
	if err != nil || string(contents) != "active build" {
		t.Fatalf("competing build deleted owned scratch: %v, %q", err, contents)
	}
}

func TestFailedBuildReleasesLockAndCleansOwnedScratch(t *testing.T) {
	fixture := buildScriptFixture(t)
	// An invalid module makes the real Go build fail before any dependency access.
	if err := os.WriteFile(filepath.Join(fixture, "go.mod"), []byte("invalid-module-directive\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	output, err := runFixtureBuild(t, fixture)
	if err == nil || !strings.Contains(output, "go failed with exit code") {
		t.Fatalf("expected controlled build failure: %v, %s", err, output)
	}
	if _, err := os.Stat(filepath.Join(fixture, ".tmp", "build")); !os.IsNotExist(err) {
		t.Fatalf("failed build left scratch behind: %v", err)
	}
	lock := openExclusiveBuildLock(t, filepath.Join(fixture, ".tmp", "build.lock"))
	if err := syscall.CloseHandle(lock); err != nil {
		t.Fatal(err)
	}
}
