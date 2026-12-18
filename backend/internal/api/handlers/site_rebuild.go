package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"folio/internal/models"
)

// siteBuildStampKey records what the static site was last built from: the
// fingerprint of the site sources plus the Turnstile site key.
const siteBuildStampKey = "site_build_stamp"

// siteSourceSkip lists paths (relative to the site dir, slash-separated) that
// are dependencies or build outputs, not sources: hashing them would make the
// stamp change on every build.
var siteSourceSkip = map[string]bool{
	"node_modules":                 true,
	"dist":                         true,
	".cache":                       true,
	"src/site-assets/tailwind.css": true, // written by `npm run build:css`
}

// SiteSourceFingerprint hashes the relative paths and contents of the site
// source tree under dir, walked in sorted order. Templates, scripts, styles,
// config and src/user-theme/ overrides all count; dependencies and build
// outputs don't.
func SiteSourceFingerprint(dir string) (string, error) {
	h := sha256.New()
	writeField := func(b []byte) {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(b)))
		h.Write(n[:])
		h.Write(b)
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if siteSourceSkip[rel] {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := os.Stat(path) // follows symlinks
		if err != nil || !info.Mode().IsRegular() {
			return nil // dangling link, link to a dir, socket, ...
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		writeField([]byte(rel))
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(info.Size()))
		h.Write(size[:])
		_, err = io.Copy(h, f)
		return err
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// RebuildIfSiteChanged rebuilds the site when stamp differs from the one the
// current HTML was built with. A missing record counts as different: after an
// upgrade the pages and scripts on the volume come from the previous image.
// A failed build leaves the record unchanged, so the next start tries again.
func RebuildIfSiteChanged(ctx context.Context, repo *models.Repository, stamp string, rebuild func() error) error {
	built, found, err := repo.GetSchedulerState(ctx, siteBuildStampKey)
	if err != nil {
		return err
	}
	if found && built == stamp {
		return nil
	}
	if err := rebuild(); err != nil {
		return err
	}
	return repo.SetSchedulerState(ctx, siteBuildStampKey, stamp)
}

// StartSiteRebuildCheck runs RebuildIfSiteChanged once at startup, with a
// stamp made of the site source fingerprint and the Turnstile site key (which
// is baked into the pages). Skipped with FOLIO_SKIP_SCHEDULER, which the
// first-boot server in entrypoint.sh sets while it builds the site itself.
// If the site sources can't be read the check is skipped, rather than
// rebuilding on every start.
func StartSiteRebuildCheck(repo *models.Repository, turnstileSiteKey string) {
	if os.Getenv("FOLIO_SKIP_SCHEDULER") != "" {
		return
	}
	dir := filepath.Dir(siteBuildScript())
	fp, err := SiteSourceFingerprint(dir)
	if err != nil {
		log.Printf("[site rebuild] skipping startup check, can't read site sources in %s: %v", dir, err)
		return
	}
	err = RebuildIfSiteChanged(context.Background(), repo, fp+"|"+turnstileSiteKey,
		func() error {
			log.Printf("[site rebuild] site sources or Turnstile key changed since the last build, rebuilding")
			return <-triggerSiteRebuild()
		})
	if err != nil {
		log.Printf("[site rebuild] startup rebuild: %v", err)
	}
}
