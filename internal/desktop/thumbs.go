//go:build desktop || bindings

package desktop

import (
	"bytes"
	"container/list"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // decode saved GIF photos
	"image/jpeg"
	_ "image/png" // decode saved PNG photos
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Saved photos are served to the window over the asset server instead of as
// base64 data URLs through the bridge: /thumb returns a small cached JPEG for
// lists, and /photo streams the original for the photo viewer.
const (
	thumbPath         = "/thumb"
	photoPath         = "/photo"
	defaultThumbWidth = 320
	maxThumbWidth     = 960
	// The stocktake shows a month or two of small thumbnails at once, at a few
	// kilobytes each, beside the larger ones of the day details.
	thumbCacheEntries = 1200
	thumbQuality      = 82
)

// Decoding a photo takes a moment and a lot of memory, so only a few run at
// once, on at most half the processor so that an emulator beside it keeps up.
var thumbDecoders = min(6, max(2, runtime.NumCPU()/2))

type thumbKey struct {
	path  string
	mod   time.Time
	size  int64
	width int
}

// thumbCache keeps the most recently used thumbnails, so scrolling back and
// forth through a folder does not decode its photos again.
type thumbCache struct {
	mu      sync.Mutex
	order   *list.List
	entries map[thumbKey]*list.Element
	limit   int
	decode  chan struct{}
}

type thumbEntry struct {
	key  thumbKey
	data []byte
}

func newThumbCache(limit int) *thumbCache {
	return &thumbCache{order: list.New(), entries: map[thumbKey]*list.Element{}, limit: limit, decode: make(chan struct{}, thumbDecoders)}
}

func (c *thumbCache) get(key thumbKey) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(element)
	return element.Value.(*thumbEntry).data, true
}

func (c *thumbCache) put(key thumbKey, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.entries[key]; ok {
		element.Value.(*thumbEntry).data = data
		c.order.MoveToFront(element)
		return
	}
	c.entries[key] = c.order.PushFront(&thumbEntry{key: key, data: data})
	for c.order.Len() > c.limit {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		delete(c.entries, oldest.Value.(*thumbEntry).key)
	}
}

// thumbnail returns a JPEG of the photo at full, at most width pixels wide. It
// gives up its place in the queue when ctx ends, so photos scrolled past do not
// hold up the ones on screen. With a store, the thumbnail is read from it when
// it can be and kept there.
func (c *thumbCache) thumbnail(ctx context.Context, full string, width int, store *thumbStore) ([]byte, error) {
	info, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	if info.Size() > maxPreviewBytes {
		return nil, errors.New("photo is too large to preview")
	}
	key := thumbKey{path: full, mod: info.ModTime(), size: info.Size(), width: width}
	if store != nil {
		if data, ok := store.get(key); ok {
			c.put(key, data)
			return data, nil
		}
	}
	if data, ok := c.get(key); ok {
		if store != nil {
			store.put(key, data)
		}
		return data, nil
	}
	select {
	case c.decode <- struct{}{}:
		defer func() { <-c.decode }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	// The same photo may have been decoded for another request in the meantime.
	if data, ok := c.get(key); ok {
		return data, nil
	}
	file, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(file)
	file.Close()
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", filepath.Base(full), err)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, shrink(img, width), &jpeg.Options{Quality: thumbQuality}); err != nil {
		return nil, err
	}
	c.put(key, out.Bytes())
	if store != nil {
		store.put(key, out.Bytes())
	}
	return out.Bytes(), nil
}

// shrink scales img down to at most width pixels wide by averaging the
// source pixels behind each output pixel. Smaller images are kept as they
// are.
func shrink(img image.Image, width int) image.Image {
	bounds := img.Bounds()
	sw, sh := bounds.Dx(), bounds.Dy()
	if sw <= width || sw == 0 || sh == 0 {
		return img
	}
	dw := width
	dh := max(1, sh*dw/sw)
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	// Camera JPEGs decode to YCbCr. Averaging its planes and converting once per
	// output pixel is several times quicker than converting every sample.
	ycc, _ := img.(*image.YCbCr)
	for y := 0; y < dh; y++ {
		y0 := bounds.Min.Y + y*sh/dh
		y1 := max(y0+1, bounds.Min.Y+(y+1)*sh/dh)
		for x := 0; x < dw; x++ {
			x0 := bounds.Min.X + x*sw/dw
			x1 := max(x0+1, bounds.Min.X+(x+1)*sw/dw)
			// Sample at most a 4x4 grid of the block: enough for a
			// thumbnail, and far quicker than every pixel of a large photo.
			stepX, stepY := max(1, (x1-x0)/4), max(1, (y1-y0)/4)
			if ycc != nil {
				var luma, cb, cr, n int
				for sy := y0; sy < y1; sy += stepY {
					for sx := x0; sx < x1; sx += stepX {
						c := ycc.COffset(sx, sy)
						luma, cb, cr, n = luma+int(ycc.Y[ycc.YOffset(sx, sy)]), cb+int(ycc.Cb[c]), cr+int(ycc.Cr[c]), n+1
					}
				}
				r, g, b := color.YCbCrToRGB(uint8(luma/n), uint8(cb/n), uint8(cr/n))
				dst.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
				continue
			}
			var r, g, b, n uint64
			for sy := y0; sy < y1; sy += stepY {
				for sx := x0; sx < x1; sx += stepX {
					cr, cg, cb, _ := img.At(sx, sy).RGBA()
					r, g, b, n = r+uint64(cr), g+uint64(cg), b+uint64(cb), n+1
				}
			}
			dst.SetRGBA(x, y, color.RGBA{R: uint8(r / n >> 8), G: uint8(g / n >> 8), B: uint8(b / n >> 8), A: 255})
		}
	}
	return dst
}

// photoHandler serves /thumb and /photo for files inside a save folder:
// ?folder=<save folder>&path=<path inside it>[&w=<width>][&keep=1]. keep marks a
// thumbnail of the stocktake, which may be stored on disk.
func (a *App) photoHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path != thumbPath && r.URL.Path != photoPath {
			http.NotFound(w, r)
			return
		}
		query := r.URL.Query()
		full, err := resolveInFolder(query.Get("folder"), query.Get("path"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		mimeType, ok := previewMimeType(filepath.Ext(full))
		if !ok {
			http.Error(w, "not a photo", http.StatusBadRequest)
			return
		}
		w.Header().Set("Cache-Control", "private, max-age=3600")
		if r.URL.Path == photoPath {
			file, err := os.Open(full)
			if err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			defer file.Close()
			info, err := file.Stat()
			if err != nil || !info.Mode().IsRegular() {
				http.Error(w, "not a regular file", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", mimeType)
			http.ServeContent(w, r, info.Name(), info.ModTime(), file)
			return
		}
		width := defaultThumbWidth
		if raw := strings.TrimSpace(query.Get("w")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				width = min(parsed, maxThumbWidth)
			}
		}
		var store *thumbStore
		if query.Get("keep") != "" {
			// Without a store the thumbnail is only made again next time.
			store, _ = a.thumbnailStore()
		}
		data, err := a.thumbnails().thumbnail(r.Context(), full, width, store)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		// The cache here is quick, and a copy in the window's own cache would stay
		// after the stored ones are deleted.
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})
}
