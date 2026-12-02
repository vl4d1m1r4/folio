// Package media generates derived image files (thumbnails, social preview
// images) for uploads and records their dimensions.
package media

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	ThumbWidth       = 600
	OGWidth          = 1200
	OGHeight         = 630
	ThumbJPEGQuality = 82
	ThumbWebPQuality = 82
	OGJPEGQuality    = 85
)

// ErrWebPUnavailable is returned by a WebPEncoder when no WebP encoder can be run.
var ErrWebPUnavailable = errors.New("webp encoder unavailable")

// WebPEncoder writes img as WebP to dstPath, or returns ErrWebPUnavailable.
type WebPEncoder func(img image.Image, dstPath string, quality int) error

// Result describes a processed media file. Zero values mean "not applicable".
type Result struct {
	Width, Height int
	ThumbFilename string
	OGFilename    string
}

// rasterTypes are the content types whose dimensions are recorded.
var rasterTypes = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/webp": true, "image/gif": true,
}

// variantTypes are the content types that get a thumbnail and a social image.
var variantTypes = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/webp": true,
}

// NeedsProcessing reports whether the backfill should (re)process a media row.
func NeedsProcessing(mimeType string, width int, thumb, og string) bool {
	mimeType = strings.TrimSpace(strings.SplitN(mimeType, ";", 2)[0])
	if !rasterTypes[mimeType] {
		return false
	}
	if width == 0 {
		return true
	}
	return variantTypes[mimeType] && (thumb == "" || og == "")
}

// Process reads uploadDir/filename and records its dimensions. For JPEG/PNG/WebP
// it also writes the thumbnail and the social preview image next to it. Non-images
// and SVG yield a zero Result and nil. When variant generation fails it returns a
// Result with Width/Height still set plus the error, leaving no partial variants.
func Process(uploadDir, filename string, enc WebPEncoder) (Result, error) {
	filename = filepath.Base(filename)
	path := filepath.Join(uploadDir, filename)
	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, fmt.Errorf("read %s: %w", filename, err)
	}

	contentType := http.DetectContentType(data)
	if !rasterTypes[contentType] {
		return Result{}, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return Result{}, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return Result{}, fmt.Errorf("decode %s: %w", filename, err)
	}
	res := Result{Width: cfg.Width, Height: cfg.Height}
	if !variantTypes[contentType] {
		return res, nil
	}

	if _, err := f.Seek(0, 0); err != nil {
		return res, err
	}
	src, _, err := image.Decode(f)
	if err != nil {
		return res, fmt.Errorf("decode %s: %w", filename, err)
	}

	base := strings.TrimSuffix(filename, filepath.Ext(filename))
	var written []string
	fail := func(err error) (Result, error) {
		RemoveFiles(uploadDir, written...)
		return Result{Width: res.Width, Height: res.Height}, err
	}

	thumbName, err := writeThumbnail(src, uploadDir, base, enc)
	if thumbName != "" {
		written = append(written, thumbName)
	}
	if err != nil {
		return fail(err)
	}

	ogName := base + "-og.jpg"
	written = append(written, ogName)
	if err := writeJPEG(coverCrop(src, OGWidth, OGHeight), filepath.Join(uploadDir, ogName), OGJPEGQuality); err != nil {
		return fail(err)
	}

	res.ThumbFilename = thumbName
	res.OGFilename = ogName
	return res, nil
}

// writeThumbnail writes a ThumbWidth-wide (never upscaled) thumbnail as WebP,
// falling back to JPEG when enc is nil or reports ErrWebPUnavailable. It returns
// the name of any file it may have written, even on error, so callers can clean up.
func writeThumbnail(src image.Image, uploadDir, base string, enc WebPEncoder) (string, error) {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > ThumbWidth {
		h = max(1, (h*ThumbWidth+w/2)/w)
		w = ThumbWidth
	}
	thumb := resize(src, w, h)

	if enc != nil {
		name := base + "-thumb.webp"
		err := enc(thumb, filepath.Join(uploadDir, name), ThumbWebPQuality)
		if err == nil {
			return name, nil
		}
		if !errors.Is(err, ErrWebPUnavailable) {
			return name, fmt.Errorf("encode thumbnail: %w", err)
		}
		_ = os.Remove(filepath.Join(uploadDir, name))
	}

	name := base + "-thumb.jpg"
	if err := writeJPEG(thumb, filepath.Join(uploadDir, name), ThumbJPEGQuality); err != nil {
		return name, err
	}
	return name, nil
}

func resize(src image.Image, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	// White background so transparent PNGs don't turn black in JPEG output.
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	return dst
}

// coverCrop scales src to cover w×h and center-crops it.
func coverCrop(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	// Source rectangle with the target aspect ratio, centered.
	cropW, cropH := sw, sw*h/w
	if cropH > sh {
		cropW, cropH = sh*w/h, sh
	}
	x0 := b.Min.X + (sw-cropW)/2
	y0 := b.Min.Y + (sh-cropH)/2
	srcRect := image.Rect(x0, y0, x0+cropW, y0+cropH)

	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, srcRect, draw.Over, nil)
	return dst
}

func writeJPEG(img image.Image, path string, quality int) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return fmt.Errorf("create %s: %w", filepath.Base(path), err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: quality}); err != nil {
		f.Close()
		return fmt.Errorf("encode %s: %w", filepath.Base(path), err)
	}
	return f.Close()
}

// RemoveFiles deletes each non-empty name (reduced to its base name) from
// uploadDir. Missing files are ignored; other errors are logged.
func RemoveFiles(uploadDir string, names ...string) {
	for _, name := range names {
		if name == "" {
			continue
		}
		base := filepath.Base(name)
		if base == "." || base == ".." || base == string(filepath.Separator) {
			continue
		}
		if err := os.Remove(filepath.Join(uploadDir, base)); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("[media] remove %s: %v", base, err)
		}
	}
}
