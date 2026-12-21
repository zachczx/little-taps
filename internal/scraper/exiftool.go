package scraper

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

const exifToolTimeout = 30 * time.Second

// errExifProtocol marks a persistent ExifTool process that stopped answering
// in the -stay_open protocol, as opposed to ExifTool reporting a bad file.
var errExifProtocol = errors.New("ExifTool stay_open protocol failed")

// exifTool writes photo metadata through one persistent ExifTool process
// (-stay_open) instead of starting Perl for every photo. If that process cannot
// start or stops following the protocol, it falls back to one ExifTool process
// per file for the rest of the run. A nil *exifTool always uses one process per
// file.
type exifTool struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	stdout  *bufio.Reader
	stderr  *bufio.Reader
	seq     int
	oneShot bool
	timeout time.Duration
}

func newExifTool() *exifTool {
	return &exifTool{timeout: exifToolTimeout}
}

func metadataArgs(file string, timestamp time.Time) []string {
	stamp := timestamp.Format("2006:01:02 15:04:05")
	fileStamp := timestamp.Format("2006:01:02 15:04:05-07:00")
	args := []string{
		"-overwrite_original",
		"-DateTimeOriginal=" + stamp,
		"-CreateDate=" + stamp,
		"-FileModifyDate=" + fileStamp,
	}
	if runtime.GOOS == "windows" {
		args = append(args, "-FileCreateDate="+fileStamp)
	}
	return append(args, file)
}

// writeMetadata runs one ExifTool process for one file.
func writeMetadata(ctx context.Context, file string, timestamp time.Time) error {
	callCtx, cancel := context.WithTimeout(ctx, exifToolTimeout)
	defer cancel()
	cmd := exec.CommandContext(callCtx, "exiftool", metadataArgs(file, timestamp)...)
	cmd.WaitDelay = 2 * time.Second
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ExifTool failed for %s: %w: %s", file, err, strings.TrimSpace(string(output)))
	}
	return nil
}

// Write sets the photo timestamps on file.
func (e *exifTool) Write(ctx context.Context, file string, timestamp time.Time) error {
	if e == nil {
		return writeMetadata(ctx, file, timestamp)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.oneShot && e.cmd == nil {
		if err := e.startLocked(); err != nil {
			e.oneShot = true
		}
	}
	if e.oneShot {
		return writeMetadata(ctx, file, timestamp)
	}
	err := e.executeLocked(ctx, file, metadataArgs(file, timestamp))
	if errors.Is(err, errExifProtocol) {
		e.stopLocked()
		e.oneShot = true
		return writeMetadata(ctx, file, timestamp)
	}
	return err
}

func (e *exifTool) startLocked() error {
	cmd := exec.Command("exiftool", "-stay_open", "True", "-@", "-")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	e.cmd, e.stdin = cmd, stdin
	e.stdout, e.stderr = bufio.NewReader(stdout), bufio.NewReader(stderr)
	return nil
}

type exifResult struct {
	text string
	err  error
}

func (e *exifTool) executeLocked(ctx context.Context, file string, args []string) error {
	e.seq++
	marker := fmt.Sprintf("{ready%d}", e.seq)
	var command strings.Builder
	// Argument files are read as UTF-8 only when told, which matters for
	// non-ASCII folder names on Windows.
	command.WriteString("-charset\nfilename=UTF8\n")
	for _, arg := range args {
		command.WriteString(arg)
		command.WriteByte('\n')
	}
	// -echo4 writes the marker to stderr after the command, so both streams can
	// be read up to the end of this command's output.
	fmt.Fprintf(&command, "-echo4\n%s\n-execute%d\n", marker, e.seq)
	if _, err := io.WriteString(e.stdin, command.String()); err != nil {
		return fmt.Errorf("%w: %v", errExifProtocol, err)
	}

	stdout := make(chan exifResult, 1)
	stderr := make(chan exifResult, 1)
	go func() { text, err := readUntilMarker(e.stdout, marker); stdout <- exifResult{text, err} }()
	go func() { text, err := readUntilMarker(e.stderr, marker); stderr <- exifResult{text, err} }()

	timeout := time.NewTimer(e.timeout)
	defer timeout.Stop()
	var out, errOut exifResult
	for received := 0; received < 2; {
		select {
		case out = <-stdout:
			received++
			stdout = nil
		case errOut = <-stderr:
			received++
			stderr = nil
		case <-ctx.Done():
			e.stopLocked()
			return ctx.Err()
		case <-timeout.C:
			e.stopLocked()
			return fmt.Errorf("ExifTool timed out after %s for %s", e.timeout, file)
		}
	}
	if out.err != nil || errOut.err != nil {
		return fmt.Errorf("%w: %v", errExifProtocol, errors.Join(out.err, errOut.err))
	}
	if strings.Contains(out.text, "weren't updated") ||
		!(strings.Contains(out.text, "image files updated") || strings.Contains(out.text, "image files unchanged")) {
		return fmt.Errorf("ExifTool failed for %s: %s", file, strings.TrimSpace(errOut.text+"\n"+out.text))
	}
	return nil
}

func readUntilMarker(reader *bufio.Reader, marker string) (string, error) {
	var text strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if strings.TrimSpace(line) == marker {
			return text.String(), nil
		}
		text.WriteString(line)
		if err != nil {
			return text.String(), err
		}
	}
}

// stopLocked ends the persistent process; the next Write starts a new one.
func (e *exifTool) stopLocked() {
	if e.cmd == nil {
		return
	}
	_ = e.stdin.Close()
	_ = e.cmd.Process.Kill()
	_ = e.cmd.Wait()
	e.cmd, e.stdin, e.stdout, e.stderr = nil, nil, nil, nil
}

// Close asks the persistent process to exit, killing it if it does not.
func (e *exifTool) Close() {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cmd == nil {
		return
	}
	_, _ = io.WriteString(e.stdin, "-stay_open\nFalse\n")
	_ = e.stdin.Close()
	done := make(chan struct{})
	cmd := e.cmd
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
	e.cmd, e.stdin, e.stdout, e.stderr = nil, nil, nil, nil
}
