package media

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
)

func writePNG(t *testing.T, dir, name string, w, h int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.NRGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0644); err != nil {
		t.Fatalf("write png: %v", err)
	}
}

// recordingWebP is a fake WebPEncoder that records the image it received
// and writes a WebP-like marker file.
type recordingWebP struct{ got image.Rectangle }

func (r *recordingWebP) encode(img image.Image, dstPath string, _ int) error {
	r.got = img.Bounds()
	return os.WriteFile(dstPath, []byte("RIFF\x00\x00\x00\x00WEBP"), 0644)
}

func decodeFile(t *testing.T, path string) (image.Image, string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	img, format, err := image.Decode(f)
	if err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return img, format
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func TestProcess_LargePNG(t *testing.T) {
	dir := t.TempDir()
	writePNG(t, dir, "abc.png", 2400, 1200)
	enc := &recordingWebP{}

	res, err := Process(dir, "abc.png", enc.encode)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if res.Width != 2400 || res.Height != 1200 {
		t.Fatalf("dimensions = %dx%d, want 2400x1200", res.Width, res.Height)
	}
	if res.ThumbFilename != "abc-thumb.webp" || res.OGFilename != "abc-og.jpg" {
		t.Fatalf("variants = %+v", res)
	}
	if enc.got.Dx() != 600 || enc.got.Dy() != 300 {
		t.Fatalf("thumbnail bounds = %v, want 600x300", enc.got)
	}
	og, format := decodeFile(t, filepath.Join(dir, res.OGFilename))
	if format != "jpeg" || og.Bounds().Dx() != 1200 || og.Bounds().Dy() != 630 {
		t.Fatalf("og = %s %v, want jpeg 1200x630", format, og.Bounds())
	}
}

func TestProcess_SmallImageNotUpscaled(t *testing.T) {
	dir := t.TempDir()
	writePNG(t, dir, "small.png", 300, 200)
	enc := &recordingWebP{}

	res, err := Process(dir, "small.png", enc.encode)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if enc.got.Dx() != 300 || enc.got.Dy() != 200 {
		t.Fatalf("thumbnail bounds = %v, want 300x200", enc.got)
	}
	og, _ := decodeFile(t, filepath.Join(dir, res.OGFilename))
	if og.Bounds().Dx() != 1200 || og.Bounds().Dy() != 630 {
		t.Fatalf("og bounds = %v, want 1200x630", og.Bounds())
	}
}

func TestProcess_WebPUnavailableFallsBackToJPEG(t *testing.T) {
	dir := t.TempDir()
	writePNG(t, dir, "p.png", 1200, 800)
	unavailable := func(image.Image, string, int) error { return ErrWebPUnavailable }

	res, err := Process(dir, "p.png", unavailable)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if res.ThumbFilename != "p-thumb.jpg" {
		t.Fatalf("thumb = %q, want p-thumb.jpg", res.ThumbFilename)
	}
	thumb, format := decodeFile(t, filepath.Join(dir, res.ThumbFilename))
	if format != "jpeg" || thumb.Bounds().Dx() != 600 || thumb.Bounds().Dy() != 400 {
		t.Fatalf("thumb = %s %v, want jpeg 600x400", format, thumb.Bounds())
	}
	if res.OGFilename != "p-og.jpg" {
		t.Fatalf("og = %q", res.OGFilename)
	}
}

func TestProcess_GIFDimensionsOnly(t *testing.T) {
	dir := t.TempDir()
	img := image.NewPaletted(image.Rect(0, 0, 40, 30), color.Palette{color.Black, color.White})
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "g.gif"), buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}

	res, err := Process(dir, "g.gif", (&recordingWebP{}).encode)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if res != (Result{Width: 40, Height: 30}) {
		t.Fatalf("result = %+v, want dimensions only", res)
	}
	if names := dirNames(t, dir); len(names) != 1 {
		t.Fatalf("dir = %v, want only g.gif", names)
	}
}

func TestProcess_NonImage(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "n.txt"), []byte("plain text"), 0644); err != nil {
		t.Fatal(err)
	}
	res, err := Process(dir, "n.txt", (&recordingWebP{}).encode)
	if err != nil || res != (Result{}) {
		t.Fatalf("Process = %+v, %v; want zero result, nil", res, err)
	}
	if names := dirNames(t, dir); len(names) != 1 {
		t.Fatalf("dir = %v, want only n.txt", names)
	}
}

func TestProcess_EncoderFailureCleansUp(t *testing.T) {
	dir := t.TempDir()
	writePNG(t, dir, "f.png", 1000, 500)
	boom := errors.New("boom")
	failing := func(_ image.Image, dstPath string, _ int) error {
		_ = os.WriteFile(dstPath, []byte("partial"), 0644)
		return boom
	}

	res, err := Process(dir, "f.png", failing)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if res.Width != 1000 || res.Height != 500 || res.ThumbFilename != "" || res.OGFilename != "" {
		t.Fatalf("result = %+v, want dimensions without variants", res)
	}
	if names := dirNames(t, dir); len(names) != 1 || names[0] != "f.png" {
		t.Fatalf("dir = %v, want only f.png", names)
	}
}

func TestProcess_JPEGSource(t *testing.T) {
	dir := t.TempDir()
	img := image.NewRGBA(image.Rect(0, 0, 800, 1600))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "j.jpg"), buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	enc := &recordingWebP{}
	res, err := Process(dir, "j.jpg", enc.encode)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if res.Width != 800 || res.Height != 1600 || enc.got.Dx() != 600 || enc.got.Dy() != 1200 {
		t.Fatalf("res %+v thumb %v", res, enc.got)
	}
}

func TestNeedsProcessing(t *testing.T) {
	tests := []struct {
		mime      string
		width     int
		thumb, og string
		want      bool
	}{
		{"image/gif", 40, "", "", false},
		{"image/gif", 0, "", "", true},
		{"image/png", 100, "t", "o", false},
		{"image/png", 100, "t", "", true},
		{"image/webp", 0, "t", "o", true},
		{"text/plain", 0, "", "", false},
		{"image/svg+xml", 0, "", "", false},
	}
	for _, tt := range tests {
		if got := NeedsProcessing(tt.mime, tt.width, tt.thumb, tt.og); got != tt.want {
			t.Errorf("NeedsProcessing(%q, %d, %q, %q) = %v, want %v", tt.mime, tt.width, tt.thumb, tt.og, got, tt.want)
		}
	}
}

func TestRemoveFiles_IgnoresMissing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep-gone.jpg"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	RemoveFiles(dir, "keep-gone.jpg", "missing.jpg", "")
	if names := dirNames(t, dir); len(names) != 0 {
		t.Fatalf("dir = %v, want empty", names)
	}
}

func TestRemoveFiles_StaysInsideUploadDir(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "uploads")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(parent, "secret.txt")
	if err := os.WriteFile(outside, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	RemoveFiles(dir, "../secret.txt")
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("file outside upload dir was removed: %v", err)
	}
}

func TestCWebP(t *testing.T) {
	if _, err := exec.LookPath("cwebp"); err != nil {
		t.Skip("cwebp is not installed")
	}
	dst := filepath.Join(t.TempDir(), "out.webp")
	if err := CWebP(image.NewNRGBA(image.Rect(0, 0, 10, 10)), dst, ThumbWebPQuality); err != nil {
		t.Fatalf("CWebP: %v", err)
	}
	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		t.Fatal("output is not WebP")
	}
	info, _ := os.Stat(dst)
	if info.Mode().Perm() != 0644 {
		t.Fatalf("mode = %o, want 644", info.Mode().Perm())
	}
}

func TestProcess_OverPixelLimitRecordsDimensionsOnly(t *testing.T) {
	old := MaxVariantPixels
	MaxVariantPixels = 1000
	t.Cleanup(func() { MaxVariantPixels = old })

	dir := t.TempDir()
	writePNG(t, dir, "big.png", 50, 50) // 2500 px > limit
	called := false
	enc := func(image.Image, string, int) error { called = true; return nil }

	res, err := Process(dir, "big.png", enc)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if res != (Result{Width: 50, Height: 50}) || called {
		t.Fatalf("result = %+v, encoder called = %v; want dimensions only", res, called)
	}
	if names := dirNames(t, dir); len(names) != 1 {
		t.Fatalf("dir = %v, want only big.png", names)
	}
}

// jpegWithOrientation encodes a w×h JPEG whose left half is red and right half
// blue, then inserts an EXIF APP1 segment carrying the given orientation.
func jpegWithOrientation(t *testing.T, w, h int, orientation uint16) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{R: 255, A: 255}
			if x >= w/2 {
				c = color.RGBA{B: 255, A: 255}
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	// Big-endian TIFF with one IFD0 entry: Orientation (0x0112), SHORT, count 1.
	tiff := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1,
		0x01, 0x12, 0, 3, 0, 0, 0, 1, byte(orientation >> 8), byte(orientation), 0, 0,
		0, 0, 0, 0}
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := []byte{0xFF, 0xE1, byte((len(payload) + 2) >> 8), byte(len(payload) + 2)}
	seg = append(seg, payload...)
	data := buf.Bytes()
	out := append([]byte{}, data[:2]...) // SOI
	out = append(out, seg...)
	return append(out, data[2:]...)
}

func TestProcess_AppliesEXIFOrientation(t *testing.T) {
	dir := t.TempDir()
	// Stored landscape 200×100, Orientation=6 (rotate 90° clockwise to display).
	if err := os.WriteFile(filepath.Join(dir, "phone.jpg"), jpegWithOrientation(t, 200, 100, 6), 0644); err != nil {
		t.Fatal(err)
	}
	var thumb image.Image
	enc := func(img image.Image, dst string, _ int) error {
		thumb = img
		return os.WriteFile(dst, []byte("RIFF\x00\x00\x00\x00WEBP"), 0644)
	}

	res, err := Process(dir, "phone.jpg", enc)
	if err != nil {
		t.Fatalf("Process: %v", err)
	}
	if res.Width != 100 || res.Height != 200 {
		t.Fatalf("dimensions = %dx%d, want displayed 100x200", res.Width, res.Height)
	}
	if thumb.Bounds().Dx() != 100 || thumb.Bounds().Dy() != 200 {
		t.Fatalf("thumbnail bounds = %v, want 100x200", thumb.Bounds())
	}
	// Rotating 90° clockwise puts the stored left (red) half on top.
	r, _, b, _ := thumb.At(50, 20).RGBA()
	if r < b {
		t.Fatalf("top of thumbnail is not red (r=%d b=%d): orientation not applied", r, b)
	}
}

func TestEXIFOrientation_NoEXIF(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	if got := exifOrientation(buf.Bytes()); got != 1 {
		t.Fatalf("orientation = %d, want 1", got)
	}
}
