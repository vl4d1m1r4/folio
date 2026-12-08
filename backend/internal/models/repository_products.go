package models

import (
	"context"
	"database/sql"
	"encoding/json"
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
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO products (is_featured, published_at) VALUES (?, ?)`,
		boolToInt(p.IsFeatured), timePtrToStr(p.PublishedAt))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := writeProductChildren(ctx, tx, id, p); err != nil {
		return 0, err
	}
	if err := writeProductVariants(ctx, tx, id, p.Variants); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

// writeProductChildren upserts translations and replaces images, category
// links, options and option values.
func writeProductChildren(ctx context.Context, tx *sql.Tx, id int64, p Product) error {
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
func writeProductVariants(ctx context.Context, tx *sql.Tx, id int64, variants []ProductVariant) error {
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

// GetProductByID returns the product with all children, or nil,nil when absent.
func (r *Repository) GetProductByID(ctx context.Context, id int64) (*Product, error) {
	p := new(Product)
	var featured int
	var pub sql.NullString
	var created, updated string
	err := r.db.QueryRowContext(ctx,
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

	rows, err := r.db.QueryContext(ctx, `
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

	rows, err = r.db.QueryContext(ctx, `SELECT path FROM product_images WHERE product_id = ? ORDER BY sort, id`, p.ID)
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

	rows, err = r.db.QueryContext(ctx, `SELECT category_id FROM product_category_links WHERE product_id = ? ORDER BY category_id`, p.ID)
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
	rows, err = r.db.QueryContext(ctx, `SELECT id, key, sort, names FROM product_options WHERE product_id = ? ORDER BY sort, id`, p.ID)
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

	rows, err = r.db.QueryContext(ctx, `SELECT option_id, key, sort, labels FROM product_option_values WHERE product_id = ? ORDER BY sort, id`, p.ID)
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
	rows, err = r.db.QueryContext(ctx, `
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

	rows, err = r.db.QueryContext(ctx, `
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
	return rows.Err()
}

// ListAllProducts returns products newest first, plus the total count.
func (r *Repository) ListAllProducts(ctx context.Context, limit, offset int) ([]Product, int, error) {
	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT id FROM products ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, limit, offset)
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
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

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
	if err := writeProductChildren(ctx, tx, p.ID, p); err != nil {
		return err
	}
	if err := writeProductVariants(ctx, tx, p.ID, p.Variants); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteProduct deletes a product; CASCADE removes its children.
func (r *Repository) DeleteProduct(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM products WHERE id = ?`, id)
	return err
}

// ProductSlugConflictExists reports whether another product uses the slug in that language.
func (r *Repository) ProductSlugConflictExists(ctx context.Context, slug, langCode string, excludeProductID int64) (bool, error) {
	var count int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM product_translations WHERE slug = ? AND lang_code = ? AND product_id != ?`,
		slug, langCode, excludeProductID,
	).Scan(&count)
	return count > 0, err
}
