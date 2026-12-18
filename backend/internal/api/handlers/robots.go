package handlers

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"

	"folio/internal/models"
)

// DefaultRobotsTxt is served when no robots_txt setting is stored (or it is
// blank). It keeps ordinary search engines in and blocks AI trainers and SEO
// scrapers.
const DefaultRobotsTxt = `# Default robots.txt from Folio
User-agent: *
Disallow: /admin/
Disallow: /api/
Disallow: /shop/
Disallow: /*/cart.html
Disallow: /*/checkout.html
Disallow: /*/order.html
Disallow: /*/search/

User-agent: GPTBot
Disallow: /

User-agent: ChatGPT-User
Disallow: /

User-agent: OAI-SearchBot
Disallow: /

User-agent: CCBot
Disallow: /

User-agent: ClaudeBot
Disallow: /

User-agent: Claude-Web
Disallow: /

User-agent: anthropic-ai
Disallow: /

User-agent: Google-Extended
Disallow: /

User-agent: Applebot-Extended
Disallow: /

User-agent: PerplexityBot
Disallow: /

User-agent: Bytespider
Disallow: /

User-agent: Amazonbot
Disallow: /

User-agent: meta-externalagent
Disallow: /

User-agent: FacebookBot
Disallow: /

User-agent: cohere-ai
Disallow: /

User-agent: Diffbot
Disallow: /

User-agent: ImagesiftBot
Disallow: /

User-agent: Omgilibot
Disallow: /

User-agent: AhrefsBot
Disallow: /

User-agent: SemrushBot
Disallow: /

User-agent: MJ12bot
Disallow: /

User-agent: DotBot
Disallow: /

User-agent: BLEXBot
Disallow: /

User-agent: PetalBot
Disallow: /

User-agent: DataForSeoBot
Disallow: /
`

// RobotsConfig — GET /api/v1/config/robots
// Returns the effective robots.txt text, whether it is the built-in default,
// and the built-in default text itself (for the admin's Reset).
func RobotsConfig(repo *models.Repository) echo.HandlerFunc {
	return func(c echo.Context) error {
		content, isDefault := DefaultRobotsTxt, true
		raw, err := repo.GetSetting(c.Request().Context(), "robots_txt")
		if err != nil {
			// A missing key is ("", nil), so this is a real read failure.
			log.Printf("robots: read robots_txt setting: %v", err)
		} else if raw != "" {
			var text string
			if json.Unmarshal([]byte(raw), &text) == nil && strings.TrimSpace(text) != "" {
				content, isDefault = text, false
			}
		}
		return c.JSON(http.StatusOK, map[string]any{"content": content, "is_default": isDefault, "default": DefaultRobotsTxt})
	}
}
