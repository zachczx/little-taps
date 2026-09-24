package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strings"
	"time"
)

const picturesDir = "/storage/emulated/0/Pictures"

type adbClient struct {
	serial  string
	timeout time.Duration
}

func newADB(serial string) *adbClient {
	return &adbClient{serial: serial, timeout: 30 * time.Second}
}

func (a *adbClient) run(ctx context.Context, args ...string) ([]byte, error) {
	callCtx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	fullArgs := append([]string{"-s", a.serial}, args...)
	output, err := exec.CommandContext(callCtx, "adb", fullArgs...).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("adb %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

func (a *adbClient) checkDevice(ctx context.Context) error {
	if strings.TrimSpace(a.serial) == "" {
		return fmt.Errorf("ADB serial cannot be empty")
	}
	output, err := a.run(ctx, "get-state")
	if err != nil {
		return fmt.Errorf("device %s: %w", a.serial, err)
	}
	if strings.TrimSpace(string(output)) != "device" {
		return fmt.Errorf("device %s is not ready: %s", a.serial, strings.TrimSpace(string(output)))
	}
	return nil
}

func (a *adbClient) shell(ctx context.Context, command string) ([]byte, error) {
	return a.run(ctx, "shell", command)
}

func (a *adbClient) tap(ctx context.Context, point coordinate) error {
	_, err := a.shell(ctx, fmt.Sprintf("input tap %d %d", point.x, point.y))
	return err
}

func (a *adbClient) back(ctx context.Context) error {
	_, err := a.shell(ctx, "input keyevent 4")
	return err
}

func (a *adbClient) swipe(ctx context.Context, from, to coordinate, duration time.Duration) error {
	_, err := a.shell(ctx, fmt.Sprintf("input swipe %d %d %d %d %d", from.x, from.y, to.x, to.y, duration.Milliseconds()))
	return err
}

func (a *adbClient) dumpUI(ctx context.Context) ([]byte, error) {
	if _, err := a.shell(ctx, "uiautomator dump /data/local/tmp/small-app-scraper-ui.xml"); err != nil {
		return nil, err
	}
	return a.run(ctx, "exec-out", "cat", "/data/local/tmp/small-app-scraper-ui.xml")
}

func (a *adbClient) listPictures(ctx context.Context) ([]string, error) {
	output, err := a.shell(ctx, "ls -1 -t -- "+shellQuote(picturesDir))
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range strings.Split(strings.ReplaceAll(string(output), "\r\n", "\n"), "\n") {
		name := strings.TrimSpace(line)
		if name != "" && name != "." && name != ".." {
			files = append(files, name)
		}
	}
	return files, nil
}

func (a *adbClient) waitNewPicture(ctx context.Context, before []string, wait time.Duration) (string, error) {
	known := make(map[string]bool, len(before))
	for _, name := range before {
		known[name] = true
	}
	deadline := time.Now().Add(wait)
	for {
		files, err := a.listPictures(ctx)
		if err != nil {
			return "", err
		}
		for _, name := range files {
			if !known[name] {
				if path.Base(name) != name || strings.ContainsAny(name, "\r\n") {
					return "", fmt.Errorf("unsafe downloaded filename %q", name)
				}
				return name, nil
			}
		}
		if time.Now().After(deadline) {
			return "", nil
		}
		if err := sleep(ctx, 500*time.Millisecond); err != nil {
			return "", err
		}
	}
}

func (a *adbClient) pull(ctx context.Context, name, local string) error {
	remote := path.Join(picturesDir, name)
	if _, err := a.run(ctx, "pull", remote, local); err != nil {
		return err
	}
	info, err := os.Stat(local)
	if err != nil {
		return fmt.Errorf("check pulled photo: %w", err)
	}
	if info.Size() == 0 {
		return fmt.Errorf("pulled photo is empty: %s", name)
	}
	return nil
}

func (a *adbClient) removePicture(ctx context.Context, name string) error {
	if path.Base(name) != name {
		return fmt.Errorf("unsafe downloaded filename %q", name)
	}
	_, err := a.shell(ctx, "rm -- "+shellQuote(path.Join(picturesDir, name)))
	return err
}

// adb shell executes through Android's shell. Quote remote paths separately from
// local os/exec arguments so filenames cannot become shell instructions.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func sleep(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
