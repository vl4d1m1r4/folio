package mcpserver

import (
	"context"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"folio/internal/actor"
	"folio/internal/builds"
	"folio/internal/services"
	"folio/internal/siteurl"
)

const (
	defaultWaitSeconds = 120
	maxWaitSeconds     = 300
)

func addBuildTools(s *mcp.Server, d Deps, scopes actor.ScopeSet) {
	addTool(s, scopes, "", &mcp.Tool{
		Name:        "get_build_status",
		Description: "The latest site build (running or finished) and the build queued after it, if any. Builds are coalesced: at most one runs and one waits.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ struct{}) (buildStatusOut, error) { return buildStatus(d) })

	addTool(s, scopes, "", &mcp.Tool{
		Name:        "wait_for_build",
		Description: "Wait until a build (the build_id a write returned) finishes, up to timeout_s seconds (default 120, at most 300). Returns its status, the site URL and, for a failed build, the end of its log. Call it before checking the live site.",
		Annotations: readOnly,
	}, func(ctx context.Context, in waitIn) (waitOut, error) { return waitForBuild(ctx, d, in) })
}

func builder(d Deps) (*builds.Manager, error) {
	m := d.buildManager()
	if m == nil {
		return nil, services.Unavailable("builds_unavailable", "site builds are not available on this server")
	}
	return m, nil
}

type buildStatusOut struct {
	Latest *builds.Build `json:"latest,omitempty"`
	Queued *builds.Build `json:"queued,omitempty"`
}

func buildStatus(d Deps) (buildStatusOut, error) {
	m, err := builder(d)
	if err != nil {
		return buildStatusOut{}, err
	}
	var out buildStatusOut
	b, ok := m.Latest()
	if !ok {
		return out, nil
	}
	if b.Status == builds.Queued {
		out.Queued = &b
		// Build IDs are sequential and only one build waits, so the build
		// before a queued one is the running one.
		if prev, ok := m.Get(b.ID - 1); ok {
			out.Latest = &prev
		}
		return out, nil
	}
	out.Latest = &b
	return out, nil
}

type waitIn struct {
	BuildID  int64 `json:"build_id" jsonschema:"The build_id a write returned"`
	TimeoutS int   `json:"timeout_s,omitempty" jsonschema:"Seconds to wait (default 120, at most 300)"`
}

type waitOut struct {
	BuildID    int64      `json:"build_id"`
	Status     string     `json:"status"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// URL is the site's canonical URL ("" when not configured).
	URL       string `json:"url"`
	ErrorTail string `json:"error_tail,omitempty"`
}

func waitForBuild(ctx context.Context, d Deps, in waitIn) (waitOut, error) {
	m, err := builder(d)
	if err != nil {
		return waitOut{}, err
	}
	timeout := in.TimeoutS
	switch {
	case timeout == 0:
		timeout = defaultWaitSeconds
	case timeout < 0 || timeout > maxWaitSeconds:
		return waitOut{}, services.Invalid(fmt.Sprintf("timeout_s must be between 1 and %d", maxWaitSeconds))
	}
	wctx, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()
	b, ok := m.Wait(wctx, in.BuildID)
	if !ok {
		return waitOut{}, services.NotFound(fmt.Sprintf("build %d is unknown (only recent builds are kept); get_build_status shows the latest", in.BuildID))
	}
	out := waitOut{BuildID: b.ID, Status: string(b.Status), FinishedAt: b.FinishedAt, ErrorTail: b.ErrorTail}
	if u, _, ok := siteurl.Resolve(ctx, d.Repo); ok {
		out.URL = u
	}
	return out, nil
}
