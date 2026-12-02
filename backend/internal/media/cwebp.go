package media

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// CWebP is the production WebPEncoder: it writes img to a temporary PNG and
// converts it with the `cwebp` binary. It returns ErrWebPUnavailable when
// cwebp is not installed.
func CWebP(img image.Image, dstPath string, quality int) error {
	if _, err := exec.LookPath("cwebp"); err != nil {
		return ErrWebPUnavailable
	}
	dir := filepath.Dir(dstPath)

	in, err := os.CreateTemp(dir, "folio-variant-*.png")
	if err != nil {
		return fmt.Errorf("create cwebp input: %w", err)
	}
	inPath := in.Name()
	defer os.Remove(inPath)
	if err := png.Encode(in, img); err != nil {
		in.Close()
		return fmt.Errorf("write cwebp input: %w", err)
	}
	if err := in.Close(); err != nil {
		return fmt.Errorf("close cwebp input: %w", err)
	}

	out, err := os.CreateTemp(dir, "folio-variant-*.webp")
	if err != nil {
		return fmt.Errorf("create cwebp output: %w", err)
	}
	outPath := out.Name()
	defer os.Remove(outPath)
	out.Close()

	cmd := exec.Command("cwebp", "-quiet", "-q", strconv.Itoa(quality), "-metadata", "none", inPath, "-o", outPath)
	if output, err := cmd.CombinedOutput(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return ErrWebPUnavailable
		}
		return fmt.Errorf("cwebp: %w: %s", err, strings.TrimSpace(string(output)))
	}
	if err := os.Chmod(outPath, 0644); err != nil {
		return fmt.Errorf("chmod webp: %w", err)
	}
	return os.Rename(outPath, dstPath)
}
