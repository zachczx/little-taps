package scraper

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"

	"small-app-scraper/internal/proc"
)

const picturesDir = "/storage/emulated/0/Pictures"
const uiDumpPath = "/data/local/tmp/small-app-scraper-ui.xml"

// readAttempts bounds retries of ADB commands that only read device state.
const readAttempts = 3

type adbClient struct {
	serial     string
	executable string
	timeout    time.Duration
	// retryDelay is the base pause between read retries; zero retries at once.
	retryDelay time.Duration
	// pace scales the fixed waits for the app to settle; zero means 1.
	pace   float64
	runFn  func(context.Context, ...string) ([]byte, error)
	report func(Event)
}

func (a *adbClient) emit(event Event) {
	if a.report != nil {
		a.report(event)
	}
}

func newADB(serial, executable string) *adbClient {
	return &adbClient{serial: serial, executable: executable, timeout: 30 * time.Second, retryDelay: 500 * time.Millisecond}
}

func (a *adbClient) run(ctx context.Context, args ...string) ([]byte, error) {
	if a.runFn != nil {
		return a.runFn(ctx, args...)
	}
	callCtx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	fullArgs := append([]string{"-s", a.serial}, args...)
	cmd := exec.CommandContext(callCtx, a.executable, fullArgs...)
	proc.HideWindow(cmd)
	// A newly started ADB server can inherit the output pipe; stop waiting for it
	// shortly after the client exits or is killed.
	cmd.WaitDelay = 2 * time.Second
	output, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("adb %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

// runRead retries commands that only read device state, so a brief ADB or
// uiautomator failure does not end a run. Commands that change the device
// (taps, swipes, deletes) must use run and are attempted once.
func (a *adbClient) runRead(ctx context.Context, args ...string) ([]byte, error) {
	for attempt := 1; ; attempt++ {
		output, err := a.run(ctx, args...)
		if err == nil || ctx.Err() != nil || attempt == readAttempts {
			return output, err
		}
		a.emit(Event{Kind: "retry", Message: fmt.Sprintf("ADB read failed (attempt %d/%d); retrying: %v", attempt, readAttempts, err)})
		if err := sleep(ctx, time.Duration(attempt)*a.retryDelay); err != nil {
			return nil, err
		}
	}
}

func (a *adbClient) shellRead(ctx context.Context, command string) ([]byte, error) {
	return a.runRead(ctx, "shell", command)
}

func (a *adbClient) checkDevice(ctx context.Context) error {
	if strings.TrimSpace(a.serial) == "" {
		return fmt.Errorf("ADB serial cannot be empty")
	}
	output, err := a.runRead(ctx, "get-state")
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

// uiDumpCommand captures the UI in one device shell call. The previous dump is
// removed first so a failed capture cannot be read as current state, and the
// uiautomator message is reported only when no dump was written.
func uiDumpCommand() string {
	p := shellQuote(uiDumpPath)
	return "rm -f " + p + "; out=$(uiautomator dump " + p + " 2>&1); " +
		"if [ -s " + p + " ]; then cat " + p + "; else echo \"uiautomator dump failed: $out\" >&2; exit 1; fi"
}

func (a *adbClient) dumpUI(ctx context.Context) ([]byte, error) {
	return a.runRead(ctx, "shell", uiDumpCommand())
}

func (a *adbClient) screencap(ctx context.Context) ([]byte, error) {
	return a.run(ctx, "exec-out", "screencap", "-p")
}

func (a *adbClient) screenSize(ctx context.Context) (screenDimensions, error) {
	output, err := a.shellRead(ctx, "wm size")
	if err != nil {
		return screenDimensions{}, err
	}
	return parseWMSize(string(output))
}

func (a *adbClient) foregroundApp(ctx context.Context) (string, bool, error) {
	output, err := a.shellRead(ctx, "dumpsys window")
	if err != nil {
		return "", false, err
	}
	return parseForegroundApp(string(output))
}

func (a *adbClient) listPictures(ctx context.Context) ([]string, error) {
	output, err := a.shellRead(ctx, "ls -1 -t -- "+shellQuote(picturesDir))
	if err != nil {
		return nil, err
	}
	var files []string
	for _, line := range strings.Split(strings.ReplaceAll(string(output), "\r\n", "\n"), "\n") {
		name := line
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
		if !time.Now().Before(deadline) {
			return "", nil
		}
		if err := sleep(ctx, 500*time.Millisecond); err != nil {
			return "", err
		}
	}
}

// downloadPicture keeps the original directory snapshot across attempts so a
// late file from an earlier tap is still recognized before another swipe.
func (a *adbClient) downloadPicture(ctx context.Context, button coordinate, attempts int, wait time.Duration) (string, error) {
	before, err := a.listPictures(ctx)
	if err != nil {
		return "", err
	}
	for attempt := 1; attempt <= attempts; attempt++ {
		if err := a.tap(ctx, button); err != nil {
			return "", err
		}
		name, err := a.waitNewPicture(ctx, before, wait)
		if err != nil {
			return "", err
		}
		if name != "" {
			return name, nil
		}
		if attempt < attempts {
			a.emit(Event{Kind: "retry", Message: fmt.Sprintf("No photo after tap %d/%d; retrying", attempt, attempts)})
			if err := a.settle(ctx, time.Second); err != nil {
				return "", err
			}
			lateName, err := a.waitNewPicture(ctx, before, 0)
			if err != nil {
				return "", err
			}
			if lateName != "" {
				return lateName, nil
			}
		}
	}
	return "", fmt.Errorf("no new device photo after %d download attempts", attempts)
}

func (a *adbClient) pictureSize(ctx context.Context, name string) (int64, error) {
	if path.Base(name) != name {
		return 0, fmt.Errorf("unsafe downloaded filename %q", name)
	}
	remote := path.Join(picturesDir, name)
	output, err := a.shellRead(ctx, "wc -c < "+shellQuote(remote))
	if err != nil {
		return 0, err
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(output)), 10, 64)
	if err != nil || size < 0 {
		return 0, fmt.Errorf("invalid device file size for %q: %q", name, strings.TrimSpace(string(output)))
	}
	return size, nil
}

func (a *adbClient) waitStablePictureSize(ctx context.Context, name string, wait time.Duration) (int64, error) {
	deadline := time.Now().Add(wait)
	var previous int64
	for {
		size, err := a.pictureSize(ctx, name)
		if err != nil {
			return 0, err
		}
		if size > 0 && size == previous {
			return size, nil
		}
		previous = size
		if !time.Now().Before(deadline) {
			return 0, fmt.Errorf("device photo %q did not settle within %s", name, wait)
		}
		if err := sleep(ctx, 500*time.Millisecond); err != nil {
			return 0, err
		}
	}
}

func (a *adbClient) pull(ctx context.Context, name, local string, expectedSize int64) error {
	remote := path.Join(picturesDir, name)
	if _, err := a.run(ctx, "pull", remote, local); err != nil {
		return err
	}
	info, err := os.Stat(local)
	if err != nil {
		return fmt.Errorf("check pulled photo: %w", err)
	}
	if info.Size() != expectedSize {
		return fmt.Errorf("pulled photo %q has %d bytes; device had %d bytes", name, info.Size(), expectedSize)
	}
	deviceSize, err := a.pictureSize(ctx, name)
	if err != nil {
		return err
	}
	if deviceSize != expectedSize {
		return fmt.Errorf("device photo %q changed during pull (%d to %d bytes)", name, expectedSize, deviceSize)
	}
	return nil
}

// removePicture deletes a device download only if it still has the size that
// was verified locally. The size check and delete run in one device shell call
// so the file cannot change between them.
func (a *adbClient) removePicture(ctx context.Context, name string, expectedSize int64) error {
	if path.Base(name) != name {
		return fmt.Errorf("unsafe downloaded filename %q", name)
	}
	remote := shellQuote(path.Join(picturesDir, name))
	command := fmt.Sprintf(`s=$(wc -c < %s) || exit 1; if [ "$s" -eq %d ]; then rm -- %s && echo removed; else echo "size:$s"; fi`, remote, expectedSize, remote)
	output, err := a.shell(ctx, command)
	if err != nil {
		return err
	}
	result := strings.TrimSpace(string(output))
	if result == "removed" {
		return nil
	}
	if size, found := strings.CutPrefix(result, "size:"); found {
		return fmt.Errorf("device photo %q changed before cleanup (%d to %s bytes)", name, expectedSize, strings.TrimSpace(size))
	}
	return fmt.Errorf("unexpected cleanup result for %q: %q", name, result)
}

// adb shell executes through Android's shell. Quote remote paths separately from
// local os/exec arguments so filenames cannot become shell instructions.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

// paced scales a wait for the app to settle by the run's pace.
func (a *adbClient) paced(duration time.Duration) time.Duration {
	if a.pace <= 0 {
		return duration
	}
	return time.Duration(float64(duration) * a.pace)
}

// settle waits for the app to react to an input, scaled by the run's pace.
func (a *adbClient) settle(ctx context.Context, duration time.Duration) error {
	return sleep(ctx, a.paced(duration))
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
