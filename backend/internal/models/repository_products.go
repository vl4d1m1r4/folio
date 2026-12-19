package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func mapJSON(m map[string]string) string {
	if m == nil {
		return "{}"
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func parseMapJSON(s string) map[string]string {
	m := map[string]string{}
	_ = json.Unmarshal([]byte(s), &m)
	if m == nil {
		m = map[string]string{}
	}
	return m
}

// mapProductErr converts a SQLite SKU uniqueness violation to ErrDuplicateSKU.
func mapProductErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "product_variants.sku") {
		return ErrDuplicateSKU
	}
	return err
}

// CreateProduct inserts a product with all its children in one transaction.
func (r *Repository) CreateProduct(ctx context.Context, p Product) (int64, error) {
	var result int64
	err := r.InTx(ctx, func(t *Repository) error {
		tx := t.q

		res, err := tx.ExecContext(ctx,
			`INSERT INTO products (is_featured, published_at) VALUES (?, ?)`,
			boolToInt(p.IsFeatured), timePtrToStr(p.PublishedAt))
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if err := writeProductChildren(ctx, tx, id, p); err != nil {
			return err
		}
		if err := writeProductVariants(ctx, tx, id, p.Variants); err != nil {
			return err
		}
		if err := writeProductBooking(ctx, tx, id, p.Booking); err != nil {
			return err
		}
		result = id
		return nil
	})
	return result, err
}

// writeProductChildren upserts translations and replaces images, category
// links, options and option values.
func writeProductChildren(ctx context.Context, tx DBTX, id int64, p Product) error {
	for _, t := range p.Translations {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO product_translations
				(product_id, lang_code, slug, title, excerpt, description, meta_title, meta_description)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(product_id, lang_code) DO UPDATE SET
				slug=excluded.slug, title=excluded.title, excerpt=excluded.excerpt,
				description=excluded.description,
				meta_title=excluded.meta_title, meta_description=excluded.meta_description`,
			id, t.LangCode, t.Slug, t.Title, t.Excerpt, t.Description, t.MetaTitle, t.MetaDescription,
		); err != nil {
			return fmt.Errorf("upsert translation %s: %w", t.LangCode, err)
		}
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM product_images WHERE product_id = ?`, id); err != nil {
		return err
	}
	for i, path := range p.Images {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO product_images (product_id, path, sort) VALUES (?, ?, ?)`, id, path, i); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM product_category_links WHERE product_id = ?`, id); err != nil {
		return err
	}
	for _, cid := range p.CategoryIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO product_category_links (product_id, category_id) VALUES (?, ?)`, id, cid); err != nil {
			return fmt.Errorf("link category %d: %w", cid, err)
		}
	}

	// Deleting options cascades to their values.
	if _, err := tx.ExecContext(ctx, `DELETE FROM product_options WHERE product_id = ?`, id); err != nil {
		return err
	}
	for _, o := range p.Options {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO product_options (product_id, key, sort, names) VALUES (?, ?, ?, ?)`,
			id, o.Key, o.Sort, mapJSON(o.Names))
		if err != nil {
			return fmt.Errorf("insert option %s: %w", o.Key, err)
		}
		oid, err := res.LastInsertId()
		if err != nil {
			return err
		}
		for _, v := range o.Values {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO product_option_values (option_id, product_id, key, sort, labels) VALUES (?, ?, ?, ?, ?)`,
				oid, id, v.Key, v.Sort, mapJSON(v.Labels)); err != nil {
				return fmt.Errorf("insert option value %s: %w", v.Key, err)
			}
		}
	}
	return nil
}

// writeProductVariants updates variants whose ID belongs to the product,
// inserts ID-0 variants, deletes the rest, and rebuilds variant values.
func writeProductVariants(ctx context.Context, tx DBTX, id int64, variants []ProductVariant) error {
	existing := map[int64]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM product_variants WHERE product_id = ?`, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var vid int64
		if err := rows.Scan(&vid); err != nil {
			rows.Close()
			return err
		}
		existing[vid] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	keep := map[int64]bool{}
	for _, v := range variants {
		if v.ID != 0 && existing[v.ID] {
			keep[v.ID] = true
		}
	}
	for vid := range existing {
		if !keep[vid] {
			if _, err := tx.ExecContext(ctx, `DELETE FROM product_variants WHERE id = ?`, vid); err != nil {
				return err
			}
		}
	}

	for _, v := range variants {
		var sale any
		if v.SalePriceMinor != nil {
			sale = *v.SalePriceMinor
		}
		vid := v.ID
		if vid != 0 && existing[vid] {
			if _, err := tx.ExecContext(ctx, `
				UPDATE product_variants
				SET sku=?, price_minor=?, sale_price_minor=?, vat_rate_bp=?, enabled=?, sort=?
				WHERE id=? AND product_id=?`,
				v.SKU, v.PriceMinor, sale, v.VATRateBP, boolToInt(v.Enabled), v.Sort, vid, id); err != nil {
				return mapProductErr(err)
			}
		} else {
			res, err := tx.ExecContext(ctx, `
				INSERT INTO product_variants
					(product_id, sku, price_minor, sale_price_minor, vat_rate_bp, enabled, sort)
				VALUES (?, ?, ?, ?, ?, ?, ?)`,
				id, v.SKU, v.PriceMinor, sale, v.VATRateBP, boolToInt(v.Enabled), v.Sort)
			if err != nil {
				return mapProductErr(err)
			}
			if vid, err = res.LastInsertId(); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM product_variant_values WHERE variant_id = ?`, vid); err != nil {
			return err
		}
		for _, k := range v.ValueKeys {
			if _, err := tx.ExecContext(ctx,
				`INSERT OR IGNORE INTO product_variant_values (variant_id, value_key) VALUES (?, ?)`, vid, k); err != nil {
				return err
			}
		}
	}
	return nil
}

// writeProductBooking replaces the product's booking settings and calendar
// links; a nil booking removes both.
func writeProductBooking(ctx context.Context, tx DBTX, id int64, b *ProductBooking) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM product_calendars WHERE product_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM product_booking WHERE product_id = ?`, id); err != nil {
		return err
	}
	if b == nil {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO product_booking (product_id, duration_min, interval_min, buffer_after_min, choose_person)
		VALUES (?, ?, ?, ?, ?)`,
		id, b.DurationMin, b.IntervalMin, b.BufferAfterMin, boolToInt(b.ChoosePerson)); err != nil {
		return err
	}
	for i, c := range b.Calendars {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO product_calendars (product_id, calendar_id, fee_minor, sort) VALUES (?, ?, ?, ?)`,
			id, c.CalendarID, c.FeeMinor, i); err != nil {
			return fmt.Errorf("link calendar %d: %w", c.CalendarID, err)
		}
	}
	return nil
}

// loadProductBooking returns the product's booking settings, nil when it is
// not bookable.
func (r *Repository) loadProductBooking(ctx context.Context, id int64) (*ProductBooking, error) {
	b := &ProductBooking{Calendars: []ProductCalendar{}}
	var choose int
	err := r.q.QueryRowContext(ctx, `
		SELECT duration_min, interval_min, buffer_after_min, choose_person
		FROM product_booking WHERE product_id = ?`, id,
	).Scan(&b.DurationMin, &b.IntervalMin, &b.BufferAfterMin, &choose)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b.ChoosePerson = choose != 0
	rows, err := r.q.QueryContext(ctx,
		`SELECT calendar_id, fee_minor FROM product_calendars WHERE product_id = ? ORDER BY sort, calendar_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c ProductCalendar
		if err := rows.Scan(&c.CalendarID, &c.FeeMinor); err != nil {
			return nil, err
		}
		b.Calendars = append(b.Calendars, c)
	}
	return b, rows.Err()
}

// GetProductByID returns the product with all children, or nil,nil when absent.
func (r *Repository) GetProductByID(ctx context.Context, id int64) (*Product, error) {
	p := new(Product)
	var featured int
	var pub sql.NullString
	var created, updated string
	err := r.q.QueryRowContext(ctx,
		`SELECT id, is_featured, published_at, created_at, updated_at FROM products WHERE id = ?`, id,
	).Scan(&p.ID, &featured, &pub, &created, &updated)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.IsFeatured = featured != 0
	p.PublishedAt = parseDateTimePtr(pub)
	p.CreatedAt = parseDateTime(created)
	p.UpdatedAt = parseDateTime(updated)
	if err := r.loadProductChildren(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func (r *Repository) loadProductChildren(ctx context.Context, p *Product) error {
	p.Translations = []ProductTranslation{}
	p.Images = []string{}
	p.CategoryIDs = []int64{}
	p.Options = []ProductOption{}
	p.Variants = []ProductVariant{}

	rows, err := r.q.QueryContext(ctx, `
		SELECT lang_code, slug, title, excerpt, description, meta_title, meta_description
		FROM product_translations WHERE product_id = ? ORDER BY id`, p.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var t ProductTranslation
		if err := rows.Scan(&t.LangCode, &t.Slug, &t.Title, &t.Excerpt, &t.Description, &t.MetaTitle, &t.MetaDescription); err != nil {
			rows.Close()
			return err
		}
		p.Translations = append(p.Translations, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	rows, err = r.q.QueryContext(ctx, `SELECT path FROM product_images WHERE product_id = ? ORDER BY sort, id`, p.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return err
		}
		p.Images = append(p.Images, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	rows, err = r.q.QueryContext(ctx, `SELECT category_id FROM product_category_links WHERE product_id = ? ORDER BY category_id`, p.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var c int64
		if err := rows.Scan(&c); err != nil {
			rows.Close()
			return err
		}
		p.CategoryIDs = append(p.CategoryIDs, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Options
	optIdx := map[int64]int{}
	rows, err = r.q.QueryContext(ctx, `SELECT id, key, sort, names FROM product_options WHERE product_id = ? ORDER BY sort, id`, p.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var oid int64
		var o ProductOption
		var names string
		if err := rows.Scan(&oid, &o.Key, &o.Sort, &names); err != nil {
			rows.Close()
			return err
		}
		o.Names = parseMapJSON(names)
		o.Values = []ProductOptionValue{}
		optIdx[oid] = len(p.Options)
		p.Options = append(p.Options, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	rows, err = r.q.QueryContext(ctx, `SELECT option_id, key, sort, labels FROM product_option_values WHERE product_id = ? ORDER BY sort, id`, p.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var oid int64
		var v ProductOptionValue
		var labels string
		if err := rows.Scan(&oid, &v.Key, &v.Sort, &labels); err != nil {
			rows.Close()
			return err
		}
		v.Labels = parseMapJSON(labels)
		if i, ok := optIdx[oid]; ok {
			p.Options[i].Values = append(p.Options[i].Values, v)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Variants
	varIdx := map[int64]int{}
	rows, err = r.q.QueryContext(ctx, `
		SELECT id, sku, price_minor, sale_price_minor, vat_rate_bp, enabled, sort
		FROM product_variants WHERE product_id = ? ORDER BY sort, id`, p.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var v ProductVariant
		var sale sql.NullInt64
		var enabled int
		if err := rows.Scan(&v.ID, &v.SKU, &v.PriceMinor, &sale, &v.VATRateBP, &enabled, &v.Sort); err != nil {
			rows.Close()
			return err
		}
		if sale.Valid {
			s := sale.Int64
			v.SalePriceMinor = &s
		}
		v.Enabled = enabled != 0
		v.ValueKeys = []string{}
		varIdx[v.ID] = len(p.Variants)
		p.Variants = append(p.Variants, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	rows, err = r.q.QueryContext(ctx, `
		SELECT vv.variant_id, vv.value_key
		FROM product_variant_values vv
		JOIN product_variants v ON v.id = vv.variant_id
		WHERE v.product_id = ? ORDER BY vv.variant_id, vv.rowid`, p.ID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var vid int64
		var k string
		if err := rows.Scan(&vid, &k); err != nil {
			rows.Close()
			return err
		}
		if i, ok := varIdx[vid]; ok {
			p.Variants[i].ValueKeys = append(p.Variants[i].ValueKeys, k)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	p.Booking, err = r.loadProductBooking(ctx, p.ID)
	return err
}

// ListAllProductIDs returns every product id, drafts included, in id order.
func (r *Repository) ListAllProductIDs(ctx context.Context) ([]int64, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT id FROM products ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ListAllProducts returns products newest first, plus the total count.
// ListAllProducts lists products newest first, drafts included; a
// categoryID above 0 keeps only that category's products.
func (r *Repository) ListAllProducts(ctx context.Context, limit, offset int, categoryID int64) ([]Product, int, error) {
	where, args := "", []any{}
	if categoryID > 0 {
		where = ` WHERE id IN (SELECT product_id FROM product_category_links WHERE category_id = ?)`
		args = append(args, categoryID)
	}
	var total int
	if err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM products`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.q.QueryContext(ctx,
		`SELECT id FROM products`+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	items := make([]Product, 0, len(ids))
	for _, id := range ids {
		p, err := r.GetProductByID(ctx, id)
		if err != nil {
			return nil, 0, err
		}
		if p != nil {
			items = append(items, *p)
		}
	}
	return items, total, nil
}

// UpdateProduct updates a product guarded by the optimistic-concurrency stamp.
func (r *Repository) UpdateProduct(ctx context.Context, p Product, knownUpdatedAt string) error {
	return r.InTx(ctx, func(t *Repository) error {
		tx := t.q

		res, err := tx.ExecContext(ctx, `
			UPDATE products
			SET is_featured=?, published_at=?, updated_at=CURRENT_TIMESTAMP
			WHERE id=? AND updated_at=?`,
			boolToInt(p.IsFeatured), timePtrToStr(p.PublishedAt), p.ID, knownUpdatedAt)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrStaleWrite
		}
		// writeProductChildren only upserts translations, so drop the languages
		// the editor no longer submits (validation guarantees at least one).
		if err := deleteDroppedTranslations(ctx, tx, p.ID, p.Translations); err != nil {
			return err
		}
		if err := writeProductChildren(ctx, tx, p.ID, p); err != nil {
			return err
		}
		if err := writeProductVariants(ctx, tx, p.ID, p.Variants); err != nil {
			return err
		}
		if err := writeProductBooking(ctx, tx, p.ID, p.Booking); err != nil {
			return err
		}
		return nil
	})
}

// deleteDroppedTranslations removes the product's translations whose
// language is not in keep.
func deleteDroppedTranslations(ctx context.Context, tx DBTX, id int64, keep []ProductTranslation) error {
	args := []any{id}
	marks := make([]string, 0, len(keep))
	for _, t := range keep {
		args = append(args, t.LangCode)
		marks = append(marks, "?")
	}
	q := `DELETE FROM product_translations WHERE product_id = ?`
	if len(marks) > 0 {
		q += ` AND lang_code NOT IN (` + strings.Join(marks, ",") + `)`
	}
	_, err := tx.ExecContext(ctx, q, args...)
	return err
}

// DeleteProduct deletes a product; CASCADE removes its children.
func (r *Repository) DeleteProduct(ctx context.Context, id int64) error {
	_, err := r.q.ExecContext(ctx, `DELETE FROM products WHERE id = ?`, id)
	return err
}

// ProductSlugConflictExists reports whether another product uses the slug in that language.
func (r *Repository) ProductSlugConflictExists(ctx context.Context, slug, langCode string, excludeProductID int64) (bool, error) {
	var count int
	err := r.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM product_translations WHERE slug = ? AND lang_code = ? AND product_id != ?`,
		slug, langCode, excludeProductID,
	).Scan(&count)
	return count > 0, err
}

// ---- Categories ----

func (r *Repository) ListProductCategories(ctx context.Context) ([]ProductCategory, error) {
	rows, err := r.q.QueryContext(ctx, `
		SELECT c.id, c.sort, (SELECT COUNT(*) FROM product_category_links l WHERE l.category_id = c.id)
		FROM product_categories c ORDER BY c.sort, c.id`)
	if err != nil {
		return nil, err
	}
	out := []ProductCategory{}
	idx := map[int64]int{}
	for rows.Next() {
		c := ProductCategory{Translations: []ProductCategoryTranslation{}}
		if err := rows.Scan(&c.ID, &c.Sort, &c.ProductCount); err != nil {
			rows.Close()
			return nil, err
		}
		idx[c.ID] = len(out)
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = r.q.QueryContext(ctx, `SELECT category_id, lang_code, slug, name FROM product_category_translations ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int64
		var t ProductCategoryTranslation
		if err := rows.Scan(&cid, &t.LangCode, &t.Slug, &t.Name); err != nil {
			return nil, err
		}
		if i, ok := idx[cid]; ok {
			out[i].Translations = append(out[i].Translations, t)
		}
	}
	return out, rows.Err()
}

func writeCategoryTranslations(ctx context.Context, tx DBTX, id int64, ts []ProductCategoryTranslation) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM product_category_translations WHERE category_id = ?`, id); err != nil {
		return err
	}
	for _, t := range ts {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO product_category_translations (category_id, lang_code, slug, name) VALUES (?, ?, ?, ?)`,
			id, t.LangCode, t.Slug, t.Name); err != nil {
			return fmt.Errorf("insert category translation %s: %w", t.LangCode, err)
		}
	}
	return nil
}

func (r *Repository) CreateProductCategory(ctx context.Context, c ProductCategory) (int64, error) {
	var result int64
	err := r.InTx(ctx, func(t *Repository) error {
		tx := t.q
		// A category without a position goes after the others.
		res, err := tx.ExecContext(ctx, `INSERT INTO product_categories (sort)
			VALUES (CASE WHEN ? != 0 THEN ? ELSE (SELECT COALESCE(MAX(sort) + 1, 0) FROM product_categories) END)`, c.Sort, c.Sort)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if err := writeCategoryTranslations(ctx, tx, id, c.Translations); err != nil {
			return err
		}
		result = id
		return nil
	})
	return result, err
}

func (r *Repository) UpdateProductCategory(ctx context.Context, c ProductCategory) error {
	return r.InTx(ctx, func(t *Repository) error {
		tx := t.q
		if _, err := tx.ExecContext(ctx, `UPDATE product_categories SET sort = ? WHERE id = ?`, c.Sort, c.ID); err != nil {
			return err
		}
		if err := writeCategoryTranslations(ctx, tx, c.ID, c.Translations); err != nil {
			return err
		}
		return nil
	})
}

// ErrCategoryOrderStale: a reorder did not list exactly the existing
// categories (one was added or deleted meanwhile).
var ErrCategoryOrderStale = errors.New("category order is out of date")

// ReorderProductCategories sets sort to each category's index in ids, which
// must list every category exactly once.
func (r *Repository) ReorderProductCategories(ctx context.Context, ids []int64) error {
	return r.InTx(ctx, func(t *Repository) error {
		tx := t.q
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM product_categories`).Scan(&n); err != nil {
			return err
		}
		seen := make(map[int64]bool, len(ids))
		for _, id := range ids {
			seen[id] = true
		}
		if len(ids) != n || len(seen) != n {
			return ErrCategoryOrderStale
		}
		for i, id := range ids {
			res, err := tx.ExecContext(ctx, `UPDATE product_categories SET sort = ? WHERE id = ?`, i, id)
			if err != nil {
				return err
			}
			if k, err := res.RowsAffected(); err != nil {
				return err
			} else if k == 0 {
				return ErrCategoryOrderStale
			}
		}
		return nil
	})
}

// DeleteProductCategory removes the category; links cascade, products stay.
func (r *Repository) DeleteProductCategory(ctx context.Context, id int64) error {
	_, err := r.q.ExecContext(ctx, `DELETE FROM product_categories WHERE id = ?`, id)
	return err
}

func (r *Repository) ProductCategorySlugConflictExists(ctx context.Context, slug, langCode string, excludeID int64) (bool, error) {
	var count int
	err := r.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM product_category_translations WHERE slug = ? AND lang_code = ? AND category_id != ?`,
		slug, langCode, excludeID,
	).Scan(&count)
	return count > 0, err
}

func (r *Repository) ListPublicProductCategories(ctx context.Context, langCode string) ([]PublicProductCategory, error) {
	rows, err := r.q.QueryContext(ctx, `
		SELECT c.id, t.slug, t.name
		FROM product_categories c
		JOIN product_category_translations t ON t.category_id = c.id AND t.lang_code = ?
		ORDER BY c.sort, c.id`, langCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PublicProductCategory{}
	for rows.Next() {
		var c PublicProductCategory
		if err := rows.Scan(&c.ID, &c.Slug, &c.Name); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ---- Public product queries ----

const publicProductCols = `p.id, p.is_featured, p.published_at, p.updated_at,
	t.lang_code, t.slug, t.title, t.excerpt, t.description, t.meta_title, t.meta_description`

const productPublishedWhere = `p.published_at IS NOT NULL AND p.published_at <= datetime('now')`

func scanPublicProduct(sc interface{ Scan(...any) error }) (PublicProduct, error) {
	var p PublicProduct
	var featured int
	var pub sql.NullString
	var updated string
	if err := sc.Scan(&p.ID, &featured, &pub, &updated,
		&p.LangCode, &p.Slug, &p.Title, &p.Excerpt, &p.Description, &p.MetaTitle, &p.MetaDescription); err != nil {
		return p, err
	}
	p.IsFeatured = featured != 0
	p.PublishedAt = parseDateTimePtr(pub)
	p.UpdatedAt = parseDateTime(updated)
	return p, nil
}

// ListPublishedProducts lists published products that have a translation in
// langCode, optionally filtered by the category slug in langCode.
func (r *Repository) ListPublishedProducts(ctx context.Context, langCode, fallbackLang, categorySlug string, limit, offset int) ([]PublicProduct, int, error) {
	from := `FROM products p JOIN product_translations t ON t.product_id = p.id AND t.lang_code = ?
		WHERE ` + productPublishedWhere
	args := []any{langCode}
	if categorySlug != "" {
		from += ` AND EXISTS (
			SELECT 1 FROM product_category_links l
			JOIN product_category_translations ct ON ct.category_id = l.category_id
			WHERE l.product_id = p.id AND ct.lang_code = ? AND ct.slug = ?)`
		args = append(args, langCode, categorySlug)
	}

	var total int
	if err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) `+from, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.q.QueryContext(ctx,
		`SELECT `+publicProductCols+` `+from+` ORDER BY p.published_at DESC, p.id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	items := []PublicProduct{}
	for rows.Next() {
		p, err := scanPublicProduct(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		items = append(items, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if err := r.hydratePublicProducts(ctx, items, langCode, fallbackLang); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// GetPublishedProductBySlug returns nil,nil when absent or unpublished.
func (r *Repository) GetPublishedProductBySlug(ctx context.Context, slug, langCode, fallbackLang string) (*PublicProduct, error) {
	p, err := scanPublicProduct(r.q.QueryRowContext(ctx,
		`SELECT `+publicProductCols+`
		 FROM products p JOIN product_translations t ON t.product_id = p.id
		 WHERE t.slug = ? AND t.lang_code = ? AND `+productPublishedWhere,
		slug, langCode))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	items := []PublicProduct{p}
	if err := r.hydratePublicProducts(ctx, items, langCode, fallbackLang); err != nil {
		return nil, err
	}
	return &items[0], nil
}

func pickLang(m map[string]string, lang, fallback string) string {
	if v := m[lang]; v != "" {
		return v
	}
	return m[fallback]
}

// hydratePublicProducts batch-loads images, categories, options and enabled
// variants for items and computes the price summary.
func (r *Repository) hydratePublicProducts(ctx context.Context, items []PublicProduct, lang, fallback string) error {
	if len(items) == 0 {
		return nil
	}
	idx := make(map[int64]int, len(items))
	ph := make([]string, len(items))
	args := make([]any, len(items))
	for i := range items {
		idx[items[i].ID] = i
		ph[i] = "?"
		args[i] = items[i].ID
		items[i].Images = []CoverImage{}
		items[i].Categories = []PublicProductCategory{}
		items[i].Options = []PublicOption{}
		items[i].Variants = []PublicVariant{}
	}
	in := strings.Join(ph, ",")

	// Images, resolved like coverImageJoin: newest media row per filename.
	rows, err := r.q.QueryContext(ctx, `
		SELECT pi.product_id, pi.path,
		       COALESCE(m.thumb_filename, ''), COALESCE(m.og_filename, ''), COALESCE(m.width, 0), COALESCE(m.height, 0)
		FROM product_images pi
		LEFT JOIN media_files m ON m.id = (
			SELECT id FROM media_files WHERE filename = pi.path ORDER BY id DESC LIMIT 1)
		WHERE pi.product_id IN (`+in+`) ORDER BY pi.sort, pi.id`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var pid int64
		var c CoverImage
		if err := rows.Scan(&pid, &c.Src, &c.Thumb, &c.OG, &c.Width, &c.Height); err != nil {
			rows.Close()
			return err
		}
		items[idx[pid]].Images = append(items[idx[pid]].Images, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Categories: name (and slug) fall back to fallbackLang when missing in lang.
	catArgs := append([]any{lang, fallback}, args...)
	rows, err = r.q.QueryContext(ctx, `
		SELECT l.product_id, c.id,
		       COALESCE(t.slug, f.slug), COALESCE(t.name, f.name)
		FROM product_category_links l
		JOIN product_categories c ON c.id = l.category_id
		LEFT JOIN product_category_translations t ON t.category_id = c.id AND t.lang_code = ?
		LEFT JOIN product_category_translations f ON f.category_id = c.id AND f.lang_code = ?
		WHERE l.product_id IN (`+in+`) AND COALESCE(t.slug, f.slug) IS NOT NULL
		ORDER BY c.sort, c.id`, catArgs...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var pid int64
		var c PublicProductCategory
		if err := rows.Scan(&pid, &c.ID, &c.Slug, &c.Name); err != nil {
			rows.Close()
			return err
		}
		items[idx[pid]].Categories = append(items[idx[pid]].Categories, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Options and values.
	type optRef struct{ item, opt int }
	optByID := map[int64]optRef{}
	rows, err = r.q.QueryContext(ctx,
		`SELECT id, product_id, key, names FROM product_options WHERE product_id IN (`+in+`) ORDER BY sort, id`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var oid, pid int64
		var key, names string
		if err := rows.Scan(&oid, &pid, &key, &names); err != nil {
			rows.Close()
			return err
		}
		it := &items[idx[pid]]
		optByID[oid] = optRef{idx[pid], len(it.Options)}
		it.Options = append(it.Options, PublicOption{Key: key, Name: pickLang(parseMapJSON(names), lang, fallback), Values: []PublicOptionValue{}})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = r.q.QueryContext(ctx,
		`SELECT option_id, key, labels FROM product_option_values WHERE product_id IN (`+in+`) ORDER BY sort, id`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var oid int64
		var key, labels string
		if err := rows.Scan(&oid, &key, &labels); err != nil {
			rows.Close()
			return err
		}
		if ref, ok := optByID[oid]; ok {
			o := &items[ref.item].Options[ref.opt]
			o.Values = append(o.Values, PublicOptionValue{Key: key, Label: pickLang(parseMapJSON(labels), lang, fallback)})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Enabled variants.
	type varRef struct{ item, v int }
	varByID := map[int64]varRef{}
	rows, err = r.q.QueryContext(ctx, `
		SELECT id, product_id, sku, price_minor, sale_price_minor, vat_rate_bp
		FROM product_variants WHERE enabled = 1 AND product_id IN (`+in+`) ORDER BY sort, id`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var pid int64
		var v PublicVariant
		var sale sql.NullInt64
		if err := rows.Scan(&v.ID, &pid, &v.SKU, &v.PriceMinor, &sale, &v.VATRateBP); err != nil {
			rows.Close()
			return err
		}
		if sale.Valid {
			s := sale.Int64
			v.SalePriceMinor = &s
		}
		v.ValueKeys = []string{}
		it := &items[idx[pid]]
		varByID[v.ID] = varRef{idx[pid], len(it.Variants)}
		it.Variants = append(it.Variants, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = r.q.QueryContext(ctx, `
		SELECT vv.variant_id, vv.value_key
		FROM product_variant_values vv JOIN product_variants v ON v.id = vv.variant_id
		WHERE v.enabled = 1 AND v.product_id IN (`+in+`) ORDER BY vv.variant_id, vv.rowid`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var vid int64
		var k string
		if err := rows.Scan(&vid, &k); err != nil {
			rows.Close()
			return err
		}
		if ref, ok := varByID[vid]; ok {
			v := &items[ref.item].Variants[ref.v]
			v.ValueKeys = append(v.ValueKeys, k)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	if err := r.hydratePublicBookings(ctx, items, idx, in, args, lang, fallback); err != nil {
		return err
	}

	for i := range items {
		p := &items[i]
		for j, v := range p.Variants {
			eff := v.PriceMinor
			if v.SalePriceMinor != nil {
				eff = *v.SalePriceMinor
				p.OnSale = true
			}
			if j == 0 || eff < p.PriceMinMinor {
				p.PriceMinMinor = eff
			}
			if j == 0 || eff > p.PriceMaxMinor {
				p.PriceMaxMinor = eff
			}
			if j == 0 || v.PriceMinor < p.RegularMinMinor {
				p.RegularMinMinor = v.PriceMinor
			}
		}
		if p.Booking != nil && len(p.Variants) > 0 {
			lo, hi := bookingFeeRange(*p.Booking)
			p.PriceMinMinor += lo
			p.PriceMaxMinor += hi
			p.RegularMinMinor += lo
		}
	}
	return nil
}

// bookingFeeRange is the lowest and highest fee among the people shown; a
// booking without the person step has one calendar, whose fee always applies.
func bookingFeeRange(b PublicBooking) (lo, hi int64) {
	if !b.ChoosePerson {
		return b.fee, b.fee
	}
	for i, p := range b.People {
		if i == 0 || p.FeeMinor < lo {
			lo = p.FeeMinor
		}
		if i == 0 || p.FeeMinor > hi {
			hi = p.FeeMinor
		}
	}
	return lo, hi
}

// hydratePublicBookings sets Booking on the bookable items: the person step,
// the single calendar without it, and the active staff of the linked
// calendars in link order, their text in lang falling back to fallback.
func (r *Repository) hydratePublicBookings(ctx context.Context, items []PublicProduct, idx map[int64]int, in string, args []any, lang, fallback string) error {
	type link struct {
		calendarID, fee int64
	}
	links := map[int64][]link{}
	rows, err := r.q.QueryContext(ctx,
		`SELECT product_id, calendar_id, fee_minor FROM product_calendars
		 WHERE product_id IN (`+in+`) ORDER BY product_id, sort, calendar_id`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var pid int64
		var l link
		if err := rows.Scan(&pid, &l.calendarID, &l.fee); err != nil {
			rows.Close()
			return err
		}
		links[pid] = append(links[pid], l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	rows, err = r.q.QueryContext(ctx, `
		SELECT product_id, duration_min, choose_person FROM product_booking WHERE product_id IN (`+in+`)`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var pid int64
		var b PublicBooking
		var choose int
		if err := rows.Scan(&pid, &b.DurationMin, &choose); err != nil {
			rows.Close()
			return err
		}
		ls := links[pid]
		b.ChoosePerson = choose != 0 || len(ls) >= 2
		if !b.ChoosePerson && len(ls) == 1 {
			b.CalendarID, b.fee = ls[0].calendarID, ls[0].fee
		}
		b.People = []PublicBookingPerson{}
		items[idx[pid]].Booking = &b
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(links) == 0 {
		return nil
	}

	staff, err := r.ListPublicStaff(ctx, lang, fallback)
	if err != nil {
		return err
	}
	byCalendar := make(map[int64]PublicStaff, len(staff))
	for _, s := range staff {
		byCalendar[s.CalendarID] = s
	}
	for pid, ls := range links {
		b := items[idx[pid]].Booking
		if b == nil {
			continue
		}
		for _, l := range ls {
			if s, ok := byCalendar[l.calendarID]; ok {
				b.People = append(b.People, PublicBookingPerson{CalendarID: l.calendarID, StaffID: s.ID,
					Name: s.Name, Description: s.Description, Image: s.Image, FeeMinor: l.fee})
			}
		}
	}
	return nil
}

// RestoreProduct puts a product back to the given state under its id: the
// row is upserted (created_at kept when it exists), translations, images,
// options and booking are replaced, and variants keep the ids in p (other
// variants of the product are deleted), so commerce references stay valid.
// Category links are restored only to categories that exist.
func (r *Repository) RestoreProduct(ctx context.Context, p Product) error {
	return r.InTx(ctx, func(t *Repository) error {
		tx := t.q
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO products (id, is_featured, published_at) VALUES (?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				is_featured=excluded.is_featured, published_at=excluded.published_at,
				updated_at=CURRENT_TIMESTAMP`,
			p.ID, boolToInt(p.IsFeatured), timePtrToStr(p.PublishedAt)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM product_translations WHERE product_id = ?`, p.ID); err != nil {
			return err
		}
		links := p.CategoryIDs
		p.CategoryIDs = nil
		if err := writeProductChildren(ctx, tx, p.ID, p); err != nil {
			return err
		}
		for _, cid := range links {
			if _, err := tx.ExecContext(ctx, `
				INSERT OR IGNORE INTO product_category_links (product_id, category_id)
				SELECT ?, id FROM product_categories WHERE id = ?`, p.ID, cid); err != nil {
				return fmt.Errorf("link category %d: %w", cid, err)
			}
		}
		if err := restoreProductVariants(ctx, tx, p.ID, p.Variants); err != nil {
			return err
		}
		return writeProductBooking(ctx, tx, p.ID, p.Booking)
	})
}

// restoreProductVariants makes the product's variants exactly vs, ids
// included. SKUs are parked on unique placeholders first, so a restore that
// swaps SKUs between variants does not trip the UNIQUE constraint.
func restoreProductVariants(ctx context.Context, tx DBTX, id int64, vs []ProductVariant) error {
	keep := make([]any, 0, len(vs)+1)
	marks := make([]string, 0, len(vs))
	keep = append(keep, id)
	for _, v := range vs {
		keep = append(keep, v.ID)
		marks = append(marks, "?")
	}
	q := `DELETE FROM product_variants WHERE product_id = ?`
	if len(marks) > 0 {
		q += ` AND id NOT IN (` + strings.Join(marks, ",") + `)`
	}
	if _, err := tx.ExecContext(ctx, q, keep...); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE product_variants SET sku = 'restore-placeholder:' || id WHERE product_id = ?`, id); err != nil {
		return err
	}
	for _, v := range vs {
		var sale any
		if v.SalePriceMinor != nil {
			sale = *v.SalePriceMinor
		}
		res, err := tx.ExecContext(ctx, `
			INSERT INTO product_variants
				(id, product_id, sku, price_minor, sale_price_minor, vat_rate_bp, enabled, sort)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				sku=excluded.sku, price_minor=excluded.price_minor,
				sale_price_minor=excluded.sale_price_minor, vat_rate_bp=excluded.vat_rate_bp,
				enabled=excluded.enabled, sort=excluded.sort
			WHERE product_variants.product_id = excluded.product_id`,
			v.ID, id, v.SKU, v.PriceMinor, sale, v.VATRateBP, boolToInt(v.Enabled), v.Sort)
		if err != nil {
			return mapProductErr(err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return fmt.Errorf("variant %d belongs to another product", v.ID)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM product_variant_values WHERE variant_id = ?`, v.ID); err != nil {
			return err
		}
		for _, k := range v.ValueKeys {
			if _, err := tx.ExecContext(ctx,
				`INSERT OR IGNORE INTO product_variant_values (variant_id, value_key) VALUES (?, ?)`, v.ID, k); err != nil {
				return err
			}
		}
	}
	return nil
}

// GetProductCategory returns one category with its translations (no product
// count), or nil, nil when absent.
func (r *Repository) GetProductCategory(ctx context.Context, id int64) (*ProductCategory, error) {
	c := ProductCategory{ID: id, Translations: []ProductCategoryTranslation{}}
	err := r.q.QueryRowContext(ctx, `SELECT sort FROM product_categories WHERE id = ?`, id).Scan(&c.Sort)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := r.q.QueryContext(ctx,
		`SELECT lang_code, slug, name FROM product_category_translations WHERE category_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t ProductCategoryTranslation
		if err := rows.Scan(&t.LangCode, &t.Slug, &t.Name); err != nil {
			return nil, err
		}
		c.Translations = append(c.Translations, t)
	}
	return &c, rows.Err()
}

// ProductIDsInCategory returns the ids of the products linked to the
// category, ascending.
func (r *Repository) ProductIDsInCategory(ctx context.Context, id int64) ([]int64, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT product_id FROM product_category_links WHERE category_id = ? ORDER BY product_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var pid int64
		if err := rows.Scan(&pid); err != nil {
			return nil, err
		}
		ids = append(ids, pid)
	}
	return ids, rows.Err()
}

// RestoreCategory puts a category back under its id with its translations,
// and makes its product links exactly productIDs (only products that exist).
func (r *Repository) RestoreCategory(ctx context.Context, c ProductCategory, productIDs []int64) error {
	return r.InTx(ctx, func(t *Repository) error {
		tx := t.q
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO product_categories (id, sort) VALUES (?, ?)
			ON CONFLICT(id) DO UPDATE SET sort=excluded.sort`, c.ID, c.Sort); err != nil {
			return err
		}
		if err := writeCategoryTranslations(ctx, tx, c.ID, c.Translations); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM product_category_links WHERE category_id = ?`, c.ID); err != nil {
			return err
		}
		for _, pid := range productIDs {
			if _, err := tx.ExecContext(ctx, `
				INSERT OR IGNORE INTO product_category_links (product_id, category_id)
				SELECT id, ? FROM products WHERE id = ?`, c.ID, pid); err != nil {
				return fmt.Errorf("link product %d: %w", pid, err)
			}
		}
		return nil
	})
}
