package handlers

import (
	"context"
	"log"
	"net/http"
	"os"

	"folio/internal/models"

	"github.com/labstack/echo/v4"
)

// TurnstileConfig — GET /api/v1/config/turnstile
// Returns the public Turnstile site key for the site build, or "" when
// Turnstile is off. Both keys must be set: without the secret the backend
// can't verify tokens, so the widget would only get in visitors' way.
func TurnstileConfig(siteKey, secret string) echo.HandlerFunc {
	if secret == "" {
		siteKey = ""
	}
	return func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"site_key": siteKey})
	}
}

// turnstileBuiltKey records the site key the static site was last built with.
const turnstileBuiltKey = "turnstile_site_key"

// RebuildIfTurnstileChanged rebuilds the site when the Turnstile site key
// differs from the one the current HTML was built with. The key is baked
// into the pages, so without this, enabling Turnstile would make the backend
// demand tokens from forms that have no widget until the next content save.
// A failed build leaves the record unchanged, so the next start tries again.
func RebuildIfTurnstileChanged(ctx context.Context, repo *models.Repository, siteKey string, rebuild func() error) error {
	built, _, err := repo.GetSchedulerState(ctx, turnstileBuiltKey)
	if err != nil {
		return err
	}
	if built == siteKey {
		return nil
	}
	if err := rebuild(); err != nil {
		return err
	}
	return repo.SetSchedulerState(ctx, turnstileBuiltKey, siteKey)
}

// StartTurnstileRebuildCheck runs RebuildIfTurnstileChanged once at startup.
// Skipped with FOLIO_SKIP_SCHEDULER, which the first-boot server in
// entrypoint.sh sets while it builds the site itself.
func StartTurnstileRebuildCheck(repo *models.Repository, siteKey string) {
	if os.Getenv("FOLIO_SKIP_SCHEDULER") != "" {
		return
	}
	err := RebuildIfTurnstileChanged(context.Background(), repo, siteKey,
		func() error { return <-triggerSiteRebuild() })
	if err != nil {
		log.Printf("[turnstile] site rebuild for changed site key: %v", err)
	}
}
