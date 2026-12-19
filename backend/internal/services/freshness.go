package services

import (
	"context"
	"encoding/json"

	"folio/internal/blocks"
	"folio/internal/changes"
	"folio/internal/models"
)

// Freshness tokens for agent writes that replace a whole record (or a whole
// field) with state the agent read earlier. A read returns the record's
// version; the write passes it back as its base, and the write is refused
// with Conflict(StaleWriteMessage) when the stored record no longer has that
// version, so an edit made in between (e.g. by the owner in the admin) is
// not silently overwritten. The check runs inside the write's transaction.
//
// A version is a hash of the record's content, not its updated_at: updated_at
// has one-second resolution, so an edit in the same second as the read would
// go unnoticed, and a save that changes nothing does not make a read stale.

// ProductVersion is the freshness token of a stored product.
func ProductVersion(p *models.Product) string {
	if p == nil {
		return changes.Hash(nil, false)
	}
	b, err := json.Marshal(productState{
		ID: p.ID, IsFeatured: p.IsFeatured, PublishedAt: p.PublishedAt,
		Translations: p.Translations, Images: p.Images, CategoryIDs: p.CategoryIDs,
		Options: p.Options, Variants: p.Variants, Booking: p.Booking,
	})
	if err != nil {
		return ""
	}
	return changes.Hash(b, true)
}

// ArticleVersion is the freshness token of a stored article.
func ArticleVersion(a *models.Article) string {
	if a == nil {
		return changes.Hash(nil, false)
	}
	b, err := json.Marshal(articleState{
		ID: a.ID, IsFeatured: a.IsFeatured, CoverImagePath: a.CoverImagePath,
		PublishedAt: a.PublishedAt, Translations: a.Translations,
	})
	if err != nil {
		return ""
	}
	return changes.Hash(b, true)
}

// TreeVersion is the freshness token of a block tree: Tree.Hash.
func TreeVersion(bs []blocks.Block) string {
	if bs == nil {
		bs = []blocks.Block{}
	}
	return treeHash(bs)
}

// SettingVersion is the freshness token of a stored setting value (as
// GetSetting returns it; null or empty means not stored).
func SettingVersion(raw json.RawMessage) string {
	if isEmptyJSON(raw) {
		return changes.Hash(nil, false)
	}
	return changes.Hash(raw, true)
}

// sqliteLayout is the layout of stored updated_at values, which the
// knownUpdatedAt of optimistic writes compares against.
const sqliteLayout = "2006-01-02 15:04:05"

// staleUnless refuses a write whose base version is not the current one.
func staleUnless(current, base string) error {
	if current != base {
		return Conflict(StaleWriteMessage)
	}
	return nil
}

// UpdateProductFrom saves p over the stored product like UpdateProduct, when
// the stored product's ProductVersion is still baseVersion.
func (c *Core) UpdateProductFrom(ctx context.Context, p models.Product, baseVersion string) (*models.Product, WriteResult, error) {
	return c.updateProduct(ctx, p, "", baseVersion)
}

// UpdateArticleFrom saves a over the stored article like UpdateArticle, when
// the stored article's ArticleVersion is still baseVersion.
func (c *Core) UpdateArticleFrom(ctx context.Context, a models.Article, baseVersion string) (*models.Article, WriteResult, error) {
	return c.updateArticle(ctx, a, "", baseVersion)
}

// SetSettingFrom replaces one setting like SetSetting, when the stored value's
// SettingVersion is still baseVersion.
func (c *Core) SetSettingFrom(ctx context.Context, key string, value json.RawMessage, baseVersion string) (json.RawMessage, WriteResult, error) {
	var v any
	if err := decodeJSON(value, &v); err != nil {
		return nil, WriteResult{}, Invalid(key + ": invalid JSON: " + err.Error())
	}
	return c.putSetting(ctx, key, func(stored json.RawMessage) (json.RawMessage, error) {
		if err := staleUnless(SettingVersion(stored), baseVersion); err != nil {
			return nil, err
		}
		return encodeValue(v)
	})
}

// PatchSettingFrom applies patch to one setting like PatchSetting, when the
// stored value's SettingVersion is still baseVersion.
func (c *Core) PatchSettingFrom(ctx context.Context, key string, patch json.RawMessage, baseVersion string) (json.RawMessage, WriteResult, error) {
	var p any
	if err := decodeJSON(patch, &p); err != nil {
		return nil, WriteResult{}, Invalid("patch: invalid JSON: " + err.Error())
	}
	return c.putSetting(ctx, key, func(stored json.RawMessage) (json.RawMessage, error) {
		if err := staleUnless(SettingVersion(stored), baseVersion); err != nil {
			return nil, err
		}
		var target any
		if stored != nil && decodeJSON(stored, &target) != nil {
			target = nil // an unreadable stored value is replaced
		}
		return encodeValue(blocks.MergePatch(target, p))
	})
}
