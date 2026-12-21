package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// DBTX is the query surface shared by *sql.DB and *sql.Tx, so repository
// methods run the same inside or outside a transaction.
type DBTX interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// Repository wraps *sql.DB and provides type-safe data-access methods.
// A repository handed to an InTx callback is bound to that transaction.
type Repository struct {
	db *sql.DB
	q  DBTX
	tx bool
}

// NewRepository creates a new Repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db, q: db}
}

// InTx runs fn in one transaction (immediate, via the DSN) and commits only
// when fn returns nil. The repository passed to fn is bound to the
// transaction. On a repository that is already transaction-bound it calls
// fn(r) directly, so methods that open their own transaction join the outer
// one.
func (r *Repository) InTx(ctx context.Context, fn func(tx *Repository) error) error {
	if r.tx {
		return fn(r)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(&Repository{db: r.db, q: tx, tx: true}); err != nil {
		return err
	}
	return tx.Commit()
}

// ── helpers ───────────────────────────────────────────────────────────────────

const sqliteDatetimeLayout = "2006-01-02 15:04:05"

func parseDateTime(s string) time.Time {
	t, err := time.Parse(sqliteDatetimeLayout, s)
	if err != nil {
		t, _ = time.Parse(time.RFC3339, s)
	}
	return t
}

func parseDateTimePtr(ns sql.NullString) *time.Time {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	t := parseDateTime(ns.String)
	return &t
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// sectionsJSON returns the raw JSON for sections, defaulting to '[]' if nil/empty.
func sectionsJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "[]"
	}
	return string(raw)
}

func timePtrToStr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(sqliteDatetimeLayout)
}

// ── AdminUser ─────────────────────────────────────────────────────────────────

const adminUserColumns = `id, username, password_hash, created_at, totp_secret, totp_enabled, totp_last_step, sessions_valid_after`

func (r *Repository) getAdmin(ctx context.Context, where string, arg any) (*AdminUser, error) {
	u := new(AdminUser)
	var createdAt string
	var enabled int
	var valid sql.NullString
	err := r.q.QueryRowContext(ctx,
		`SELECT `+adminUserColumns+` FROM admin_users WHERE `+where+` = ?`, arg,
	).Scan(&u.ID, &u.Username, &u.PasswordHash, &createdAt, &u.TOTPSecret, &enabled, &u.TOTPLastStep, &valid)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.CreatedAt = parseDateTime(createdAt)
	u.TOTPEnabled = enabled != 0
	u.SessionsValidAfter = parseDateTimePtr(valid)
	return u, nil
}

func (r *Repository) GetAdminByUsername(ctx context.Context, username string) (*AdminUser, error) {
	return r.getAdmin(ctx, "username", username)
}

// GetAdminByID returns nil, nil when no such admin exists.
func (r *Repository) GetAdminByID(ctx context.Context, id int64) (*AdminUser, error) {
	return r.getAdmin(ctx, "id", id)
}

func cutoffStr(t time.Time) string {
	return t.UTC().Truncate(time.Second).Format(sqliteDatetimeLayout)
}

// AdminSessionCutoff reports whether the user exists and the instant before
// which issued sessions are no longer valid (nil when never set).
func (r *Repository) AdminSessionCutoff(ctx context.Context, username string) (bool, *time.Time, error) {
	var valid sql.NullString
	err := r.q.QueryRowContext(ctx,
		`SELECT sessions_valid_after FROM admin_users WHERE username = ?`, username).Scan(&valid)
	if err == sql.ErrNoRows {
		return false, nil, nil
	}
	if err != nil {
		return false, nil, err
	}
	return true, parseDateTimePtr(valid), nil
}

func (r *Repository) UpdateAdminPassword(ctx context.Context, id int64, hash string, cutoff time.Time) error {
	_, err := r.q.ExecContext(ctx,
		`UPDATE admin_users SET password_hash = ?, sessions_valid_after = ? WHERE id = ?`,
		hash, cutoffStr(cutoff), id)
	return err
}

// SetAdminTOTPPending stores a not-yet-confirmed secret; 2FA stays disabled.
func (r *Repository) SetAdminTOTPPending(ctx context.Context, id int64, secret string) error {
	_, err := r.q.ExecContext(ctx,
		`UPDATE admin_users SET totp_secret = ?, totp_enabled = 0, totp_last_step = 0 WHERE id = ?`, secret, id)
	return err
}

func insertRecoveryCodes(ctx context.Context, tx DBTX, id int64, hashes []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM admin_recovery_codes WHERE user_id = ?`, id); err != nil {
		return err
	}
	for _, h := range hashes {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO admin_recovery_codes (user_id, code_hash) VALUES (?, ?)`, id, h); err != nil {
			return err
		}
	}
	return nil
}

// EnableAdminTOTP confirms the pending secret in one transaction: turns 2FA
// on, burns the setup code's step, sets the session cutoff and replaces the
// recovery codes. False (nothing written) when 2FA is already on or the
// pending secret is no longer the given one.
func (r *Repository) EnableAdminTOTP(ctx context.Context, id int64, secret string, step int64, codeHashes []string, cutoff time.Time) (bool, error) {
	var result bool
	err := r.InTx(ctx, func(t *Repository) error {
		tx := t.q
		res, err := tx.ExecContext(ctx,
			`UPDATE admin_users SET totp_enabled = 1, totp_last_step = ?, sessions_valid_after = ?
			 WHERE id = ? AND totp_enabled = 0 AND totp_secret = ? AND totp_secret != ''`,
			step, cutoffStr(cutoff), id, secret)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return err
		}
		if err := insertRecoveryCodes(ctx, tx, id, codeHashes); err != nil {
			return err
		}
		result = true
		return nil
	})
	return result, err
}

func (r *Repository) DisableAdminTOTP(ctx context.Context, id int64, cutoff time.Time) error {
	return r.InTx(ctx, func(t *Repository) error {
		tx := t.q
		if _, err := tx.ExecContext(ctx,
			`UPDATE admin_users SET totp_secret = '', totp_enabled = 0, totp_last_step = 0, sessions_valid_after = ? WHERE id = ?`,
			cutoffStr(cutoff), id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM admin_recovery_codes WHERE user_id = ?`, id); err != nil {
			return err
		}
		return nil
	})
}

func (r *Repository) ReplaceRecoveryCodes(ctx context.Context, id int64, codeHashes []string) error {
	return r.InTx(ctx, func(t *Repository) error {
		tx := t.q
		if err := insertRecoveryCodes(ctx, tx, id, codeHashes); err != nil {
			return err
		}
		return nil
	})
}

// AdvanceTOTPStep atomically records step; false means it was already used or older.
func (r *Repository) AdvanceTOTPStep(ctx context.Context, id int64, step int64) (bool, error) {
	res, err := r.q.ExecContext(ctx,
		`UPDATE admin_users SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?`, step, id, step)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// UseRecoveryCode consumes an unused code; false when unknown or already used.
func (r *Repository) UseRecoveryCode(ctx context.Context, id int64, codeHash string) (bool, error) {
	res, err := r.q.ExecContext(ctx,
		`UPDATE admin_recovery_codes SET used_at = ? WHERE id = (
			SELECT id FROM admin_recovery_codes WHERE user_id = ? AND code_hash = ? AND used_at IS NULL LIMIT 1)`,
		time.Now().UTC().Format(sqliteDatetimeLayout), id, codeHash)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (r *Repository) CountRecoveryCodes(ctx context.Context, id int64) (int, error) {
	var n int
	err := r.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM admin_recovery_codes WHERE user_id = ? AND used_at IS NULL`, id).Scan(&n)
	return n, err
}

// ── Articles ──────────────────────────────────────────────────────────────────

// loadTranslations fetches all translations for a slice of article IDs and
// attaches them to the corresponding Article in the map.
func (r *Repository) loadTranslations(ctx context.Context, ids []int64) (map[int64][]ArticleTranslation, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	// Build IN clause
	in := make([]interface{}, len(ids))
	ph := make([]byte, 0, len(ids)*2)
	for i, id := range ids {
		in[i] = id
		if i > 0 {
			ph = append(ph, ',')
		}
		ph = append(ph, '?')
	}

	rows, err := r.q.QueryContext(ctx,
		`SELECT article_id, lang_code, slug, title, excerpt, body, tag, meta_title, meta_description
		 FROM article_translations WHERE article_id IN (`+string(ph)+`)
		 ORDER BY article_id, lang_code`,
		in...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make(map[int64][]ArticleTranslation)
	for rows.Next() {
		var t ArticleTranslation
		if err := rows.Scan(
			&t.ArticleID, &t.LangCode, &t.Slug, &t.Title,
			&t.Excerpt, &t.Body, &t.Tag, &t.MetaTitle, &t.MetaDescription,
		); err != nil {
			return nil, err
		}
		result[t.ArticleID] = append(result[t.ArticleID], t)
	}
	return result, rows.Err()
}

// scanArticleRow scans the shared article columns (no translations).
func scanArticleRow(row interface {
	Scan(dest ...any) error
}) (*Article, error) {
	var a Article
	var isFeatured int
	var publishedAt, contentUpdatedAt sql.NullString
	var createdAt, updatedAt string
	if err := row.Scan(
		&a.ID, &isFeatured, &a.CoverImagePath, &publishedAt, &createdAt, &updatedAt, &contentUpdatedAt,
	); err != nil {
		return nil, err
	}
	a.IsFeatured = isFeatured == 1
	a.PublishedAt = parseDateTimePtr(publishedAt)
	a.ContentUpdatedAt = parseDateTimePtr(contentUpdatedAt)
	a.CreatedAt = parseDateTime(createdAt)
	a.UpdatedAt = parseDateTime(updatedAt)
	return &a, nil
}

const articleCols = `id, is_featured, cover_image_path, published_at, created_at, updated_at, content_updated_at`

// ListAllArticles returns all articles (including drafts) with all translations.
func (r *Repository) ListAllArticles(ctx context.Context, limit, offset int) ([]Article, int, error) {
	var total int
	if err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM articles`).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.q.QueryContext(ctx,
		`SELECT `+articleCols+` FROM articles ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		limit, offset,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var articles []Article
	var ids []int64
	for rows.Next() {
		a, err := scanArticleRow(rows)
		if err != nil {
			return nil, 0, err
		}
		articles = append(articles, *a)
		ids = append(ids, a.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	translationMap, err := r.loadTranslations(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	for i := range articles {
		articles[i].Translations = translationMap[articles[i].ID]
		if articles[i].Translations == nil {
			articles[i].Translations = []ArticleTranslation{}
		}
	}

	return articles, total, nil
}

// ListPublishedArticles returns published articles for a given language,
// optionally filtered by tag.
func (r *Repository) ListPublishedArticles(ctx context.Context, langCode, tag string, limit, offset int) ([]PublicArticle, int, error) {
	where := `WHERE a.published_at IS NOT NULL AND a.published_at <= datetime('now')
	          AND t.lang_code = ?`
	args := []any{langCode}

	if tag != "" {
		where += " AND t.tag = ?"
		args = append(args, tag)
	}

	var total int
	if err := r.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM articles a
		 JOIN article_translations t ON t.article_id = a.id `+where,
		args...,
	).Scan(&total); err != nil {
		return nil, 0, err
	}

	queryArgs := append(args, limit, offset)
	rows, err := r.q.QueryContext(ctx, `
		SELECT a.id, a.is_featured, a.cover_image_path, a.published_at, a.created_at, a.updated_at, a.content_updated_at,
		       t.lang_code, t.slug, t.title, t.excerpt, t.body, t.tag, t.meta_title, t.meta_description,
		       `+coverImageCols+`
		FROM articles a
		JOIN article_translations t ON t.article_id = a.id
		`+coverImageJoin+`
		`+where+`
		ORDER BY a.published_at DESC, a.id DESC LIMIT ? OFFSET ?`,
		queryArgs...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var result []PublicArticle
	for rows.Next() {
		var p PublicArticle
		var isFeatured int
		var publishedAt, contentUpdatedAt sql.NullString
		var createdAt, updatedAt string
		if err := rows.Scan(
			&p.ID, &isFeatured, &p.CoverImagePath, &publishedAt, &createdAt, &updatedAt, &contentUpdatedAt,
			&p.LangCode, &p.Slug, &p.Title, &p.Excerpt, &p.Body, &p.Tag, &p.MetaTitle, &p.MetaDescription,
			&p.CoverImage.Thumb, &p.CoverImage.OG, &p.CoverImage.Width, &p.CoverImage.Height,
		); err != nil {
			return nil, 0, err
		}
		p.CoverImage.Src = p.CoverImagePath
		p.IsFeatured = isFeatured == 1
		p.PublishedAt = parseDateTimePtr(publishedAt)
		p.ContentUpdatedAt = parseDateTimePtr(contentUpdatedAt)
		p.CreatedAt = parseDateTime(createdAt)
		p.UpdatedAt = parseDateTime(updatedAt)
		result = append(result, p)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return result, total, nil
}

// coverImageJoin / coverImageCols resolve an article's cover to its media row.
// The subquery picks one row per filename so duplicates can never multiply articles.
const coverImageJoin = `LEFT JOIN media_files m ON m.id = (
		SELECT id FROM media_files WHERE filename = a.cover_image_path AND a.cover_image_path != '' ORDER BY id DESC LIMIT 1)`

const coverImageCols = `COALESCE(m.thumb_filename, ''), COALESCE(m.og_filename, ''), COALESCE(m.width, 0), COALESCE(m.height, 0)`

// GetPublishedArticleBySlug returns a single published article in the given lang.
func (r *Repository) GetPublishedArticleBySlug(ctx context.Context, slug, langCode string) (*PublicArticle, error) {
	var p PublicArticle
	var isFeatured int
	var publishedAt, contentUpdatedAt sql.NullString
	var createdAt, updatedAt string

	err := r.q.QueryRowContext(ctx, `
		SELECT a.id, a.is_featured, a.cover_image_path, a.published_at, a.created_at, a.updated_at, a.content_updated_at,
		       t.lang_code, t.slug, t.title, t.excerpt, t.body, t.tag, t.meta_title, t.meta_description,
		       `+coverImageCols+`
		FROM articles a
		JOIN article_translations t ON t.article_id = a.id
		`+coverImageJoin+`
		WHERE t.slug = ? AND t.lang_code = ?
		  AND a.published_at IS NOT NULL AND a.published_at <= datetime('now')`,
		slug, langCode,
	).Scan(
		&p.ID, &isFeatured, &p.CoverImagePath, &publishedAt, &createdAt, &updatedAt, &contentUpdatedAt,
		&p.LangCode, &p.Slug, &p.Title, &p.Excerpt, &p.Body, &p.Tag, &p.MetaTitle, &p.MetaDescription,
		&p.CoverImage.Thumb, &p.CoverImage.OG, &p.CoverImage.Width, &p.CoverImage.Height,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.CoverImage.Src = p.CoverImagePath
	p.IsFeatured = isFeatured == 1
	p.PublishedAt = parseDateTimePtr(publishedAt)
	p.ContentUpdatedAt = parseDateTimePtr(contentUpdatedAt)
	p.CreatedAt = parseDateTime(createdAt)
	p.UpdatedAt = parseDateTime(updatedAt)
	return &p, nil
}

// GetArticleByID loads an article with all its translations (admin use).
func (r *Repository) GetArticleByID(ctx context.Context, id int64) (*Article, error) {
	row := r.q.QueryRowContext(ctx,
		`SELECT `+articleCols+` FROM articles WHERE id = ?`, id)
	a, err := scanArticleRow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	tm, err := r.loadTranslations(ctx, []int64{a.ID})
	if err != nil {
		return nil, err
	}
	a.Translations = tm[a.ID]
	if a.Translations == nil {
		a.Translations = []ArticleTranslation{}
	}
	return a, nil
}

// CreateArticle inserts a new article and its translations.
func (r *Repository) CreateArticle(ctx context.Context, a Article) (int64, error) {
	res, err := r.q.ExecContext(ctx,
		`INSERT INTO articles (is_featured, cover_image_path, published_at)
		 VALUES (?, ?, ?)`,
		boolToInt(a.IsFeatured), a.CoverImagePath, timePtrToStr(a.PublishedAt),
	)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	for _, t := range a.Translations {
		if _, err := r.q.ExecContext(ctx, `
			INSERT INTO article_translations
				(article_id, lang_code, slug, title, excerpt, body, tag, meta_title, meta_description)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, t.LangCode, t.Slug, t.Title, t.Excerpt, t.Body, t.Tag, t.MetaTitle, t.MetaDescription,
		); err != nil {
			return 0, fmt.Errorf("insert translation %s: %w", t.LangCode, err)
		}
	}
	return id, nil
}

// isLive reports whether an article with this publish date is visible on the site at now.
func isLive(publishedAt *time.Time, now time.Time) bool {
	return publishedAt != nil && !publishedAt.After(now)
}

// contentChanged reports whether next changes reader-visible content compared
// with old: the cover image, or any incoming translation's title, excerpt or
// body. A translation in a language old doesn't have counts as a change.
func contentChanged(old *Article, next Article) bool {
	if old.CoverImagePath != next.CoverImagePath {
		return true
	}
	stored := make(map[string]ArticleTranslation, len(old.Translations))
	for _, t := range old.Translations {
		stored[t.LangCode] = t
	}
	for _, t := range next.Translations {
		o, ok := stored[t.LangCode]
		if !ok || o.Title != t.Title || o.Excerpt != t.Excerpt || o.Body != t.Body {
			return true
		}
	}
	return false
}

// contentUpdatedExpr returns the SQL expression for the new content_updated_at
// value. A live article whose content changes gets the current time; an article
// going live (publish, republish, or a scheduled date moved into the past)
// starts fresh with NULL; anything else keeps the stored value.
func contentUpdatedExpr(wasLive, willBeLive, changed bool) string {
	switch {
	case wasLive && willBeLive && changed:
		return "CURRENT_TIMESTAMP"
	case !wasLive && willBeLive:
		return "NULL"
	default:
		return "content_updated_at"
	}
}

// UpdateArticle updates the shared fields and upserts all provided translations.
// It also maintains content_updated_at (see contentUpdatedExpr).
func (r *Repository) UpdateArticle(ctx context.Context, a Article, knownUpdatedAt string) error {
	old, err := r.GetArticleByID(ctx, a.ID)
	if err != nil {
		return err
	}
	if old == nil {
		return ErrStaleWrite
	}
	now := time.Now()
	expr := contentUpdatedExpr(isLive(old.PublishedAt, now), isLive(a.PublishedAt, now), contentChanged(old, a))

	res, err := r.q.ExecContext(ctx, `
		UPDATE articles
		SET is_featured=?, cover_image_path=?, published_at=?, updated_at=CURRENT_TIMESTAMP,
		    content_updated_at=`+expr+`
		WHERE id=? AND updated_at=?`,
		boolToInt(a.IsFeatured), a.CoverImagePath, timePtrToStr(a.PublishedAt), a.ID, knownUpdatedAt,
	)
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

	for _, t := range a.Translations {
		if _, err := r.q.ExecContext(ctx, `
			INSERT INTO article_translations
				(article_id, lang_code, slug, title, excerpt, body, tag, meta_title, meta_description)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(article_id, lang_code) DO UPDATE SET
				slug=excluded.slug, title=excluded.title, excerpt=excluded.excerpt,
				body=excluded.body, tag=excluded.tag,
				meta_title=excluded.meta_title, meta_description=excluded.meta_description`,
			a.ID, t.LangCode, t.Slug, t.Title, t.Excerpt, t.Body, t.Tag, t.MetaTitle, t.MetaDescription,
		); err != nil {
			return fmt.Errorf("upsert translation %s: %w", t.LangCode, err)
		}
	}
	return nil
}

// SetArticlePublishedAt changes only an article's publish date (nil = draft),
// guarded by the optimistic-concurrency stamp. Content is untouched, so
// content_updated_at only resets when the article goes live again.
func (r *Repository) SetArticlePublishedAt(ctx context.Context, id int64, publishedAt *time.Time, knownUpdatedAt string) error {
	old, err := r.GetArticleByID(ctx, id)
	if err != nil {
		return err
	}
	if old == nil {
		return ErrStaleWrite
	}
	now := time.Now()
	expr := contentUpdatedExpr(isLive(old.PublishedAt, now), isLive(publishedAt, now), false)
	res, err := r.q.ExecContext(ctx, `
		UPDATE articles
		SET published_at=?, updated_at=CURRENT_TIMESTAMP, content_updated_at=`+expr+`
		WHERE id=? AND updated_at=?`,
		timePtrToStr(publishedAt), id, knownUpdatedAt,
	)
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
	return nil
}

// CountArticlesPublishedBetween counts articles with after < published_at <= upTo.
// Both bounds use the SQLite datetime layout (UTC).
func (r *Repository) CountArticlesPublishedBetween(ctx context.Context, after, upTo string) (int, error) {
	var n int
	err := r.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM articles WHERE published_at > ? AND published_at <= ?`,
		after, upTo,
	).Scan(&n)
	return n, err
}

// GetSchedulerState reads a background-job value; ok is false when unset.
func (r *Repository) GetSchedulerState(ctx context.Context, key string) (value string, ok bool, err error) {
	err = r.q.QueryRowContext(ctx, `SELECT value FROM scheduler_state WHERE key = ?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

// SetSchedulerState upserts a background-job value.
func (r *Repository) SetSchedulerState(ctx context.Context, key, value string) error {
	_, err := r.q.ExecContext(ctx,
		`INSERT INTO scheduler_state (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, value)
	return err
}

// SlugConflictExists returns true if any translation (excluding the given articleID) uses the slug.
func (r *Repository) SlugConflictExists(ctx context.Context, slug, langCode string, excludeArticleID int64) (bool, error) {
	var count int
	err := r.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM article_translations WHERE slug = ? AND lang_code = ? AND article_id != ?`,
		slug, langCode, excludeArticleID,
	).Scan(&count)
	return count > 0, err
}

// DeleteArticle deletes an article; CASCADE removes its translations.
func (r *Repository) DeleteArticle(ctx context.Context, id int64) error {
	_, err := r.q.ExecContext(ctx, `DELETE FROM articles WHERE id = ?`, id)
	return err
}

// RestoreArticle puts an article back to a snapshot: the row is re-inserted
// under a.ID when it was deleted (or updated in place, keeping created_at)
// and its translations are replaced by a's. updated_at becomes now;
// content_updated_at is kept, or NULL for a re-inserted row.
func (r *Repository) RestoreArticle(ctx context.Context, a Article) error {
	return r.InTx(ctx, func(tx *Repository) error {
		if _, err := tx.q.ExecContext(ctx, `
			INSERT INTO articles (id, is_featured, cover_image_path, published_at)
			VALUES (?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				is_featured=excluded.is_featured, cover_image_path=excluded.cover_image_path,
				published_at=excluded.published_at, updated_at=CURRENT_TIMESTAMP`,
			a.ID, boolToInt(a.IsFeatured), a.CoverImagePath, timePtrToStr(a.PublishedAt),
		); err != nil {
			return err
		}
		if _, err := tx.q.ExecContext(ctx, `DELETE FROM article_translations WHERE article_id = ?`, a.ID); err != nil {
			return err
		}
		for _, t := range a.Translations {
			if _, err := tx.q.ExecContext(ctx, `
				INSERT INTO article_translations
					(article_id, lang_code, slug, title, excerpt, body, tag, meta_title, meta_description)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				a.ID, t.LangCode, t.Slug, t.Title, t.Excerpt, t.Body, t.Tag, t.MetaTitle, t.MetaDescription,
			); err != nil {
				return fmt.Errorf("restore translation %s: %w", t.LangCode, err)
			}
		}
		return nil
	})
}

// ── ContactSubmissions ────────────────────────────────────────────────────────

func (r *Repository) CreateContactSubmission(ctx context.Context, cs ContactSubmission) (int64, error) {
	res, err := r.q.ExecContext(ctx, `
		INSERT INTO contact_submissions
			(first_name, last_name, company, email, phone, message, privacy_agreed, ip_hash)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		cs.FirstName, cs.LastName, cs.Company, cs.Email, cs.Phone,
		cs.Message, boolToInt(cs.PrivacyAgreed), cs.IPHash,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *Repository) ListContactSubmissions(ctx context.Context, limit, offset int) ([]ContactSubmission, int, error) {
	var total int
	if err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM contact_submissions`).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.q.QueryContext(ctx, `
		SELECT id, first_name, last_name, company, email, phone, message, privacy_agreed, ip_hash, created_at
		FROM contact_submissions ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		limit, offset,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var result []ContactSubmission
	for rows.Next() {
		var cs ContactSubmission
		var pa int
		var ca string
		if err := rows.Scan(
			&cs.ID, &cs.FirstName, &cs.LastName, &cs.Company, &cs.Email,
			&cs.Phone, &cs.Message, &pa, &cs.IPHash, &ca,
		); err != nil {
			return nil, 0, err
		}
		cs.PrivacyAgreed = pa == 1
		cs.CreatedAt = parseDateTime(ca)
		result = append(result, cs)
	}
	return result, total, rows.Err()
}

// DeleteContactSubmission deletes a contact form submission; found is
// false when there was none with that id.
func (r *Repository) DeleteContactSubmission(ctx context.Context, id int64) (found bool, err error) {
	res, err := r.q.ExecContext(ctx, `DELETE FROM contact_submissions WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ── Newsletter ────────────────────────────────────────────────────────────────

func (r *Repository) CreateNewsletterSubscriber(ctx context.Context, email, ipHash string) error {
	_, err := r.q.ExecContext(ctx,
		`INSERT OR IGNORE INTO newsletter_subscribers (email, ip_hash) VALUES (?, ?)`,
		email, ipHash,
	)
	return err
}

func (r *Repository) ListNewsletterSubscribers(ctx context.Context, limit, offset int) ([]NewsletterSubscriber, int, error) {
	var total int
	if err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM newsletter_subscribers`).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.q.QueryContext(ctx, `
		SELECT id, email, ip_hash, subscribed_at, unsubscribed_at
		FROM newsletter_subscribers ORDER BY subscribed_at DESC LIMIT ? OFFSET ?`,
		limit, offset,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var result []NewsletterSubscriber
	for rows.Next() {
		var s NewsletterSubscriber
		var sa string
		var ua sql.NullString
		if err := rows.Scan(&s.ID, &s.Email, &s.IPHash, &sa, &ua); err != nil {
			return nil, 0, err
		}
		s.SubscribedAt = parseDateTime(sa)
		s.UnsubscribedAt = parseDateTimePtr(ua)
		result = append(result, s)
	}
	return result, total, rows.Err()
}

func (r *Repository) UnsubscribeByEmail(ctx context.Context, email string) (bool, error) {
	res, err := r.q.ExecContext(ctx,
		`UPDATE newsletter_subscribers SET unsubscribed_at = CURRENT_TIMESTAMP WHERE email = ?`, email)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ── Media ─────────────────────────────────────────────────────────────────────

func (r *Repository) CreateMediaFile(ctx context.Context, m MediaFile) (int64, error) {
	res, err := r.q.ExecContext(ctx,
		`INSERT INTO media_files (filename, original_name, mime_type, size_bytes, width, height, thumb_filename, og_filename, source_key)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.Filename, m.OriginalName, m.MimeType, m.SizeBytes, m.Width, m.Height, m.ThumbFilename, m.OGFilename,
		nullIfEmpty(m.SourceKey),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (r *Repository) ListMediaFiles(ctx context.Context, limit, offset int) ([]MediaFile, int, error) {
	var total int
	if err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_files`).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := r.q.QueryContext(ctx, `
		SELECT `+mediaCols+`
		FROM media_files ORDER BY uploaded_at DESC LIMIT ? OFFSET ?`,
		limit, offset,
	)
	if err != nil {
		return nil, 0, err
	}
	result, err := scanMediaRows(rows)
	return result, total, err
}

// ListAllMediaFiles returns every media row ordered by id (used by the backfill).
func (r *Repository) ListAllMediaFiles(ctx context.Context) ([]MediaFile, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT `+mediaCols+` FROM media_files ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return scanMediaRows(rows)
}

// UpdateMediaVariants records the dimensions and generated variant filenames of a media row.
func (r *Repository) UpdateMediaVariants(ctx context.Context, id int64, width, height int, thumb, og string) error {
	_, err := r.q.ExecContext(ctx,
		`UPDATE media_files SET width = ?, height = ?, thumb_filename = ?, og_filename = ? WHERE id = ?`,
		width, height, thumb, og, id,
	)
	return err
}

const mediaCols = `id, filename, original_name, mime_type, size_bytes, uploaded_at, width, height, thumb_filename, og_filename, COALESCE(source_key, '')`

type rowScanner interface{ Scan(dest ...any) error }

func scanMediaRow(row rowScanner) (MediaFile, error) {
	var mf MediaFile
	var ua string
	err := row.Scan(&mf.ID, &mf.Filename, &mf.OriginalName, &mf.MimeType, &mf.SizeBytes, &ua,
		&mf.Width, &mf.Height, &mf.ThumbFilename, &mf.OGFilename, &mf.SourceKey)
	if err != nil {
		return mf, err
	}
	mf.UploadedAt = parseDateTime(ua)
	return mf, nil
}

func scanMediaRows(rows *sql.Rows) ([]MediaFile, error) {
	defer rows.Close()
	var result []MediaFile
	for rows.Next() {
		mf, err := scanMediaRow(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, mf)
	}
	return result, rows.Err()
}

func (r *Repository) GetMediaFile(ctx context.Context, id int64) (*MediaFile, error) {
	mf, err := scanMediaRow(r.q.QueryRowContext(ctx,
		`SELECT `+mediaCols+` FROM media_files WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &mf, nil
}

func (r *Repository) DeleteMediaFile(ctx context.Context, id int64) error {
	_, err := r.q.ExecContext(ctx, `DELETE FROM media_files WHERE id = ?`, id)
	return err
}

// FindMediaBySource returns the upload recorded under source key key, or nil.
func (r *Repository) FindMediaBySource(ctx context.Context, key string) (*MediaFile, error) {
	mf, err := scanMediaRow(r.q.QueryRowContext(ctx,
		`SELECT `+mediaCols+` FROM media_files WHERE source_key = ?`, key))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &mf, nil
}

// SearchMediaFiles lists the media whose original or stored file name contains query
// (case-insensitive for ASCII), newest first, with the total match count.
func (r *Repository) SearchMediaFiles(ctx context.Context, query string, limit, offset int) ([]MediaFile, int, error) {
	pattern := "%" + likeEscaper.Replace(query) + "%"
	var total int
	if err := r.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM media_files WHERE original_name LIKE ? ESCAPE '\' OR filename LIKE ? ESCAPE '\'`, pattern, pattern).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.q.QueryContext(ctx, `
		SELECT `+mediaCols+`
		FROM media_files WHERE original_name LIKE ? ESCAPE '\' OR filename LIKE ? ESCAPE '\'
		ORDER BY uploaded_at DESC LIMIT ? OFFSET ?`,
		pattern, pattern, limit, offset,
	)
	if err != nil {
		return nil, 0, err
	}
	result, err := scanMediaRows(rows)
	return result, total, err
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// mediaReferenceColumns are the text columns the site renders that can name
// an upload, as "table.column".
var mediaReferenceColumns = []string{
	"site_settings.value",
	"page_translations.sections",
	"page_translations.body",
	"article_translations.body",
	"articles.cover_image_path",
	"product_images.path",
	"product_translations.description",
	"product_translations.excerpt",
	"staff.image",
	"staff_translations.description",
}

// MediaReferenced reports whether any rendered content mentions filename
// (settings, pages, articles, products, staff). Upload names are UUIDs, so
// a substring match does not confuse files.
func (r *Repository) MediaReferenced(ctx context.Context, filename string) (bool, error) {
	if filename == "" {
		return false, nil
	}
	parts := make([]string, 0, len(mediaReferenceColumns))
	args := make([]any, 0, len(mediaReferenceColumns))
	for _, tc := range mediaReferenceColumns {
		table, col, _ := strings.Cut(tc, ".")
		parts = append(parts, `EXISTS (SELECT 1 FROM `+table+` WHERE instr(`+col+`, ?) > 0)`)
		args = append(args, filename)
	}
	var found bool
	err := r.q.QueryRowContext(ctx, `SELECT `+strings.Join(parts, " OR "), args...).Scan(&found)
	return found, err
}

// ── Site Settings ─────────────────────────────────────────────────────────────

// GetSetting fetches a single setting value by key. Returns "" if not found.
func (r *Repository) GetSetting(ctx context.Context, key string) (string, error) {
	var value string
	err := r.q.QueryRowContext(ctx,
		`SELECT value FROM site_settings WHERE key = ?`, key,
	).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return value, err
}

// GetSettingRow returns a setting's value and updated_at stamp; ok is false
// when the key does not exist.
func (r *Repository) GetSettingRow(ctx context.Context, key string) (value, updatedAt string, ok bool, err error) {
	err = r.q.QueryRowContext(ctx,
		`SELECT value, updated_at FROM site_settings WHERE key = ?`, key,
	).Scan(&value, &updatedAt)
	if err == sql.ErrNoRows {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return value, updatedAt, true, nil
}

// DeleteSetting removes a setting row; a missing key is not an error.
func (r *Repository) DeleteSetting(ctx context.Context, key string) error {
	_, err := r.q.ExecContext(ctx, `DELETE FROM site_settings WHERE key = ?`, key)
	return err
}

// SetSetting upserts a single setting row.
func (r *Repository) SetSetting(ctx context.Context, key, value string) error {
	_, err := r.q.ExecContext(ctx,
		`INSERT INTO site_settings (key, value, updated_at)
		 VALUES (?, ?, CURRENT_TIMESTAMP)
		 ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=CURRENT_TIMESTAMP`,
		key, value,
	)
	return err
}

// settingsStampExcluded are the settings keys that don't count towards the
// global settings stamp: block_patterns is editor data saved mid-edit, and
// agent_retention_days is set from Settings → Agents. Neither may make a
// builder's or the settings page's save stale.
var settingsStampExcluded = []string{"block_patterns", "agent_retention_days"}

// settingsMaxUpdatedAtQuery reads the global settings stamp; its arguments
// are settingsStampExcluded.
var settingsMaxUpdatedAtQuery = `SELECT MAX(updated_at) FROM site_settings WHERE key NOT IN (?` +
	strings.Repeat(", ?", len(settingsStampExcluded)-1) + `)`

func settingsStampArgs() []any {
	args := make([]any, len(settingsStampExcluded))
	for i, k := range settingsStampExcluded {
		args[i] = k
	}
	return args
}

// GetSettingsMaxUpdatedAt returns MAX(updated_at) across the site_settings rows
// (except settingsStampExcluded) as a datetime string ("2006-01-02 15:04:05"). Returns "" if there are none.
func (r *Repository) GetSettingsMaxUpdatedAt(ctx context.Context) (string, error) {
	var ns sql.NullString
	err := r.q.QueryRowContext(ctx, settingsMaxUpdatedAtQuery, settingsStampArgs()...).Scan(&ns)
	if err != nil {
		return "", err
	}
	return ns.String, nil
}

// SetSettingIfFresh upserts a settings key only when the global settings stamp
// (see GetSettingsMaxUpdatedAt) equals knownUpdatedAt, or when knownUpdatedAt is "" (first-ever write for any key).
// Returns ErrStaleWrite when the check fails.
func (r *Repository) SetSettingIfFresh(ctx context.Context, key, value, knownUpdatedAt string) error {
	return r.InTx(ctx, func(t *Repository) error {
		tx := t.q

		if knownUpdatedAt != "" {
			var ns sql.NullString
			if err := tx.QueryRowContext(ctx, settingsMaxUpdatedAtQuery, settingsStampArgs()...).Scan(&ns); err != nil {
				return err
			}
			if ns.String != knownUpdatedAt {
				return ErrStaleWrite
			}
		}

		if _, err := tx.ExecContext(ctx,
			`INSERT INTO site_settings (key, value, updated_at)
			 VALUES (?, ?, CURRENT_TIMESTAMP)
			 ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=CURRENT_TIMESTAMP`,
			key, value,
		); err != nil {
			return err
		}

		return nil
	})
}

// GetAllSettings returns every settings row as a map[key]value.
func (r *Repository) GetAllSettings(ctx context.Context) (map[string]string, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT key, value FROM site_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		result[k] = v
	}
	return result, rows.Err()
}

// ── Pages ─────────────────────────────────────────────────────────────────────

const pageCols = `id, is_published, created_at, updated_at`

func scanPageRow(row interface{ Scan(dest ...any) error }) (*Page, error) {
	var p Page
	var isPublished int
	var createdAt, updatedAt string
	if err := row.Scan(&p.ID, &isPublished, &createdAt, &updatedAt); err != nil {
		return nil, err
	}
	p.IsPublished = isPublished == 1
	p.CreatedAt = parseDateTime(createdAt)
	p.UpdatedAt = parseDateTime(updatedAt)
	return &p, nil
}

func (r *Repository) loadPageTranslations(ctx context.Context, ids []int64) (map[int64][]PageTranslation, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	in := make([]interface{}, len(ids))
	ph := make([]byte, 0, len(ids)*2)
	for i, id := range ids {
		in[i] = id
		if i > 0 {
			ph = append(ph, ',')
		}
		ph = append(ph, '?')
	}
	rows, err := r.q.QueryContext(ctx,
		`SELECT page_id, lang_code, slug, title, body, sections, meta_title, meta_description
		 FROM page_translations WHERE page_id IN (`+string(ph)+`)
		 ORDER BY page_id, lang_code`,
		in...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[int64][]PageTranslation)
	for rows.Next() {
		var t PageTranslation
		var sectionsStr string
		if err := rows.Scan(&t.PageID, &t.LangCode, &t.Slug, &t.Title, &t.Body, &sectionsStr, &t.MetaTitle, &t.MetaDescription); err != nil {
			return nil, err
		}
		if sectionsStr == "" {
			sectionsStr = "[]"
		}
		t.Sections = json.RawMessage(sectionsStr)
		result[t.PageID] = append(result[t.PageID], t)
	}
	return result, rows.Err()
}

// ListAllPages returns all pages with translations (admin use).
func (r *Repository) ListAllPages(ctx context.Context, limit, offset int) ([]Page, int, error) {
	var total int
	if err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM pages`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.q.QueryContext(ctx,
		`SELECT `+pageCols+` FROM pages ORDER BY created_at DESC LIMIT ? OFFSET ?`,
		limit, offset,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var pages []Page
	var ids []int64
	for rows.Next() {
		p, err := scanPageRow(rows)
		if err != nil {
			return nil, 0, err
		}
		pages = append(pages, *p)
		ids = append(ids, p.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	tm, err := r.loadPageTranslations(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	for i := range pages {
		pages[i].Translations = tm[pages[i].ID]
		if pages[i].Translations == nil {
			pages[i].Translations = []PageTranslation{}
		}
	}
	return pages, total, nil
}

// ListPublishedPages returns published pages for a given language.
func (r *Repository) ListPublishedPages(ctx context.Context, langCode string) ([]PublicPage, error) {
	rows, err := r.q.QueryContext(ctx, `
		SELECT p.id, p.is_published, p.created_at, p.updated_at,
		       t.lang_code, t.slug, t.title, t.body, t.sections, t.meta_title, t.meta_description
		FROM pages p
		JOIN page_translations t ON t.page_id = p.id
		WHERE p.is_published = 1 AND t.lang_code = ?
		ORDER BY p.created_at DESC`,
		langCode,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []PublicPage
	for rows.Next() {
		var pp PublicPage
		var isPublished int
		var ca, ua string
		var sectionsStr string
		if err := rows.Scan(
			&pp.ID, &isPublished, &ca, &ua,
			&pp.LangCode, &pp.Slug, &pp.Title, &pp.Body, &sectionsStr, &pp.MetaTitle, &pp.MetaDescription,
		); err != nil {
			return nil, err
		}
		if sectionsStr == "" {
			sectionsStr = "[]"
		}
		pp.Sections = json.RawMessage(sectionsStr)
		pp.IsPublished = isPublished == 1
		pp.CreatedAt = parseDateTime(ca)
		pp.UpdatedAt = parseDateTime(ua)
		result = append(result, pp)
	}
	return result, rows.Err()
}

// GetPublishedPageBySlug returns a single published page for the given slug + lang.
func (r *Repository) GetPublishedPageBySlug(ctx context.Context, slug, langCode string) (*PublicPage, error) {
	var pp PublicPage
	var isPublished int
	var ca, ua string
	var sectionsStr string
	err := r.q.QueryRowContext(ctx, `
		SELECT p.id, p.is_published, p.created_at, p.updated_at,
		       t.lang_code, t.slug, t.title, t.body, t.sections, t.meta_title, t.meta_description
		FROM pages p
		JOIN page_translations t ON t.page_id = p.id
		WHERE t.slug = ? AND t.lang_code = ? AND p.is_published = 1`,
		slug, langCode,
	).Scan(&pp.ID, &isPublished, &ca, &ua,
		&pp.LangCode, &pp.Slug, &pp.Title, &pp.Body, &sectionsStr, &pp.MetaTitle, &pp.MetaDescription)
	if sectionsStr == "" {
		sectionsStr = "[]"
	}
	pp.Sections = json.RawMessage(sectionsStr)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	pp.IsPublished = isPublished == 1
	pp.CreatedAt = parseDateTime(ca)
	pp.UpdatedAt = parseDateTime(ua)
	return &pp, nil
}

// GetPageByID returns a page with all translations (admin use).
func (r *Repository) GetPageByID(ctx context.Context, id int64) (*Page, error) {
	row := r.q.QueryRowContext(ctx, `SELECT `+pageCols+` FROM pages WHERE id = ?`, id)
	p, err := scanPageRow(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	tm, err := r.loadPageTranslations(ctx, []int64{p.ID})
	if err != nil {
		return nil, err
	}
	p.Translations = tm[p.ID]
	if p.Translations == nil {
		p.Translations = []PageTranslation{}
	}
	return p, nil
}

// CreatePage inserts a new page and its translations.
func (r *Repository) CreatePage(ctx context.Context, p Page) (int64, error) {
	res, err := r.q.ExecContext(ctx,
		`INSERT INTO pages (is_published) VALUES (?)`, boolToInt(p.IsPublished))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, t := range p.Translations {
		// Skip non-default translations that have no slug — nothing to persist.
		if t.Slug == "" {
			continue
		}
		if _, err := r.q.ExecContext(ctx, `
			INSERT INTO page_translations (page_id, lang_code, slug, title, body, sections, meta_title, meta_description)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, t.LangCode, t.Slug, t.Title, t.Body, sectionsJSON(t.Sections), t.MetaTitle, t.MetaDescription,
		); err != nil {
			return 0, fmt.Errorf("insert page translation %s: %w", t.LangCode, err)
		}
	}
	return id, nil
}

// UpdatePage updates shared fields and upserts translations.
func (r *Repository) UpdatePage(ctx context.Context, p Page, knownUpdatedAt string) error {
	res, err := r.q.ExecContext(ctx,
		`UPDATE pages SET is_published=?, updated_at=CURRENT_TIMESTAMP WHERE id=? AND updated_at=?`,
		boolToInt(p.IsPublished), p.ID, knownUpdatedAt,
	)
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
	for _, t := range p.Translations {
		// Skip non-default translations that have no slug — nothing to persist.
		if t.Slug == "" {
			continue
		}
		if _, err := r.q.ExecContext(ctx, `
			INSERT INTO page_translations (page_id, lang_code, slug, title, body, sections, meta_title, meta_description)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(page_id, lang_code) DO UPDATE SET
				slug=excluded.slug, title=excluded.title, body=excluded.body,
				sections=excluded.sections,
				meta_title=excluded.meta_title, meta_description=excluded.meta_description`,
			p.ID, t.LangCode, t.Slug, t.Title, t.Body, sectionsJSON(t.Sections), t.MetaTitle, t.MetaDescription,
		); err != nil {
			return fmt.Errorf("upsert page translation %s: %w", t.LangCode, err)
		}
	}
	return nil
}

// DeletePage deletes a page; CASCADE removes its translations.
func (r *Repository) DeletePage(ctx context.Context, id int64) error {
	_, err := r.q.ExecContext(ctx, `DELETE FROM pages WHERE id = ?`, id)
	return err
}

// RestorePage puts a page back to a snapshot: the row is re-inserted under
// p.ID when it was deleted (or updated in place, keeping created_at) and its
// translations are replaced by p's. updated_at becomes now.
func (r *Repository) RestorePage(ctx context.Context, p Page) error {
	return r.InTx(ctx, func(tx *Repository) error {
		if _, err := tx.q.ExecContext(ctx, `
			INSERT INTO pages (id, is_published) VALUES (?, ?)
			ON CONFLICT(id) DO UPDATE SET
				is_published=excluded.is_published, updated_at=CURRENT_TIMESTAMP`,
			p.ID, boolToInt(p.IsPublished),
		); err != nil {
			return err
		}
		if _, err := tx.q.ExecContext(ctx, `DELETE FROM page_translations WHERE page_id = ?`, p.ID); err != nil {
			return err
		}
		for _, t := range p.Translations {
			if _, err := tx.q.ExecContext(ctx, `
				INSERT INTO page_translations (page_id, lang_code, slug, title, body, sections, meta_title, meta_description)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				p.ID, t.LangCode, t.Slug, t.Title, t.Body, sectionsJSON(t.Sections), t.MetaTitle, t.MetaDescription,
			); err != nil {
				return fmt.Errorf("restore page translation %s: %w", t.LangCode, err)
			}
		}
		return nil
	})
}

// PageSlugConflictExists returns true if a different page already uses the slug.
func (r *Repository) PageSlugConflictExists(ctx context.Context, slug, langCode string, excludePageID int64) (bool, error) {
	var count int
	err := r.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM page_translations WHERE slug = ? AND lang_code = ? AND page_id != ?`,
		slug, langCode, excludePageID,
	).Scan(&count)
	return count > 0, err
}

// ── Commerce events ───────────────────────────────────────────────────────────

// CommerceEventSeen reports whether a commerce event was fully handled.
func (r *Repository) CommerceEventSeen(ctx context.Context, id string) (bool, error) {
	var n int
	err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM commerce_events WHERE id = ?`, id).Scan(&n)
	return n > 0, err
}

// RecordCommerceEvent marks a commerce event as handled and drops its
// per-email records, in one transaction.
func (r *Repository) RecordCommerceEvent(ctx context.Context, id, typ string, at time.Time) error {
	return r.InTx(ctx, func(t *Repository) error {
		tx := t.q
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO commerce_events (id, type, received_at) VALUES (?, ?, ?) ON CONFLICT(id) DO NOTHING`,
			id, typ, at.UTC().Format(time.RFC3339)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM commerce_event_emails WHERE event_id = ?`, id); err != nil {
			return err
		}
		return nil
	})
}

// CommerceEventEmailSent reports whether the email kind was sent for the event.
func (r *Repository) CommerceEventEmailSent(ctx context.Context, eventID, kind string) (bool, error) {
	var n int
	err := r.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM commerce_event_emails WHERE event_id = ? AND kind = ?`, eventID, kind).Scan(&n)
	return n > 0, err
}

// MarkCommerceEventEmailSent records that the email kind was sent for the event.
func (r *Repository) MarkCommerceEventEmailSent(ctx context.Context, eventID, kind string) error {
	_, err := r.q.ExecContext(ctx,
		`INSERT INTO commerce_event_emails (event_id, kind) VALUES (?, ?) ON CONFLICT DO NOTHING`, eventID, kind)
	return err
}

// LinkTargetExists reports whether the page, article or product (kind) with
// id exists, published or not. Used to check link references.
func (r *Repository) LinkTargetExists(ctx context.Context, kind string, id int64) (bool, error) {
	table := map[string]string{"page": "pages", "article": "articles", "product": "products"}[kind]
	if table == "" {
		return false, nil
	}
	var one int
	err := r.q.QueryRowContext(ctx, `SELECT 1 FROM `+table+` WHERE id = ?`, id).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}
