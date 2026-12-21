package handlers

import (
	"sync"
	"testing"

	"folio/internal/builds"
)

func TestTriggerSiteRebuildInstallsDefaultManager(t *testing.T) {
	builds.SetDefault(nil)
	installDefaultBuilds = sync.Once{}
	t.Setenv("SITE_BUILD_SCRIPT", "/nonexistent/build.sh")
	ch := triggerSiteRebuild()
	if ch == nil {
		t.Fatal("nil channel")
	}
	<-ch
	if builds.Default() == nil {
		t.Fatal("default manager not installed")
	}
}
