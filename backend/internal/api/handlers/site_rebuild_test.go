package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRebuildIfSiteChanged(t *testing.T) {
	_, repo, _, _ := newSchedulerTest(t, schedNow) // in-memory repo
	ctx := context.Background()
	calls := 0
	var rebuildErr error
	rebuild := func() error { calls++; return rebuildErr }
	run := func(stamp string) {
		t.Helper()
		if err := RebuildIfSiteChanged(ctx, repo, stamp, rebuild); err != nil && rebuildErr == nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	run("src1|") // no record (fresh install or upgrade): the HTML may be stale
	if calls != 1 {
		t.Fatalf("calls = %d with no stamp, want 1", calls)
	}
	run("src1|") // unchanged
	if calls != 1 {
		t.Fatalf("calls = %d with unchanged stamp, want 1", calls)
	}
	run("src1|0xA") // Turnstile key changed
	if calls != 2 {
		t.Fatalf("calls = %d after key change, want 2", calls)
	}
	rebuildErr = errors.New("build failed")
	run("src2|0xA") // sources changed, but the build fails: try again next boot
	rebuildErr = nil
	run("src2|0xA")
	if calls != 4 {
		t.Fatalf("calls = %d, want 4 (failed build retried)", calls)
	}
	run("src2|0xA")
	if calls != 4 {
		t.Fatalf("calls = %d after successful retry, want 4", calls)
	}
}

func writeSiteFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fingerprint(t *testing.T, root string) string {
	t.Helper()
	fp, err := SiteSourceFingerprint(root)
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	return fp
}

func TestSiteSourceFingerprint(t *testing.T) {
	root := t.TempDir()
	writeSiteFile(t, root, "build.sh", "#!/bin/sh\n")
	writeSiteFile(t, root, "eleventy.config.js", "export default {}\n")
	writeSiteFile(t, root, "src/index.njk", "<h1>home</h1>\n")
	writeSiteFile(t, root, "src/site-assets/forms.js", "// forms\n")
	writeSiteFile(t, root, "src/site-assets/tailwind.css", "a{}")

	base := fingerprint(t, root)
	if again := fingerprint(t, root); again != base {
		t.Fatalf("fingerprint not stable: %s vs %s", base, again)
	}

	// Build outputs and dependencies don't count.
	writeSiteFile(t, root, "node_modules/x/index.js", "x")
	writeSiteFile(t, root, "dist/index.html", "<html>")
	writeSiteFile(t, root, ".cache/eleventy-fetch-x", "cached")
	writeSiteFile(t, root, "src/site-assets/tailwind.css", "b{}")
	if got := fingerprint(t, root); got != base {
		t.Fatalf("ignored paths changed the fingerprint")
	}

	// A template change does.
	writeSiteFile(t, root, "src/index.njk", "<h1>home</h1>\n<!-- x -->\n")
	changed := fingerprint(t, root)
	if changed == base {
		t.Fatalf("template change did not change the fingerprint")
	}
	writeSiteFile(t, root, "src/index.njk", "<h1>home</h1>\n")
	if got := fingerprint(t, root); got != base {
		t.Fatalf("reverting the template did not restore the fingerprint")
	}

	// So does a user-theme override and a new script.
	writeSiteFile(t, root, "src/user-theme/footer.njk", "<footer>")
	withTheme := fingerprint(t, root)
	if withTheme == base {
		t.Fatalf("user-theme file did not change the fingerprint")
	}
	writeSiteFile(t, root, "src/site-assets/shop.js", "// shop")
	if got := fingerprint(t, root); got == withTheme {
		t.Fatalf("new asset did not change the fingerprint")
	}

	// Moving content between files changes it too (paths are hashed).
	a, b := t.TempDir(), t.TempDir()
	writeSiteFile(t, a, "x.njk", "ab")
	writeSiteFile(t, b, "xa.njk", "b")
	if fingerprint(t, a) == fingerprint(t, b) {
		t.Fatalf("path/content boundary is ambiguous")
	}
}

func TestSiteSourceFingerprintMissingDir(t *testing.T) {
	if _, err := SiteSourceFingerprint(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatalf("want an error for a missing directory")
	}
}

func TestSiteBuildScriptPath(t *testing.T) {
	t.Setenv("SITE_BUILD_SCRIPT", "")
	if got, want := siteBuildScript(), filepath.Join("..", "site", "build.sh"); got != want {
		t.Errorf("default = %q, want %q", got, want)
	}
	t.Setenv("SITE_BUILD_SCRIPT", "/app/site/build.sh")
	if got := siteBuildScript(); got != "/app/site/build.sh" {
		t.Errorf("env = %q", got)
	}
}

func TestWaitForBackend(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/up" {
			t.Errorf("path = %q, want /up", r.URL.Path)
		}
		hits++
		if hits < 3 { // not ready yet
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	if !waitForBackend(srv.URL, time.Second, 5*time.Millisecond) {
		t.Fatalf("waitForBackend = false, want true once /up answers 200")
	}
	if hits != 3 {
		t.Errorf("hits = %d, want 3", hits)
	}

	down := httptest.NewServer(http.NotFoundHandler())
	url := down.URL
	down.Close() // nothing listens any more
	start := time.Now()
	if waitForBackend(url, 50*time.Millisecond, 5*time.Millisecond) {
		t.Fatalf("waitForBackend = true for a dead backend")
	}
	if time.Since(start) > time.Second {
		t.Errorf("waitForBackend overran its timeout")
	}
}

func TestBackendBaseURL(t *testing.T) {
	t.Setenv("BACKEND_URL", "")
	t.Setenv("PORT", "")
	if got := backendBaseURL(); got != "http://127.0.0.1:8080" {
		t.Errorf("default = %q", got)
	}
	t.Setenv("PORT", "18480")
	if got := backendBaseURL(); got != "http://127.0.0.1:18480" {
		t.Errorf("PORT = %q", got)
	}
	t.Setenv("BACKEND_URL", "http://localhost:8082/")
	if got := backendBaseURL(); got != "http://localhost:8082" {
		t.Errorf("BACKEND_URL = %q", got)
	}
}

// A file that can't be opened (e.g. removed mid-walk, or unreadable) is
// skipped instead of failing the whole check.
func TestSiteSourceFingerprintSkipsUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read anything")
	}
	root := t.TempDir()
	writeSiteFile(t, root, "src/index.njk", "<h1>home</h1>\n")
	base := fingerprint(t, root)
	writeSiteFile(t, root, "src/secret.njk", "x")
	if err := os.Chmod(filepath.Join(root, "src", "secret.njk"), 0); err != nil {
		t.Fatal(err)
	}
	if got := fingerprint(t, root); got != base {
		t.Errorf("unreadable file changed the fingerprint")
	}
}
