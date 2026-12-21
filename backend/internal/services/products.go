package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"folio/internal/changes"
	"folio/internal/models"
)

// ── Product entity ────────────────────────────────────────────────────────────

// productState is a product as change sets snapshot it: everything but the
// timestamps. Variant ids are kept, so a restore gives them back.
type productState struct {
	ID           int64                       `json:"id"`
	IsFeatured   bool                        `json:"is_featured"`
	PublishedAt  *time.Time                  `json:"published_at"`
	Translations []models.ProductTranslation `json:"translations"`
	Images       []string                    `json:"images"`
	CategoryIDs  []int64                     `json:"category_ids"`
	Options      []models.ProductOption      `json:"options"`
	Variants     []models.ProductVariant     `json:"variants"`
	Booking      *models.ProductBooking      `json:"booking"`
}

func productRef(id int64) changes.Ref {
	return changes.Ref{Type: changes.Product, Key: strconv.FormatInt(id, 10)}
}

func (c *Core) registerProducts() {
	c.register(changes.Product, entityKind{
		state: func(ctx context.Context, r *models.Repository, key string) ([]byte, bool, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return nil, false, err
			}
			p, err := r.GetProductByID(ctx, id)
			if err != nil || p == nil {
				return nil, false, err
			}
			b, err := json.Marshal(productState{
				ID: p.ID, IsFeatured: p.IsFeatured, PublishedAt: p.PublishedAt,
				Translations: p.Translations, Images: p.Images, CategoryIDs: p.CategoryIDs,
				Options: p.Options, Variants: p.Variants, Booking: p.Booking,
			})
			return b, err == nil, err
		},
		restore: func(ctx context.Context, r *models.Repository, key string, before []byte, exists bool) (string, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return "", err
			}
			if !exists {
				return "", r.DeleteProduct(ctx, id)
			}
			var s productState
			if err := json.Unmarshal(before, &s); err != nil {
				return "", fmt.Errorf("product %d snapshot: %w", id, err)
			}
			return "", r.RestoreProduct(ctx, models.Product{
				ID: id, IsFeatured: s.IsFeatured, PublishedAt: s.PublishedAt,
				Translations: s.Translations, Images: s.Images, CategoryIDs: s.CategoryIDs,
				Options: s.Options, Variants: s.Variants, Booking: s.Booking,
			})
		},
		// Commerce must match the restored product (or forget a removed one).
		afterRestore: func(ctx context.Context, key string) error {
			id, err := parseEntityID(key)
			if err != nil {
				return err
			}
			return c.syncProduct(ctx, id)
		},
	})
}

// trackCategories snapshots the categories whose product links the write
// changes: a category's state includes its products.
func trackCategories(w *Writer, before, after []int64) error {
	for _, id := range symmetricDiff(before, after) {
		if err := w.Track(categoryRef(id)); err != nil {
			return err
		}
	}
	return nil
}

func symmetricDiff(a, b []int64) []int64 {
	var out []int64
	for _, id := range a {
		if !slices.Contains(b, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	for _, id := range b {
		if !slices.Contains(a, id) && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// ── Validation ────────────────────────────────────────────────────────────────

// validateProduct checks a product payload; the error text is user-facing.
func validateProduct(p models.Product) error {
	if len(p.Translations) == 0 {
		return Invalid("at least one translation is required")
	}
	for _, t := range p.Translations {
		if t.Slug == "" || t.Title == "" {
			return Invalid(fmt.Sprintf("translation %q requires slug and title", t.LangCode))
		}
		if msg := ReservedItemSlugError(t.Slug); msg != "" {
			return Invalid(msg)
		}
	}
	if len(p.Variants) == 0 {
		return Invalid("at least one variant is required")
	}
	if p.Booking != nil {
		if err := validateBooking(p); err != nil {
			return err
		}
	}

	// Value keys are unique across the whole product (variants reference
	// them without the option), and an option without values can't be picked.
	valueKeys := map[string]bool{}
	for _, o := range p.Options {
		if len(o.Values) == 0 {
			return Invalid("every option needs at least one value")
		}
		for _, val := range o.Values {
			if valueKeys[val.Key] {
				return Invalid("option values must be unique")
			}
			valueKeys[val.Key] = true
		}
	}

	skus := map[string]bool{}
	for _, v := range p.Variants {
		sku := strings.TrimSpace(v.SKU)
		if sku == "" || skus[sku] {
			return Invalid("every variant needs a unique SKU")
		}
		skus[sku] = true
	}
	for _, v := range p.Variants {
		if v.PriceMinor < 0 || (v.SalePriceMinor != nil && *v.SalePriceMinor < 0) {
			return Invalid("prices cannot be negative")
		}
		if v.SalePriceMinor != nil && *v.SalePriceMinor >= v.PriceMinor {
			return Invalid("sale price must be lower than the regular price")
		}
		if v.VATRateBP < 0 || v.VATRateBP > 10000 {
			return Invalid("invalid VAT rate")
		}
	}

	optionValues := make([]map[string]bool, len(p.Options))
	for i, o := range p.Options {
		optionValues[i] = map[string]bool{}
		for _, val := range o.Values {
			optionValues[i][val.Key] = true
		}
	}
	combos := map[string]bool{}
	for _, v := range p.Variants {
		if len(v.ValueKeys) != len(p.Options) {
			return Invalid("each variant must pick one value of every option")
		}
		// Exactly one of the variant's keys must belong to each option, and
		// every key must belong to some option.
		for _, vals := range optionValues {
			n := 0
			for _, k := range v.ValueKeys {
				if vals[k] {
					n++
				}
			}
			if n != 1 {
				return Invalid("each variant must pick one value of every option")
			}
		}
		sorted := slices.Clone(v.ValueKeys)
		slices.Sort(sorted)
		key := strings.Join(sorted, "\x00")
		if combos[key] {
			return Invalid("two variants have the same options")
		}
		combos[key] = true
	}

	if p.PublishedAt != nil {
		enabled := false
		for _, v := range p.Variants {
			if v.Enabled {
				enabled = true
				break
			}
		}
		if !enabled {
			return Invalid("a published product needs at least one enabled variant")
		}
	}
	return nil
}

// validateBooking checks a bookable product's settings. Each message starts
// with the field it is about.
func validateBooking(p models.Product) error {
	b := p.Booking
	if len(p.Options) > 0 || len(p.Variants) != 1 {
		return Invalid("booking.variants: a bookable product has exactly one variant and no options")
	}
	if b.DurationMin < 1 || b.DurationMin > 1440 {
		return Invalid("booking.duration_min: the duration must be 1 to 1440 minutes")
	}
	if b.IntervalMin < 5 || b.IntervalMin > 1440 {
		return Invalid("booking.interval_min: the start interval must be 5 to 1440 minutes")
	}
	if b.BufferAfterMin < 0 || b.BufferAfterMin > 240 {
		return Invalid("booking.buffer_after_min: the buffer must be 0 to 240 minutes")
	}
	if len(b.Calendars) == 0 {
		return Invalid("booking.calendars: link at least one calendar")
	}
	seen := map[int64]bool{}
	for _, c := range b.Calendars {
		if c.CalendarID <= 0 {
			return Invalid("booking.calendars: invalid calendar id")
		}
		if seen[c.CalendarID] {
			return Invalid(fmt.Sprintf("booking.calendars: calendar %d is linked twice", c.CalendarID))
		}
		seen[c.CalendarID] = true
		if c.FeeMinor < 0 {
			return Invalid("booking.fee_minor: fees cannot be negative")
		}
	}
	return nil
}

// checkBookingStaff refuses (422) a product whose person step shows a
// calendar that has no staff profile to show for it.
func checkBookingStaff(ctx context.Context, r *models.Repository, p models.Product) error {
	if p.Booking == nil || !p.Booking.PersonStep() {
		return nil
	}
	staff, err := r.StaffByCalendar(ctx)
	if err != nil {
		return internalError("failed to load staff", err)
	}
	for _, c := range p.Booking.Calendars {
		if _, ok := staff[c.CalendarID]; !ok {
			return Invalid(fmt.Sprintf("booking.calendars: calendar %d has no staff profile; the person step needs one for every calendar", c.CalendarID))
		}
	}
	return nil
}

// checkProductSlugs refuses (409) a slug another product uses.
func checkProductSlugs(ctx context.Context, r *models.Repository, p models.Product, excludeID int64) error {
	for _, t := range p.Translations {
		conflict, err := r.ProductSlugConflictExists(ctx, t.Slug, t.LangCode, excludeID)
		if err != nil {
			return internalError("failed to check slug uniqueness", err)
		}
		if conflict {
			return Conflict(fmt.Sprintf("slug %q already used in language %q", t.Slug, t.LangCode))
		}
	}
	return nil
}

const duplicateSKUMessage = "SKU already used by another product"

// loadProduct reads a product in a write, as the result to return.
func loadProduct(ctx context.Context, r *models.Repository, id int64) (*models.Product, error) {
	p, err := r.GetProductByID(ctx, id)
	if err != nil {
		return nil, internalError("failed to load product", err)
	}
	if p == nil {
		return nil, internalError("failed to load product", errors.New("product vanished"))
	}
	return p, nil
}

// ── Products ──────────────────────────────────────────────────────────────────

// ListProducts returns a page of products, drafts included; categoryID 0
// means every category.
func (c *Core) ListProducts(ctx context.Context, limit, offset int, categoryID int64) ([]models.Product, int, error) {
	items, total, err := c.repo.ListAllProducts(ctx, limit, offset, categoryID)
	if err != nil {
		return nil, 0, internalError("failed to load products", err)
	}
	if items == nil {
		items = []models.Product{}
	}
	return items, total, nil
}

// GetProduct returns the product, or a not-found error.
func (c *Core) GetProduct(ctx context.Context, id int64) (*models.Product, error) {
	p, err := c.repo.GetProductByID(ctx, id)
	if err != nil {
		return nil, internalError("failed to load product", err)
	}
	if p == nil {
		return nil, NotFound("product not found")
	}
	return p, nil
}

// normalizeProduct normalizes, for an agent without the code scope, product
// descriptions (rendered as HTML) that differ from existing (nil when new),
// then re-checks the result.
func normalizeProduct(ctx context.Context, p *models.Product, existing *models.Product) error {
	old := map[string]string{}
	if existing != nil {
		for _, t := range existing.Translations {
			old[t.LangCode] = t.Description
		}
	}
	p.Translations = slices.Clone(p.Translations)
	for i := range p.Translations {
		t := &p.Translations[i]
		if err := normalizeFields(ctx, []*string{&t.Description}, []string{old[t.LangCode]}); err != nil {
			return err
		}
	}
	var prev any
	if existing != nil {
		prev = existing
	}
	return checkNoScript(ctx, "product", p, prev)
}

// CreateProduct stores a new product and pushes it to commerce. A failed push
// is a *SyncError carrying the stored product (a warning for agents). REST
// rebuilds the site itself; agents get a build here.
func (c *Core) CreateProduct(ctx context.Context, p models.Product) (*models.Product, WriteResult, error) {
	if err := validateProduct(p); err != nil {
		return nil, WriteResult{}, err
	}
	p.ID = 0
	if err := checkNoScript(ctx, "product", p, nil); err != nil {
		return nil, WriteResult{}, err
	}
	if err := normalizeProduct(ctx, &p, nil); err != nil {
		return nil, WriteResult{}, err
	}
	var created *models.Product
	res, err := c.write(ctx, func(w *Writer) error {
		if err := checkBookingStaff(ctx, w.Repo, p); err != nil {
			return err
		}
		if err := checkProductSlugs(ctx, w.Repo, p, 0); err != nil {
			return err
		}
		if err := trackCategories(w, nil, p.CategoryIDs); err != nil {
			return err
		}
		id, err := w.Repo.CreateProduct(ctx, p)
		if err != nil {
			if errors.Is(err, models.ErrDuplicateSKU) {
				return Conflict(duplicateSKUMessage)
			}
			return internalError("failed to create product", err)
		}
		if err := w.Created(productRef(id)); err != nil {
			return err
		}
		created, err = loadProduct(ctx, w.Repo, id)
		return err
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	syncErr := c.syncProduct(ctx, created.ID)
	c.startBuild(ctx, &res, false)
	return created, res, syncResult(ctx, &res, syncErr, false, created)
}

// UpdateProduct saves p over the stored product when knownUpdatedAt (SQLite
// datetime layout) still matches, and pushes it to commerce. Variants with an
// id of the product are updated, id 0 adds one, the rest are deleted.
func (c *Core) UpdateProduct(ctx context.Context, p models.Product, knownUpdatedAt string) (*models.Product, WriteResult, error) {
	return c.updateProduct(ctx, p, knownUpdatedAt, "")
}

// updateProduct is UpdateProduct; with baseVersion set (UpdateProductFrom)
// it checks the stored product's version instead of knownUpdatedAt.
func (c *Core) updateProduct(ctx context.Context, p models.Product, knownUpdatedAt, baseVersion string) (*models.Product, WriteResult, error) {
	if err := validateProduct(p); err != nil {
		return nil, WriteResult{}, err
	}
	var updated *models.Product
	res, err := c.write(ctx, func(w *Writer) error {
		existing, err := w.Repo.GetProductByID(ctx, p.ID)
		if err != nil {
			return internalError("failed to load product", err)
		}
		if existing == nil {
			return NotFound("product not found")
		}
		if baseVersion != "" {
			if err := staleUnless(ProductVersion(existing), baseVersion); err != nil {
				return err
			}
			knownUpdatedAt = existing.UpdatedAt.UTC().Format(sqliteLayout)
		}
		if err := checkNoScript(ctx, "product", p, existing); err != nil {
			return err
		}
		if err := normalizeProduct(ctx, &p, existing); err != nil {
			return err
		}
		if err := checkBookingStaff(ctx, w.Repo, p); err != nil {
			return err
		}
		if err := checkProductSlugs(ctx, w.Repo, p, p.ID); err != nil {
			return err
		}
		if err := w.Track(productRef(p.ID)); err != nil {
			return err
		}
		if err := trackCategories(w, existing.CategoryIDs, p.CategoryIDs); err != nil {
			return err
		}
		if err := w.Repo.UpdateProduct(ctx, p, knownUpdatedAt); err != nil {
			switch {
			case errors.Is(err, models.ErrStaleWrite):
				return Conflict(StaleWriteMessage)
			case errors.Is(err, models.ErrDuplicateSKU):
				return Conflict(duplicateSKUMessage)
			}
			return internalError("failed to update product", err)
		}
		updated, err = loadProduct(ctx, w.Repo, p.ID)
		return err
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	syncErr := c.syncProduct(ctx, updated.ID)
	c.startBuild(ctx, &res, false)
	return updated, res, syncResult(ctx, &res, syncErr, false, updated)
}

// DeleteProduct deletes a product and removes it from commerce.
func (c *Core) DeleteProduct(ctx context.Context, id int64) (WriteResult, error) {
	res, err := c.write(ctx, func(w *Writer) error {
		existing, err := w.Repo.GetProductByID(ctx, id)
		if err != nil {
			return internalError("failed to load product", err)
		}
		if existing == nil {
			return NotFound("product not found")
		}
		if err := w.Track(productRef(id)); err != nil {
			return err
		}
		if err := trackCategories(w, existing.CategoryIDs, nil); err != nil {
			return err
		}
		if err := w.Repo.DeleteProduct(ctx, id); err != nil {
			return internalError("failed to delete product", err)
		}
		return nil
	})
	if err != nil {
		return WriteResult{}, err
	}
	syncErr := c.syncProduct(ctx, id)
	c.startBuild(ctx, &res, false)
	return res, syncResult(ctx, &res, syncErr, true, nil)
}
