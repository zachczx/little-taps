package scraper

import (
	"bytes"
	"context"
	"encoding/binary"
	"image/color"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

// fakeJpegtran stands in for jpegtran in a test subprocess. "copy" writes
// the input to -outfile unchanged, as a rotation that keeps the EXIF segment
// would, and records the arguments in SCRAPER_TEST_JPEGTRAN_ARGS; "fail"
// exits as jpegtran does when -perfect cannot be met.
func fakeJpegtran(mode string, args []string) {
	if mode == "fail" {
		os.Stderr.WriteString("transformation is not perfect\n")
		os.Exit(1)
	}
	if record := os.Getenv("SCRAPER_TEST_JPEGTRAN_ARGS"); record != "" {
		_ = os.WriteFile(record, []byte(strings.Join(args, " ")), 0o600)
	}
	var out string
	for i, arg := range args {
		if arg == "-outfile" && i+1 < len(args) {
			out = args[i+1]
		}
	}
	data, err := os.ReadFile(args[len(args)-1])
	if err != nil || out == "" || os.WriteFile(out, data, 0o600) != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

// withOrientation returns a JPEG with an EXIF segment, after SOI, whose IFD0
// holds a resolution tag and the orientation.
func withOrientation(t *testing.T, jpegData []byte, order byteOrder, value uint16) []byte {
	t.Helper()
	tiff := []byte("II*\x00")
	if order == binary.BigEndian {
		tiff = []byte("MM\x00*")
	}
	tiff = order.AppendUint32(tiff, 8)
	tiff = order.AppendUint16(tiff, 2)
	entry := func(tag, kind uint16, count uint32, short uint16) {
		tiff = order.AppendUint16(tiff, tag)
		tiff = order.AppendUint16(tiff, kind)
		tiff = order.AppendUint32(tiff, count)
		tiff = order.AppendUint16(tiff, short)
		tiff = append(tiff, 0, 0)
	}
	entry(tagOrientation, tiffShort, 1, value)
	entry(0x0128, tiffShort, 1, 2) // ResolutionUnit: inches
	tiff = order.AppendUint32(tiff, 0)
	segment := append([]byte{0xFF, 0xE1, 0, 0}, exifHeader...)
	segment = append(segment, tiff...)
	binary.BigEndian.PutUint16(segment[2:], uint16(len(segment)-2))
	out := append([]byte{}, jpegData[:2]...)
	out = append(out, segment...)
	return append(out, jpegData[2:]...)
}

func useFakeJpegtran(t *testing.T, mode string) (executable, argsFile string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	argsFile = filepath.Join(t.TempDir(), "args")
	t.Setenv("SCRAPER_TEST_JPEGTRAN", mode)
	t.Setenv("SCRAPER_TEST_JPEGTRAN_ARGS", argsFile)
	return executable, argsFile
}

func TestOrientationTagReadsBothByteOrders(t *testing.T) {
	plain := encodeJPEG(t, color.White)
	for _, order := range []byteOrder{binary.LittleEndian, binary.BigEndian} {
		tag, err := orientationTag(withOrientation(t, plain, order, 6))
		if err != nil || tag.value != 6 || tag.at < 0 || tag.order != binary.ByteOrder(order) {
			t.Fatalf("%v: got %+v, %v", order, tag, err)
		}
	}
	tag, err := orientationTag(plain)
	if err != nil || tag.value != 0 || tag.at != -1 {
		t.Fatalf("JPEG without EXIF: got %+v, %v", tag, err)
	}
	if _, err := orientationTag([]byte("\x89PNG")); err != errNotJPEG {
		t.Fatalf("expected errNotJPEG, got %v", err)
	}
}

func TestUprightJPEGRotatesAndResetsTag(t *testing.T) {
	jpegtran, argsFile := useFakeJpegtran(t, "copy")
	for value, op := range map[uint16]string{3: "-rotate 180", 6: "-rotate 90", 8: "-rotate 270", 5: "-transpose"} {
		file := filepath.Join(t.TempDir(), "photo.jpg")
		if err := os.WriteFile(file, withOrientation(t, encodeJPEG(t, color.White), binary.BigEndian, value), 0o600); err != nil {
			t.Fatal(err)
		}
		changed, err := uprightJPEG(context.Background(), jpegtran, file)
		if err != nil || !changed {
			t.Fatalf("orientation %d: changed %v, %v", value, changed, err)
		}
		args, _ := os.ReadFile(argsFile)
		if !strings.HasPrefix(string(args), "-copy all -perfect "+op+" -outfile ") {
			t.Fatalf("orientation %d: unexpected jpegtran arguments %q", value, args)
		}
		data, _ := os.ReadFile(file)
		if tag, err := orientationTag(data); err != nil || tag.value != 1 {
			t.Fatalf("orientation %d: tag after rotation %+v, %v", value, tag, err)
		}
		if err := validatePhoto(file); err != nil {
			t.Fatal(err)
		}
		leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(file), ".rotate-*"))
		if len(leftovers) != 0 {
			t.Fatalf("temporary files left: %v", leftovers)
		}
	}
}

func TestUprightJPEGLeavesUprightPhotos(t *testing.T) {
	// No jpegtran is needed, or run, for a photo that is already upright.
	for _, data := range [][]byte{
		encodeJPEG(t, color.White),
		withOrientation(t, encodeJPEG(t, color.White), binary.LittleEndian, 1),
	} {
		file := filepath.Join(t.TempDir(), "photo.jpg")
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		changed, err := uprightJPEG(context.Background(), "", file)
		if err != nil || changed {
			t.Fatalf("changed %v, %v", changed, err)
		}
	}
}

func TestUprightPhotoKeepsTagWhenRotationFails(t *testing.T) {
	jpegtran, _ := useFakeJpegtran(t, "fail")
	for name, tool := range map[string]string{"missing": "", "failing": jpegtran} {
		var warnings []string
		adb := &adbClient{jpegtran: tool, jpegtranChecked: true, report: func(event Event) {
			if event.Kind == "warning" {
				warnings = append(warnings, event.Message)
			}
		}}
		sideways := withOrientation(t, encodeJPEG(t, color.White), binary.LittleEndian, 6)
		for range 2 {
			file := filepath.Join(t.TempDir(), "photo.jpg")
			if err := os.WriteFile(file, sideways, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := uprightPhoto(context.Background(), adb, file); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			data, _ := os.ReadFile(file)
			if !bytes.Equal(data, sideways) {
				t.Fatalf("%s: photo changed although rotation failed", name)
			}
		}
		if len(warnings) != 1 {
			t.Fatalf("%s: expected one warning per run, got %v", name, warnings)
		}
	}
}

func TestStagePhotoSavesRecompressedCopyWhenChosen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		original := withOrientation(t, encodeJPEG(t, color.RGBA{R: 200, A: 255}), binary.LittleEndian, 6)
		recompressed := encodeJPEG(t, color.RGBA{G: 200, A: 255})
		picturesFile := path.Join(picturesDir, "7.png.jpg")
		appFile := path.Join(appDownloadDir, "7.png")
		files := map[string][]byte{picturesFile: recompressed, appFile: original}
		var pulled, removed []string
		adb := fakeDeviceFiles(t, files, &pulled, &removed)
		adb.photoSource = RecompressedPhotos
		adb.report = func(event Event) {
			if event.Kind == "warning" {
				t.Errorf("unexpected warning: %s", event.Message)
			}
		}

		staged, photo, err := stagePhoto(context.Background(), adb, t.TempDir(), "7.png.jpg")
		if err != nil {
			t.Fatal(err)
		}
		if len(pulled) != 1 || pulled[0] != picturesFile {
			t.Fatalf("expected only the Pictures copy pulled, got %v", pulled)
		}
		if data, _ := os.ReadFile(staged); !bytes.Equal(data, recompressed) {
			t.Fatal("staged photo is not the recompressed copy")
		}
		// The app copy is still cleaned up, so it does not pile up on the device.
		if err := adb.removeDownload(context.Background(), photo); err != nil {
			t.Fatal(err)
		}
		if len(removed) != 2 || removed[0] != appFile || removed[1] != picturesFile {
			t.Fatalf("expected both device copies removed, got %v", removed)
		}
	})
}
