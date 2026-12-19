package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"folio/internal/models"
)

// siteBuildStampKey records what the static site was last built from: the
// fingerprint of the site sources, the Turnstile site key and $SITE_URL.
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
			return nil // removed mid-walk or unreadable: skip, like a failed Stat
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

// backendBaseURL is where the site build fetches its data: $BACKEND_URL, or
// this server on $PORT (default 8080).
func backendBaseURL() string {
	if u := os.Getenv("BACKEND_URL"); u != "" {
		return strings.TrimRight(u, "/")
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	return "http://127.0.0.1:" + port
}

// waitForBackend polls base+"/up" until it answers 200 or timeout passes.
func waitForBackend(base string, timeout, interval time.Duration) bool {
	client := &http.Client{Timeout: interval + time.Second}
	deadline := time.Now().Add(timeout)
	for {
		if resp, err := client.Get(base + "/up"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return true
			}
		}
		if time.Now().Add(interval).After(deadline) {
			return false
		}
		time.Sleep(interval)
	}
}

// StartSiteRebuildCheck runs RebuildIfSiteChanged once at startup, with a
// stamp made of the site source fingerprint, the Turnstile site key and the
// host's $SITE_URL (all baked into the pages; see siteRebuildStamp). Skipped with FOLIO_SKIP_SCHEDULER, which the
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
	// The build fetches its data from this server, and the _data files fall
	// back to defaults on fetch errors: building before it listens would
	// "succeed" with empty content and record the stamp.
	base := backendBaseURL()
	if !waitForBackend(base, 30*time.Second, 250*time.Millisecond) {
		log.Printf("[site rebuild] skipping startup check, %s/up did not answer within 30s", base)
		return
	}
	err = RebuildIfSiteChanged(context.Background(), repo, siteRebuildStamp(fp, turnstileSiteKey, hostSiteURL()),
		func() error {
			log.Printf("[site rebuild] site sources, Turnstile key or SITE_URL changed since the last build, rebuilding")
			return <-triggerSiteRebuild()
		})
	if err != nil {
		log.Printf("[site rebuild] startup rebuild: %v", err)
	}
}
