package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"folio/internal/agentauth"
	"folio/internal/agentguide"
	"folio/internal/api/handlers"
	"folio/internal/blocks"
	"folio/internal/builds"
	"folio/internal/commerce"
	"folio/internal/config"
	"folio/internal/db"
	"folio/internal/mcpserver"
	jwtMiddleware "folio/internal/middleware"
	"folio/internal/models"
	"folio/internal/services"
)

// version is reported to MCP clients; set it with -ldflags "-X main.version=…".
var version = "dev"

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// seedSettings seeds DB settings from config.yaml + theme.json on first boot.
func seedSettings(repo *models.Repository, cfg *config.Config, themePath string) {
	ctx := context.Background()
	all, err := repo.GetAllSettings(ctx)
	if err != nil {
		log.Printf("seedSettings: failed to read settings: %v", err)
		return
	}

	// Seed "site" from config.yaml if not yet stored.
	if _, ok := all["site"]; !ok {
		type sitePayload struct {
			Name         string      `json:"name"`
			Tagline      string      `json:"tagline"`
			URL          string      `json:"url"`
			BookingURL   string      `json:"bookingUrl"`
			ContactEmail string      `json:"contactEmail"`
			Tags         []string    `json:"tags"`
			Social       interface{} `json:"social"`
		}
		sp := sitePayload{
			Name:         cfg.Site.Name,
			Tagline:      cfg.Site.Tagline,
			URL:          cfg.Site.URL,
			BookingURL:   cfg.Site.BookingURL,
			ContactEmail: cfg.ContactEmail,
			Tags:         cfg.Tags,
			Social:       cfg.Site.Social,
		}
		b, _ := json.Marshal(sp)
		if err := repo.SetSetting(ctx, "site", string(b)); err != nil {
			log.Printf("seedSettings: failed to seed site: %v", err)
		}
	}

	// Seed "theme" from theme.json if not yet stored.
	if _, ok := all["theme"]; !ok {
		data, err := os.ReadFile(themePath)
		if err == nil {
			if err := repo.SetSetting(ctx, "theme", string(data)); err != nil {
				log.Printf("seedSettings: failed to seed theme: %v", err)
			}
		}
	}

	// Seed default nav_links / footer_links / social_links if absent.
	if _, ok := all["nav_links"]; !ok {
		defaultNav := `[{"type":"builtin","label":"Home","url":"/","order":0},{"type":"builtin","label":"Articles","url":"/articles/","order":1},{"type":"builtin","label":"Contact","url":"/contact/","order":2}]`
		_ = repo.SetSetting(ctx, "nav_links", defaultNav)
	}
	if _, ok := all["footer_links"]; !ok {
		defaultFooter := `[{"type":"builtin","label":"Home","url":"/","order":0},{"type":"builtin","label":"Articles","url":"/articles/","order":1},{"type":"builtin","label":"Contact","url":"/contact/","order":2}]`
		_ = repo.SetSetting(ctx, "footer_links", defaultFooter)
	}
	if _, ok := all["social_links"]; !ok {
		type socialLink struct {
			Platform string `json:"platform"`
			URL      string `json:"url"`
		}
		var links []socialLink
		if cfg.Site.Social.Twitter != "" {
			links = append(links, socialLink{"twitter", cfg.Site.Social.Twitter})
		}
		if cfg.Site.Social.LinkedIn != "" {
			links = append(links, socialLink{"linkedin", cfg.Site.Social.LinkedIn})
		}
		if cfg.Site.Social.GitHub != "" {
			links = append(links, socialLink{"github", cfg.Site.Social.GitHub})
		}
		b, _ := json.Marshal(links)
		_ = repo.SetSetting(ctx, "social_links", string(b))
	}

	// Seed default header_sections with a navigation layout.
	if _, ok := all["header_sections"]; !ok {
		defaultHeader := `[{"id":"header-nav-links","type":"nav-links","visible":true,"order":0,"config":{"dropdown_style":"simple","show_language_switcher":true,"link_color":null,"bg_color":null,"sticky":true},"translations":{}}]`
		_ = repo.SetSetting(ctx, "header_sections", defaultHeader)
	}

	// Seed default home_sections matching the existing layout.
	if _, ok := all["home_sections"]; !ok {
		defaultSections := `[
			{"id":"hero","type":"hero","visible":true,"order":0,"config":{},"translations":{"en":{"headline":"My Blog","subheadline":"","cta_label":"Book a free call","cta_url":""}}},
			{"id":"featured","type":"featured-articles","visible":true,"order":1,"config":{"max_count":4},"translations":{"en":{"title":"Featured"}}},
			{"id":"latest","type":"latest-articles","visible":true,"order":2,"config":{"max_count":6},"translations":{"en":{"title":"Latest Articles"}}},
			{"id":"newsletter","type":"newsletter","visible":true,"order":3,"config":{},"translations":{"en":{"headline":"Stay in the loop","body":"Get the latest articles delivered to your inbox.","placeholder":"Your email address","button_label":"Subscribe","success_message":"You're subscribed — thank you!"}}},
			{"id":"cta","type":"cta-band","visible":true,"order":4,"config":{},"translations":{"en":{"headline":"Ready to get started?","body":"","cta_label":"Book a call","cta_url":""}}}
		]`
		_ = repo.SetSetting(ctx, "home_sections", defaultSections)
	}

	// Seed languages from config.yaml if not yet stored in DB.
	if _, ok := all["languages"]; !ok {
		b, _ := json.Marshal(cfg.Languages)
		_ = repo.SetSetting(ctx, "languages", string(b))
	}

	// Seed default UI strings (English) if not yet stored; on an existing
	// install, add the English default of every key a newer version added.
	if raw, ok := all["ui_strings"]; !ok {
		_ = repo.SetSetting(ctx, "ui_strings", defaultUIStrings)
	} else if merged, changed := backfillUIStrings(raw, defaultUIStrings); changed {
		_ = repo.SetSetting(ctx, "ui_strings", merged)
	}
}

// loadCommerceConfig reads COMMERCE_ENABLED, COMMERCE_SECRET and COMMERCE_URL,
// exiting when commerce is enabled without a usable secret or URL.
func loadCommerceConfig() handlers.CommerceConfig {
	cc := handlers.CommerceConfig{Enabled: os.Getenv("COMMERCE_ENABLED") == "true"}
	if !cc.Enabled {
		return cc
	}
	cc.Secret = os.Getenv("COMMERCE_SECRET")
	if len(cc.Secret) < 32 {
		log.Fatal("COMMERCE_SECRET must be at least 32 characters when COMMERCE_ENABLED=true")
	}
	raw := getEnv("COMMERCE_URL", "http://127.0.0.1:8090")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		log.Fatalf("invalid COMMERCE_URL %q", raw)
	}
	cc.URL = u
	log.Printf("commerce enabled: proxying /shop/* to %s", u.Redacted())
	return cc
}

func main() {
	// 1. Load .env (ignored if absent)
	_ = godotenv.Load()

	// 2. Load config.yaml
	// CONFIG_PATH env var wins; otherwise auto-detect (Docker: ./config.yaml, dev: ../config.yaml).
	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		if _, statErr := os.Stat("config.yaml"); statErr == nil {
			configPath = "config.yaml"
		} else {
			configPath = filepath.Join("..", "config.yaml")
		}
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("failed to load config.yaml: %v", err)
	}

	// Resolve theme.json path alongside config.yaml.
	themeDir := filepath.Dir(configPath)
	themePath := filepath.Join(themeDir, "theme.json")

	// 3. Read env vars
	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		log.Fatal("JWT_SECRET environment variable is required")
	}

	dbPath := getEnv("DB_PATH", "./blog.db")
	port := getEnv("PORT", "8080")
	uploadDir := getEnv("UPLOAD_DIR", "./uploads")
	adminDistDir := getEnv("ADMIN_DIST", "./admin/dist")
	siteDistDir := getEnv("SITE_DIST", "./site/dist")
	contactEmail := getEnv("CONTACT_EMAIL", cfg.ContactEmail)

	tenantID := os.Getenv("MS_GRAPH_TENANT_ID")
	clientID := os.Getenv("MS_GRAPH_CLIENT_ID")
	clientSecret := os.Getenv("MS_GRAPH_CLIENT_SECRET")
	sender := os.Getenv("MS_GRAPH_SENDER")

	smtpHost := os.Getenv("SMTP_HOST")
	smtpPort := getEnv("SMTP_PORT", "587")
	smtpUser := os.Getenv("SMTP_USER")
	smtpPass := os.Getenv("SMTP_PASS")
	smtpSender := os.Getenv("SMTP_SENDER")

	emailProvider := strings.ToLower(getEnv("EMAIL_PROVIDER", "msgraph"))

	commerceCfg := loadCommerceConfig()

	// 4. Ensure upload directory exists
	if err := os.MkdirAll(uploadDir, 0755); err != nil {
		log.Fatalf("failed to create upload dir: %v", err)
	}

	// 5. Open database
	database, err := db.Open(dbPath)
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer database.Close()

	// 6. Instantiate services and handlers
	repo := models.NewRepository(database)

	// Seed DB from config.yaml + theme.json on first boot.
	seedSettings(repo, cfg, themePath)
	builds.SetDefault(builds.NewManager(builds.ScriptRunner(handlers.SiteBuildScript()), 50))

	var emailSvc services.EmailSender
	var emailConfigured bool
	switch emailProvider {
	case "smtp":
		emailSvc = services.NewSMTPEmailService(smtpHost, smtpPort, smtpUser, smtpPass, smtpSender)
		emailConfigured = smtpHost != ""
	default:
		emailSvc = services.NewMSGraphEmailService(tenantID, clientID, clientSecret, sender)
		emailConfigured = tenantID != "" && clientID != ""
	}
	authH := handlers.NewAuthHandler(repo, jwtSecret)
	publicH := handlers.NewPublicHandler(repo, cfg)
	adminH := handlers.NewAdminHandler(repo, cfg, uploadDir)
	var storageQuota *services.StorageQuota
	if v := os.Getenv("STORAGE_QUOTA_MB"); v != "" {
		mb, err := strconv.ParseInt(v, 10, 64)
		switch {
		case err != nil:
			log.Printf("ignoring unparsable STORAGE_QUOTA_MB %q: %v", v, err)
		case mb > 0:
			files := []string{dbPath, dbPath + "-wal", dbPath + "-shm"}
			if c := getEnv("COMMERCE_DB_PATH", ""); c != "" {
				files = append(files, c, c+"-wal", c+"-shm")
			}
			storageQuota = services.NewStorageQuota(mb<<20, files, uploadDir)
		}
	}
	contactH := handlers.NewContactHandler(repo, emailSvc, contactEmail, cfg)
	contactH.SetEmailStatus(emailProvider, emailConfigured)
	newsletterH := handlers.NewNewsletterHandler(repo)
	settingsH := handlers.NewSettingsHandler(repo, emailProvider, emailConfigured, emailSvc)
	pagesH := handlers.NewPagesHandler(repo, cfg)
	productsH := handlers.NewProductsHandler(repo, cfg)
	productsH.SetCommerceEnabled(commerceCfg.Enabled)
	var afterShopSave func(ctx context.Context) error
	// booking stays a nil interface without commerce, so booking tools
	// answer commerce_disabled.
	var booking services.BookingAPI
	if commerceCfg.Enabled {
		// Only set when enabled: a typed nil client would count as a syncer.
		commerceClient := commerce.NewClient(commerceCfg.URL, commerceCfg.Secret)
		productsH.SetCatalogSyncer(commerceClient)
		afterShopSave = productsH.ResyncShopSettings
		booking = commerceClient
	}
	// The service core that handlers and the MCP server share.
	core := services.NewCore(services.CoreConfig{
		Repo:            repo,
		Blocks:          blocks.Default(),
		Builds:          builds.Default(),
		UploadDir:       uploadDir,
		CommerceEnabled: commerceCfg.Enabled,
		AfterShopSave:   afterShopSave,
		StorageQuota:    storageQuota,
		SiteConfig:      cfg,
		Booking:         booking,
	})
	adminH.SetCore(core)
	pagesH.SetCore(core)
	// SetCore hands the catalog syncer set above to the shared core.
	productsH.SetCore(core)
	settingsH.SetCore(core)

	// 7. Echo setup
	e := echo.New()
	e.HideBanner = true
	// Read the visitor's IP from X-Forwarded-For, but only when the request
	// comes from a private/loopback address (Caddy, ONCE's proxy). Direct
	// clients can't spoof it. When that address is a Cloudflare edge, use
	// CF-Connecting-IP instead. Used by the rate limiter.
	e.IPExtractor = jwtMiddleware.CloudflareIPExtractor(echo.ExtractIPFromXFFHeader())
	e.Use(accessLogger(nil))
	e.Use(middleware.Recover())
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: []string{"*"},
		// MCP-Protocol-Version, Mcp-Session-Id, Last-Event-ID: MCP clients in
		// a browser send them to /mcp and when they fetch the OAuth metadata.
		AllowHeaders: []string{echo.HeaderOrigin, echo.HeaderContentType, echo.HeaderAuthorization,
			"MCP-Protocol-Version", "Mcp-Session-Id", "Last-Event-ID"},
		// WWW-Authenticate carries the OAuth resource metadata URL on a 401.
		ExposeHeaders: []string{"WWW-Authenticate", "Mcp-Session-Id"},
		AllowMethods:  []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
	}))

	// 8. Health check — required by ONCE for zero-downtime deploys
	e.GET("/up", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})

	// Static uploads
	registerUploads(e, uploadDir)

	// Admin UI — React SPA served from /admin/* with index.html fallback
	registerAdminSPA(e, adminDistDir)

	// 9. Routes
	api := e.Group("/api/v1")

	// Auth
	// Per-IP rate limits on public POST endpoints: slow down password
	// guessing on login, and spam on forms that send email / store data.
	loginLimit := jwtMiddleware.RateLimit(5)
	formLimit := jwtMiddleware.RateLimit(10)
	// Adding to the cart is a normal browsing action, so it gets a looser
	// limit than the forms; it still caps how fast one IP can create carts.
	cartLimit := jwtMiddleware.RateLimit(60)

	// SameOrigin: reject cross-site writes (backs up the SameSite=Strict cookie).
	sameOrigin := jwtMiddleware.SameOrigin()
	api.POST("/auth/login", authH.Login, loginLimit, sameOrigin)
	api.POST("/auth/login/2fa", authH.LoginTwoFactor, loginLimit, sameOrigin)
	api.POST("/auth/refresh", authH.Refresh, sameOrigin, jwtMiddleware.JWTMiddleware(jwtSecret, repo.AdminSessionCutoff))
	api.GET("/auth/me", authH.Me, jwtMiddleware.JWTMiddleware(jwtSecret, repo.AdminSessionCutoff))
	api.POST("/auth/logout", authH.Logout, sameOrigin)

	// Public config
	api.GET("/config/languages", publicH.GetLanguages)
	api.GET("/config/site", publicH.GetSiteConfig)
	api.GET("/config/nav", publicH.GetNavConfig)
	api.GET("/config/footer", publicH.GetFooterConfig)
	api.GET("/config/social", publicH.GetSocialConfig)
	api.GET("/config/theme", publicH.GetThemeConfig)
	api.GET("/config/home", publicH.GetHomeSections)
	api.GET("/config/header", publicH.GetHeaderSections)
	api.GET("/config/footer-sections", publicH.GetFooterSections)
	api.GET("/config/article-layout", publicH.GetArticleLayoutConfig)
	api.GET("/config/ui-strings", publicH.GetUIStrings)
	api.GET("/config/custom-code", publicH.GetCustomCode)
	api.GET("/config/robots", handlers.RobotsConfig(repo))

	// Public articles
	api.GET("/articles", publicH.ListArticles)
	api.GET("/articles/:slug", publicH.GetArticle)

	// Public products
	api.GET("/config/shop", productsH.GetShopConfig)
	api.GET("/config/product-layout", productsH.GetProductLayoutConfig)
	api.GET("/config/product-card", productsH.GetProductCardConfig)
	api.GET("/products", productsH.PublicListProducts)
	api.GET("/products/:slug", productsH.PublicGetProduct)
	api.GET("/product-categories", productsH.PublicListCategories)
	api.GET("/staff", productsH.PublicListStaff)

	// Public pages
	api.GET("/pages", pagesH.ListPublicPages)
	api.GET("/pages/:slug", pagesH.GetPublicPage)

	// Public forms. Turnstile is optional: it only checks tokens when
	// TURNSTILE_SECRET_KEY is set. It runs after the rate limit, so rejected
	// attempts still count and don't each cost a call to Cloudflare.
	// Both keys or neither: a secret alone would reject every post.
	turnstileSiteKey, turnstileSecret := jwtMiddleware.TurnstileKeys(
		os.Getenv("TURNSTILE_SITE_KEY"), os.Getenv("TURNSTILE_SECRET_KEY"))
	turnstile := jwtMiddleware.Turnstile(turnstileSecret, jwtMiddleware.TurnstileVerifyURL,
		&http.Client{Timeout: 5 * time.Second})
	api.GET("/config/turnstile", handlers.TurnstileConfig(turnstileSiteKey, turnstileSecret))
	// Rebuild the static site at startup when its sources (templates, scripts,
	// e.g. after an upgrade) or the baked-in Turnstile site key changed.
	go handlers.StartSiteRebuildCheck(repo, turnstileSiteKey)
	// Honeypot: a post without a valid X-Folio-Form header gets a 400 asking
	// for a reload; a filled trap or a too-fast fill gets the route's bot reply.
	const honeypotMinFill = 2 * time.Second
	hpContact := jwtMiddleware.Honeypot(honeypotMinFill, handlers.ContactBotOK)
	hpNewsletter := jwtMiddleware.Honeypot(honeypotMinFill, handlers.NewsletterBotOK)
	hpCheckout := jwtMiddleware.Honeypot(honeypotMinFill, jwtMiddleware.RejectVerification)
	api.POST("/contact", contactH.SubmitContact, formLimit, hpContact, turnstile)
	api.POST("/newsletter/subscribe", newsletterH.Subscribe, formLimit, hpNewsletter, turnstile)
	api.POST("/newsletter/unsubscribe", newsletterH.Unsubscribe, formLimit)

	// Admin (JWT protected)
	admin := api.Group("/admin", sameOrigin, jwtMiddleware.JWTMiddleware(jwtSecret, repo.AdminSessionCutoff))

	// Own account. Endpoints that check a password or code share the login
	// per-IP rate limit, and the handlers also count wrong passwords and
	// codes per username (codes in the same bucket as login's second step),
	// so a stolen session can't guess on from many IPs either.
	admin.GET("/account", authH.GetAccount)
	admin.PUT("/account/password", authH.ChangePassword, loginLimit)
	admin.POST("/account/2fa/setup", authH.SetupTwoFactor)
	admin.POST("/account/2fa/enable", authH.EnableTwoFactor, loginLimit)
	admin.POST("/account/2fa/recovery-codes", authH.RegenerateRecoveryCodes, loginLimit)
	admin.POST("/account/2fa/disable", authH.DisableTwoFactor, loginLimit)

	admin.GET("/articles", adminH.ListArticles)
	admin.POST("/articles", adminH.CreateArticle)
	admin.GET("/articles/:id", adminH.GetArticleByID)
	admin.PUT("/articles/:id", adminH.UpdateArticle)
	admin.PUT("/articles/:id/publish", adminH.SetArticlePublished)
	admin.DELETE("/articles/:id", adminH.DeleteArticle)
	admin.GET("/tags", adminH.GetTags)

	admin.GET("/products", productsH.ListProducts)
	admin.POST("/products", productsH.CreateProduct)
	admin.GET("/products/:id", productsH.GetProductByID)
	admin.PUT("/products/:id", productsH.UpdateProduct)
	admin.DELETE("/products/:id", productsH.DeleteProduct)
	admin.GET("/product-categories", productsH.ListCategories)
	admin.POST("/product-categories", productsH.CreateCategory)
	admin.PUT("/product-categories/order", productsH.ReorderCategories)
	admin.PUT("/product-categories/:id", productsH.UpdateCategory)
	admin.DELETE("/product-categories/:id", productsH.DeleteCategory)
	admin.GET("/staff", productsH.ListStaff)
	admin.POST("/staff", productsH.CreateStaff)
	admin.GET("/staff/:id", productsH.GetStaff)
	admin.PUT("/staff/:id", productsH.UpdateStaff)
	admin.DELETE("/staff/:id", productsH.DeleteStaff)
	admin.POST("/rebuild", adminH.TriggerRebuild)

	admin.GET("/media", adminH.ListMedia)
	admin.POST("/media", adminH.UploadMedia)
	admin.DELETE("/media/:id", adminH.DeleteMedia)

	admin.GET("/contacts", adminH.ListContacts)
	admin.GET("/contacts/email-status", contactH.EmailStatus)
	admin.DELETE("/contacts/:id", adminH.DeleteContact)
	admin.GET("/newsletter", adminH.ListNewsletter)

	admin.GET("/settings", settingsH.GetSettings)
	admin.PUT("/settings", settingsH.PutSettings)
	admin.POST("/settings/test-email", settingsH.SendTestEmail)

	// Settings → Agents: personal API tokens, OAuth grants, agent change sets
	// and their undo. Cookie-only:
	// agent credentials authenticate on /mcp, never here.
	agentsH := handlers.NewAgentsHandler(repo)
	agentsH.SetCore(core)
	admin.GET("/agents/connection", agentsH.Connection)
	admin.GET("/agents/tokens", agentsH.ListTokens)
	admin.POST("/agents/tokens", agentsH.CreateToken)
	admin.DELETE("/agents/tokens/:id", agentsH.RevokeToken)
	admin.GET("/agents/grants", agentsH.ListGrants)
	admin.DELETE("/agents/grants/:id", agentsH.RevokeGrant)
	admin.GET("/agents/change-sets", agentsH.ListChangeSets)
	admin.POST("/agents/change-sets/:id/undo", agentsH.UndoChangeSet)
	admin.GET("/agents/settings", agentsH.GetSettings)
	admin.PUT("/agents/settings", agentsH.PutSettings)

	// OAuth 2.1 for agents (spec §2): metadata, registration, authorize and
	// token on the root; the consent API on the cookie + SameOrigin admin
	// group. Registration is limited to 10 per minute per IP.
	oauthSrv := &agentauth.OAuthServer{Repo: repo, Now: time.Now, SiteName: siteName(repo)}
	oauthSrv.Register(e, admin, jwtMiddleware.RateLimit(10))

	// MCP server for agents (spec §5) and request_upload's one-time upload
	// links: see registerAgentRoutes.
	blockReg := blocks.Default()
	registerAgentRoutes(e, api, mcpserver.Deps{
		Core:            core,
		Repo:            repo,
		Blocks:          blockReg,
		Builds:          builds.Default(),
		Guide:           agentguide.New(blockReg),
		CommerceEnabled: commerceCfg.Enabled,
		Version:         version,
		Tickets:         mcpserver.NewUploadTickets(),
	})

	admin.GET("/pages", pagesH.ListPages)
	admin.POST("/pages", pagesH.CreatePage)
	admin.GET("/pages/:id", pagesH.GetPage)
	admin.PUT("/pages/:id", pagesH.UpdatePage)
	admin.DELETE("/pages/:id", pagesH.DeletePage)

	// Commerce (opt-in): /shop/* and the admin shop API are proxied to the
	// commerce service. Without COMMERCE_ENABLED, /shop/* falls through to
	// the static site. The admin group already applies sameOrigin and JWT.
	if commerceCfg.Enabled {
		handlers.RegisterShopRoutes(e, admin, commerceCfg, handlers.ShopOpen(repo), sameOrigin, cartLimit, formLimit, hpCheckout, turnstile)
		// Signed order events from commerce: no JWT, no SameOrigin.
		handlers.RegisterCommerceEventRoutes(api,
			handlers.NewCommerceEventsHandler(repo, emailSvc, commerceCfg.Secret, contactEmail, cfg))
		admin.POST("/shop-resync", productsH.ResyncCatalog)
	}

	// Public site — Eleventy static output, catch-all (must be registered last)
	registerSite(e, siteDistDir)

	// 10. Generate thumbnails/social images for media uploaded before variants
	// existed (e.g. right after an upgrade), then rebuild the site if needed.
	// Runs in the background so the site serves immediately.
	if os.Getenv("FOLIO_SKIP_STARTUP_BACKFILL") == "" {
		go handlers.StartupMediaBackfill(repo, uploadDir)
		// Push the catalog to commerce, which may still be starting. Skipped
		// by the entrypoint's temporary first-run server.
		if commerceCfg.Enabled {
			productsH.StartupCatalogResync()
		}
	}

	// Rebuild the site when scheduled (future-dated) articles come due, and
	// close idle agent change sets and purge expired ones, and purge OAuth
	// clients never authorized within 24 h.
	go handlers.StartPublishScheduler(repo, core.CloseIdleChangeSets, core.PurgeChangeSets, oauthSrv.PurgeUnauthorizedClients)

	// 11. Start
	e.Logger.Fatal(e.Start(":" + port))
}

// adminSPAHandler serves the admin SPA from dir, falling back to index.html.
// The admin, including its OAuth consent page, must never be framed by
// another page (clickjacking), so every response forbids framing. The
// admin's own previews are srcdoc iframes, which these headers don't block.
func adminSPAHandler(dir string) echo.HandlerFunc {
	return func(c echo.Context) error {
		h := c.Response().Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		subPath := filepath.Clean("/" + c.Param("*"))
		target := filepath.Join(dir, subPath)
		// Prevent path traversal outside dir
		rel, relErr := filepath.Rel(dir, target)
		if relErr != nil || strings.HasPrefix(rel, "..") {
			return echo.ErrForbidden
		}
		if info, statErr := os.Stat(target); statErr == nil && !info.IsDir() {
			return c.File(target)
		}
		return c.File(filepath.Join(dir, "index.html"))
	}
}

// siteName returns the stored site name, the OAuth protected resource's
// display name.
func siteName(repo *models.Repository) func(ctx context.Context) string {
	return func(ctx context.Context) string {
		var site struct {
			Name string `json:"name"`
		}
		if raw, err := repo.GetSetting(ctx, "site"); err == nil && raw != "" {
			_ = json.Unmarshal([]byte(raw), &site)
		}
		return site.Name
	}
}

// defaultUIStrings are the English ui_strings seeded on first boot. The same
// keys and values are in site/src/_data/i18n.js.
const defaultUIStrings = `{"en":{"contact_title":"Contact","contact_intro":"Fill in the form below and we'll get back to you.","contact_first_name":"First name","contact_last_name":"Last name","contact_company":"Company","contact_email":"Email","contact_phone":"Phone","contact_message":"Message","contact_submit":"Send message","contact_success":"Thank you for your message — we'll be in touch soon!","contact_error":"Something went wrong. Please try again.","unsubscribe_title":"Unsubscribe","unsubscribe_intro":"Enter your email address below to unsubscribe from the newsletter.","unsubscribe_email_placeholder":"Your email address","unsubscribe_submit":"Unsubscribe","unsubscribe_success":"You have been unsubscribed successfully.","articles_title":"Articles","articles_intro":"Articles, guides and news.","articles_all_filter":"All","articles_no_results":"No articles found for this tag.","articles_no_articles":"No articles published yet. Check back soon.","article_home":"Home","article_read_more":"Read more","article_back":"Back to Articles","article_updated":"Updated","form_verification_failed":"Please complete the verification and try again.","reading_time_suffix":"min read","products_title":"Products","products_intro":"Browse our products.","products_all_filter":"All","products_no_products":"No products yet. Check back soon.","product_price_from":"From","product_back":"Back to Products","products_view_all":"View all →","products_none_found":"No products found.","nav_menu":"Menu","search_title":"Search","search_placeholder":"Search products…","search_see_all":"See all results","search_no_results":"No products match your search.","search_count":"Products found: {count}","search_loading":"Searching…","search_all_categories":"All categories","search_sale_filter":"On sale only","search_sale_title":"On sale","search_more":"Show more","search_no_js":"Search needs JavaScript.","search_error":"Search is not available right now.","email_order_confirmed_subject":"Order #{number} confirmed","email_order_confirmed_intro":"Thank you for your order. We will contact you when it ships.","email_owner_new_order_subject":"New order #{number}","email_order_shipped_subject":"Your order #{number} has shipped","email_order_shipped_intro":"Your order is on its way.","email_order_cancelled_subject":"Order #{number} cancelled","email_order_cancelled_intro":"Your order has been cancelled. If you have questions, reply to this email.","email_items":"Items","email_shipping":"Shipping","email_total":"Total","email_vat_included":"incl. VAT","email_shipping_address":"Shipping address","email_payment_cod":"Payment: cash on delivery","email_payment_bank_transfer":"Payment: bank transfer","email_order_received_subject":"Order #{number} received","email_order_received_intro":"Thank you. Your order is reserved until {pay_by}. Please pay by bank transfer:","email_booking_confirmed_subject":"Booking #{number} confirmed","email_order_unpaid_subject":"Order #{number} cancelled — not paid","email_order_unpaid_intro":"We did not receive payment in time, so your booking was released.","email_owner_payment_review_subject":"Late payment on cancelled order #{number}","email_appointment":"Appointment","email_appointment_with":"with {name}","email_appointment_moved_subject":"Your appointment has moved","email_appointment_cancelled_subject":"Your appointment was cancelled","email_contact_subject":"New contact from {name}","email_contact_name":"Name","email_contact_email":"Email","email_contact_company":"Company","email_contact_phone":"Phone","email_contact_message":"Message","email_test_subject":"Test email from {site}","email_test_intro":"This is a test email sent from your site's admin panel.","email_test_success":"If you received it, email delivery works.","email_contact_confirmation_subject":"We received your message","email_contact_confirmation_intro":"Thank you for your message. We will get back to you soon. This is a copy of what you sent:","cart_title":"Cart","cart_empty":"Your cart is empty.","cart_add":"Add to cart","cart_added":"Added to cart.","cart_view":"View cart","cart_checkout":"Checkout","cart_subtotal":"Subtotal","cart_remove":"Remove","cart_qty":"Quantity","cart_close":"Close","cart_changed":"Some prices or availability changed. Please review your cart.","cart_unavailable":"No longer available","product_sold_out":"Sold out","product_choose_options":"Please choose all options.","shop_error_insufficient_stock":"Not enough stock for one of the items.","shop_error_unavailable":"An item in your cart is no longer available.","shop_error_invalid_quantity":"Please enter a quantity between 1 and 99.","shop_error_generic":"Something went wrong. Please try again.","cart_decrease":"Decrease quantity","cart_increase":"Increase quantity","checkout_title":"Checkout","checkout_contact":"Contact details","checkout_name":"Full name","checkout_email":"Email","checkout_phone":"Phone","checkout_address":"Shipping address","checkout_line1":"Address","checkout_line2":"Apartment, floor (optional)","checkout_city":"City","checkout_postal":"Postal code","checkout_country":"Country","checkout_note":"Note for the order (optional)","checkout_shipping":"Shipping","checkout_free":"Free","checkout_vat_included":"incl. VAT","checkout_total":"Total","checkout_payment":"Payment","checkout_cod":"Cash on delivery","checkout_bank_transfer":"Bank transfer","checkout_bank_transfer_instructions":"Pay by bank transfer to account … (set this text on the Translations tab)","checkout_pay_card":"Card","checkout_place_order":"Place order","order_title":"Order","order_thanks":"Thank you! Your order #{number} has been received.","order_not_found":"We could not find this order.","order_pay_now":"Pay now","order_payment_failed":"The payment did not go through. You can try again.","order_awaiting_payment":"Awaiting payment","order_payment_pending":"We are confirming your payment.","order_pay_by":"Please pay by {time}. Unpaid bookings are released after that.","order_status_awaiting_fulfillment":"Being prepared","order_status_shipped":"Shipped","order_status_completed":"Completed","order_status_cancelled":"Cancelled","order_status_refunded":"Refunded","shop_error_invalid_field":"Please check the highlighted fields.","shop_error_cart_empty":"Your cart is empty.","shop_error_no_shipping":"We don't ship to this country.","shop_error_shop_closed":"The shop is not taking orders right now.","shop_error_method_unavailable":"This payment method is not available.","shop_error_cart_changed":"Some prices or availability changed. Please review your order.","booking_instruction":"Choose a person and book a time","booking_person":"Therapist","booking_person_placeholder":"Choose…","booking_date":"Date","booking_time":"Time","booking_time_zone":"Time zone","booking_morning":"Morning","booking_afternoon":"Afternoon","booking_evening":"Evening","booking_price":"Price","booking_book":"Book appointment","booking_prev_month":"Previous month","booking_next_month":"Next month","booking_no_times":"No free times on this day.","booking_no_days":"No free days this month.","booking_loading":"Loading…","booking_slot_taken":"This time is no longer available. Please choose another.","booking_hold_expires":"Reserved until {time}","booking_hold_expired":"Reservation expired — choose the time again.","booking_error":"Booking is not available right now.","booking_duration":"{minutes} min","booking_with":"with {name}"}}`

// backfillUIStrings adds to stored["en"] each default English key it lacks
// and reports whether anything was added. Keys that are present, even empty
// ones, and every other language are kept as they are. Unparseable input is
// returned unchanged.
func backfillUIStrings(stored, defaults string) (string, bool) {
	var byLang map[string]map[string]any
	var def map[string]map[string]string
	if json.Unmarshal([]byte(stored), &byLang) != nil || json.Unmarshal([]byte(defaults), &def) != nil {
		return stored, false
	}
	if byLang == nil {
		byLang = map[string]map[string]any{}
	}
	en := byLang["en"]
	if en == nil {
		en = map[string]any{}
	}
	changed := false
	for k, v := range def["en"] {
		if _, ok := en[k]; !ok {
			en[k] = v
			changed = true
		}
	}
	if !changed {
		return stored, false
	}
	byLang["en"] = en
	b, err := json.Marshal(byLang)
	if err != nil {
		return stored, false
	}
	return string(b), true
}

// accessLogger is the request log. It skips the one-time upload links,
// whose path is their credential; UploadHandler logs a redacted line
// instead. out nil logs to stdout.
func accessLogger(out io.Writer) echo.MiddlewareFunc {
	return middleware.LoggerWithConfig(middleware.LoggerConfig{
		Skipper: func(c echo.Context) bool {
			return strings.HasPrefix(c.Request().URL.Path, mcpserver.UploadPathPrefix)
		},
		Output: out,
	})
}

// registerAgentRoutes mounts the MCP server at /mcp (bearer tokens only, no
// SameOrigin: bearer credentials are not ambient; rate-limited per
// credential) and the one-time upload links from request_upload on api
// (the ticket in the path is the credential, so no JWT and no SameOrigin;
// 30 per minute per IP). d.Tickets is shared by both.
func registerAgentRoutes(e *echo.Echo, api *echo.Group, d mcpserver.Deps) {
	e.Any("/mcp", echo.WrapHandler(mcpserver.Handler(d)))
	api.POST("/agent-uploads/:ticket", echo.WrapHandler(mcpserver.UploadHandler(d)), jwtMiddleware.RateLimit(30))
}

// uploadsCSP isolates every upload but PDFs: /uploads shares an origin with
// /api and /admin, so an SVG or HTML file opened directly must not run
// script there. sandbox gives the document an opaque origin and no script;
// the rest still lets an SVG show its inline styles, data: and same-origin
// images and fonts. A CSP on an image, stylesheet or font response does not
// affect the page that loads it, so <img>, background-image and the
// uploaded @font-face fonts are unaffected (fonts need no CORS/CORP change:
// same-origin on the site, and the global CORS middleware already answers
// the admin canvas's opaque-origin iframe).
const uploadsCSP = "sandbox; default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; font-src 'self'"

// registerUploads serves the media files at /uploads with nosniff, so a
// browser never runs an upload as a type other than the one its extension
// gives, and with uploadsCSP.
//
// PDFs (by extension, which is also what sets their application/pdf type)
// get nosniff only. Chromium shows a PDF by synthesizing a document that
// embeds its PDF viewer plugin; that document takes the response's CSP, and
// a sandboxed document can't load plugins (there is no sandbox token to
// allow them), while default-src/object-src 'none' blocks the embed itself.
// Firefox's pdf.js viewer is likewise broken by a sandbox on the PDF
// response. So any CSP here breaks the built-in viewers. That is safe to
// leave off: the viewers run a PDF (and its JavaScript, if at all) outside
// the page's origin, and nosniff keeps a .pdf from being read as anything
// else.
func registerUploads(e *echo.Echo, dir string) {
	g := e.Group("/uploads", func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			h := c.Response().Header()
			h.Set("X-Content-Type-Options", "nosniff")
			if !isPDFUpload(c.Param("*")) {
				h.Set("Content-Security-Policy", uploadsCSP)
			}
			return next(c)
		}
	})
	getAndHead(g.GET, g.HEAD, "/*", echo.StaticDirectoryHandler(echo.MustSubFS(e.Filesystem, dir), false))
}

// registerAdminSPA serves the admin SPA at /admin and /admin/*.
func registerAdminSPA(e *echo.Echo, dir string) {
	h := adminSPAHandler(dir)
	getAndHead(e.GET, e.HEAD, "/admin", h)
	getAndHead(e.GET, e.HEAD, "/admin/*", h)
}

// registerSite serves the static site as the catch-all (register it last).
func registerSite(e *echo.Echo, dir string) {
	getAndHead(e.GET, e.HEAD, "/*", echo.StaticDirectoryHandler(echo.MustSubFS(e.Filesystem, dir), false))
}

// getAndHead registers h for GET and HEAD: echo's Static registers GET only,
// so link checkers and CDNs probing with HEAD got 404 for existing files.
// The file handler (http.ServeContent) answers HEAD without a body.
func getAndHead(get, head func(string, echo.HandlerFunc, ...echo.MiddlewareFunc) *echo.Route, path string, h echo.HandlerFunc) {
	get(path, h)
	head(path, h)
}

// isPDFUpload reports whether the static handler will serve the wildcard
// path p as a .pdf file: it is unescaped and cleaned the same way.
func isPDFUpload(p string) bool {
	p, err := url.PathUnescape(p)
	if err != nil {
		return false
	}
	return strings.EqualFold(path.Ext(path.Clean("/"+p)), ".pdf")
}
