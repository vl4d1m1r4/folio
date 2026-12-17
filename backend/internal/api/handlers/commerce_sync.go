package handlers

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"folio/internal/commerce"
	"folio/internal/config"
	"folio/internal/models"

	"github.com/labstack/echo/v4"
)

// catalogSyncer pushes the product catalog to the commerce service. It is
// implemented by *commerce.Client; ProductsHandler holds nil when commerce is off.
type catalogSyncer interface {
	PutProduct(ctx context.Context, p commerce.CatalogProduct) error
	DeleteProduct(ctx context.Context, productID int64) error
	PutCatalog(ctx context.Context, currency string, products []commerce.CatalogProduct) error
}

// SetCatalogSyncer enables catalog sync. Pass a non-nil syncer only when
// commerce is enabled (a typed nil pointer would count as enabled).
func (h *ProductsHandler) SetCatalogSyncer(s catalogSyncer) { h.syncer = s }

// syncFailedMessage is the 502 text for a Folio write whose commerce push failed.
func syncFailedMessage(err error) string {
	return "Saved, but the shop could not be updated: " + err.Error() + ". Run Resync catalog in Shop settings."
}

// deleteSyncFailedMessage is the 502 text for a delete whose commerce push failed.
func deleteSyncFailedMessage(err error) string {
	return "Deleted, but the shop could not be updated: " + err.Error() + ". Run Resync catalog in Shop settings."
}

// buildCatalogProduct turns a product into the commerce catalog payload. A
// variant title is the product title in each language (falling back to the
// default language), followed by " — " and the option value labels joined by
// " / " in option order, each label falling back the same way. staff (keyed
// by calendar id) decides each booking calendar's active flag: a calendar
// with no staff profile counts as active.
func buildCatalogProduct(p models.Product, langs []string, defaultLang string, staff map[int64]models.Staff) commerce.CatalogProduct {
	titles := map[string]string{}
	for _, t := range p.Translations {
		titles[t.LangCode] = t.Title
	}
	firstTitle := ""
	if len(p.Translations) > 0 {
		firstTitle = p.Translations[0].Title
	}
	pick := func(m map[string]string, lang string) string {
		if v := m[lang]; v != "" {
			return v
		}
		return m[defaultLang]
	}

	var publishedAt *string
	if p.PublishedAt != nil {
		s := p.PublishedAt.UTC().Format(time.RFC3339)
		publishedAt = &s
	}
	out := commerce.CatalogProduct{ProductID: p.ID, Variants: make([]commerce.CatalogVariant, 0, len(p.Variants))}
	for _, v := range p.Variants {
		chosen := map[string]bool{}
		for _, k := range v.ValueKeys {
			chosen[k] = true
		}
		vt := make(map[string]string, len(langs))
		for _, lang := range langs {
			title := pick(titles, lang)
			if title == "" {
				title = firstTitle
			}
			var labels []string
			for _, o := range p.Options {
				for _, val := range o.Values {
					if chosen[val.Key] {
						if l := pick(val.Labels, lang); l != "" {
							labels = append(labels, l)
						}
						break
					}
				}
			}
			if len(labels) > 0 {
				title += " — " + strings.Join(labels, " / ")
			}
			vt[lang] = title
		}
		out.Variants = append(out.Variants, commerce.CatalogVariant{
			VariantID:      v.ID,
			SKU:            v.SKU,
			Titles:         vt,
			PriceMinor:     v.PriceMinor,
			SalePriceMinor: v.SalePriceMinor,
			VATRateBP:      v.VATRateBP,
			Enabled:        v.Enabled,
			PublishedAt:    publishedAt,
		})
	}
	if b := p.Booking; b != nil {
		cb := &commerce.CatalogBooking{
			DurationMin:    b.DurationMin,
			IntervalMin:    b.IntervalMin,
			BufferAfterMin: b.BufferAfterMin,
			ChoosePerson:   b.PersonStep(),
			Calendars:      make([]commerce.CatalogBookingCalendar, 0, len(b.Calendars)),
		}
		for _, c := range b.Calendars {
			// A profile decides; without one, only a product with no person
			// step may offer the calendar (the buyer never sees who it is).
			s, ok := staff[c.CalendarID]
			active := !cb.ChoosePerson
			if ok {
				active = s.Active
			}
			cb.Calendars = append(cb.Calendars, commerce.CatalogBookingCalendar{
				CalendarID: c.CalendarID, FeeMinor: c.FeeMinor, Active: active,
			})
		}
		out.Booking = cb
	}
	return out
}

// languages returns the configured language codes and the default code,
// preferring the "languages" setting over config.yaml.
func (h *ProductsHandler) languages(ctx context.Context) ([]string, string) {
	langs := h.cfg.Languages
	if raw, err := h.repo.GetSetting(ctx, "languages"); err == nil && raw != "" && raw != "null" {
		var stored []config.Language
		if json.Unmarshal([]byte(raw), &stored) == nil && len(stored) > 0 {
			langs = stored
		}
	}
	c := config.Config{Languages: langs}
	def := c.DefaultLanguage().Code
	codes := make([]string, 0, len(langs))
	for _, l := range langs {
		codes = append(codes, l.Code)
	}
	if len(codes) == 0 {
		codes = []string{def}
	}
	return codes, def
}

// syncProduct pushes the product's current state to commerce, or deletes it
// there when it no longer exists. It re-reads the product under syncMu, so
// concurrent saves can't push an older version last. A nil syncer is a no-op.
// The push outlives a cancelled request: the Folio write already happened.
func (h *ProductsHandler) syncProduct(ctx context.Context, id int64) error {
	if h.syncer == nil {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	h.syncMu.Lock()
	defer h.syncMu.Unlock()
	p, err := h.repo.GetProductByID(ctx, id)
	if err != nil {
		return err
	}
	if p == nil {
		return h.syncer.DeleteProduct(ctx, id)
	}
	langs, def := h.languages(ctx)
	staff, err := h.repo.StaffByCalendar(ctx)
	if err != nil {
		return err
	}
	return h.syncer.PutProduct(ctx, buildCatalogProduct(*p, langs, def, staff))
}

// resyncCatalog replaces commerce's whole catalog with every product, drafts
// included, and pushes the shop currency. It returns the product count.
func (h *ProductsHandler) resyncCatalog(ctx context.Context) (int, error) {
	if h.syncer == nil {
		return 0, nil
	}
	h.syncMu.Lock()
	defer h.syncMu.Unlock()
	langs, def := h.languages(ctx)
	// Load every id first, so a delete during the resync can't shift a page
	// and skip a product; a product deleted meanwhile is simply left out.
	ids, err := h.repo.ListAllProductIDs(ctx)
	if err != nil {
		return 0, err
	}
	staff, err := h.repo.StaffByCalendar(ctx)
	if err != nil {
		return 0, err
	}
	products := make([]commerce.CatalogProduct, 0, len(ids))
	for _, id := range ids {
		p, err := h.repo.GetProductByID(ctx, id)
		if err != nil {
			return 0, err
		}
		if p != nil {
			products = append(products, buildCatalogProduct(*p, langs, def, staff))
		}
	}
	if err := h.syncer.PutCatalog(ctx, h.loadShop(ctx).Currency, products); err != nil {
		return 0, err
	}
	return len(products), nil
}

// ResyncCatalog — POST /admin/shop-resync
func (h *ProductsHandler) ResyncCatalog(c echo.Context) error {
	if h.syncer == nil {
		return respondError(c, http.StatusNotFound, "the shop service is not enabled")
	}
	n, err := h.resyncCatalog(context.WithoutCancel(c.Request().Context()))
	if err != nil {
		return respondError(c, http.StatusBadGateway, "The shop could not be updated: "+err.Error())
	}
	return c.JSON(http.StatusOK, map[string]int{"products": n})
}

// ResyncShopSettings is the settings hook for a saved "shop" key: a full
// resync, which also pushes the currency.
func (h *ProductsHandler) ResyncShopSettings(ctx context.Context) error {
	_, err := h.resyncCatalog(ctx)
	return err
}

// StartupCatalogResync runs a full resync in the background, retrying every
// 2 s for up to 60 s while commerce starts, and logs the outcome.
func (h *ProductsHandler) StartupCatalogResync() {
	go func() { _ = h.resyncWithRetry(context.Background(), 2*time.Second, 60*time.Second) }()
}

// resyncWithRetry retries a full resync every `every` until it succeeds or the
// next attempt would start after `limit`; it returns the last error.
func (h *ProductsHandler) resyncWithRetry(ctx context.Context, every, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for {
		n, err := h.resyncCatalog(ctx)
		if err == nil {
			log.Printf("commerce: catalog resynced (%d products)", n)
			return nil
		}
		if time.Now().Add(every).After(deadline) {
			log.Printf("commerce: startup catalog resync failed, giving up: %v (run Resync catalog in Shop settings)", err)
			return err
		}
		time.Sleep(every)
	}
}
