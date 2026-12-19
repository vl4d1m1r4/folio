package services

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"

	"folio/internal/actor"
	"folio/internal/commerce"
	"folio/internal/config"
	"folio/internal/models"
)

// CatalogSyncer pushes the product catalog to the commerce service. It is
// implemented by *commerce.Client; the Core holds nil when commerce is off.
type CatalogSyncer interface {
	PutProduct(ctx context.Context, p commerce.CatalogProduct) error
	DeleteProduct(ctx context.Context, productID int64) error
	PutCatalog(ctx context.Context, currency string, products []commerce.CatalogProduct) error
}

// SetCatalogSyncer enables catalog sync. Pass a non-nil syncer only when
// commerce is enabled (a typed nil pointer would count as enabled). Call it
// during wiring only.
func (c *Core) SetCatalogSyncer(s CatalogSyncer) { c.syncer = s }

// SyncError is a catalog write that was stored but whose commerce push
// failed. Product is the stored product (nil for deletes and staff writes).
// Agents get the message as a warning on a successful result instead.
type SyncError struct {
	Err     error
	Product *models.Product
}

func (e *SyncError) Error() string { return "commerce sync: " + e.Err.Error() }
func (e *SyncError) Unwrap() error { return e.Err }

// DeleteSyncFailedMessage is the text for a delete whose commerce push failed.
func DeleteSyncFailedMessage(err error) string {
	return "Deleted, but the shop could not be updated: " + err.Error() + ". Run Resync catalog in Shop settings."
}

// syncResult turns a failed push into the caller's outcome: a warning on res
// for agents, a *SyncError for everyone else.
func syncResult(ctx context.Context, res *WriteResult, syncErr error, deleted bool, p *models.Product) error {
	if syncErr == nil {
		return nil
	}
	if actor.From(ctx).Kind == actor.Agent {
		msg := SyncFailedMessage(syncErr)
		if deleted {
			msg = DeleteSyncFailedMessage(syncErr)
		}
		res.Warnings = append(res.Warnings, msg)
		return nil
	}
	return &SyncError{Err: syncErr, Product: p}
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

// catalogLanguages returns the configured language codes and the default
// code, preferring the "languages" setting over config.yaml. r is the
// repository to read through (the write's transaction when inside one).
func (c *Core) catalogLanguages(ctx context.Context, r *models.Repository) ([]string, string) {
	var langs []config.Language
	if c.siteConfig != nil {
		langs = c.siteConfig.Languages
	}
	if raw, err := r.GetSetting(ctx, "languages"); err == nil && raw != "" && raw != "null" {
		var stored []config.Language
		if json.Unmarshal([]byte(raw), &stored) == nil && len(stored) > 0 {
			langs = stored
		}
	}
	cfg := config.Config{Languages: langs}
	def := cfg.DefaultLanguage().Code
	codes := make([]string, 0, len(langs))
	for _, l := range langs {
		codes = append(codes, l.Code)
	}
	if len(codes) == 0 {
		codes = []string{def}
	}
	return codes, def
}

// shopCurrency is the shop setting's currency: MKD when unset or invalid.
func (c *Core) shopCurrency(ctx context.Context) string {
	const fallback = "MKD"
	raw, err := c.repo.GetSetting(ctx, "shop")
	if err != nil || raw == "" {
		return fallback
	}
	var s struct {
		Currency string `json:"currency"`
	}
	s.Currency = fallback
	if json.Unmarshal([]byte(raw), &s) != nil || !ValidCurrency(s.Currency) {
		return fallback
	}
	return s.Currency
}

// syncProduct pushes the product's current state to commerce, or deletes it
// there when it no longer exists. It re-reads the product under syncMu, so
// concurrent saves can't push an older version last. A nil syncer is a no-op.
// The push outlives a cancelled request: the Folio write already happened.
// Call it after the write has committed.
func (c *Core) syncProduct(ctx context.Context, id int64) error {
	if c.syncer == nil {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	c.syncMu.Lock()
	defer c.syncMu.Unlock()
	p, err := c.repo.GetProductByID(ctx, id)
	if err != nil {
		return err
	}
	if p == nil {
		return c.syncer.DeleteProduct(ctx, id)
	}
	langs, def := c.catalogLanguages(ctx, c.repo)
	staff, err := c.repo.StaffByCalendar(ctx)
	if err != nil {
		return err
	}
	return c.syncer.PutProduct(ctx, buildCatalogProduct(*p, langs, def, staff))
}

// syncCalendarProducts pushes every product bookable with any of the given
// calendars, once each. It keeps going after a failure and returns the first.
func (c *Core) syncCalendarProducts(ctx context.Context, calendarIDs ...int64) error {
	if c.syncer == nil {
		return nil
	}
	seen := map[int64]bool{}
	var first error
	for _, cal := range calendarIDs {
		ids, err := c.repo.ProductIDsUsingCalendar(ctx, cal)
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			if err := c.syncProduct(ctx, id); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

// CatalogSyncEnabled reports whether a catalog syncer is set.
func (c *Core) CatalogSyncEnabled() bool { return c.syncer != nil }

// ResyncCatalog replaces commerce's whole catalog with every product, drafts
// included, and pushes the shop currency. It returns the product count; a
// nil syncer is a no-op.
func (c *Core) ResyncCatalog(ctx context.Context) (int, error) {
	if c.syncer == nil {
		return 0, nil
	}
	c.syncMu.Lock()
	defer c.syncMu.Unlock()
	langs, def := c.catalogLanguages(ctx, c.repo)
	// Load every id first, so a delete during the resync can't shift a page
	// and skip a product; a product deleted meanwhile is simply left out.
	ids, err := c.repo.ListAllProductIDs(ctx)
	if err != nil {
		return 0, err
	}
	staff, err := c.repo.StaffByCalendar(ctx)
	if err != nil {
		return 0, err
	}
	products := make([]commerce.CatalogProduct, 0, len(ids))
	for _, id := range ids {
		p, err := c.repo.GetProductByID(ctx, id)
		if err != nil {
			return 0, err
		}
		if p != nil {
			products = append(products, buildCatalogProduct(*p, langs, def, staff))
		}
	}
	if err := c.syncer.PutCatalog(ctx, c.shopCurrency(ctx), products); err != nil {
		return 0, err
	}
	return len(products), nil
}

// StartupCatalogResync runs a full resync in the background, retrying every
// 2 s for up to 60 s while commerce starts, and logs the outcome.
func (c *Core) StartupCatalogResync() {
	go func() { _ = c.ResyncWithRetry(context.Background(), 2*time.Second, 60*time.Second) }()
}

// ResyncWithRetry retries a full resync every `every` until it succeeds or the
// next attempt would start after `limit`; it returns the last error.
func (c *Core) ResyncWithRetry(ctx context.Context, every, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for {
		n, err := c.ResyncCatalog(ctx)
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
