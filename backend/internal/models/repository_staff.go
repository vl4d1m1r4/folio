package models

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// mapStaffErr converts a staff.calendar_id uniqueness violation to ErrDuplicate.
func mapStaffErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "staff.calendar_id") {
		return ErrDuplicate
	}
	return err
}

const staffCols = `id, calendar_id, active, image, sort`

func scanStaff(sc interface{ Scan(...any) error }) (Staff, error) {
	var s Staff
	var active int
	if err := sc.Scan(&s.ID, &s.CalendarID, &active, &s.Image, &s.Sort); err != nil {
		return s, err
	}
	s.Active = active != 0
	s.Translations = []StaffTranslation{}
	return s, nil
}

// ListStaff returns every staff profile, by sort then id, with translations.
func (r *Repository) ListStaff(ctx context.Context) ([]Staff, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT `+staffCols+` FROM staff ORDER BY sort, id`)
	if err != nil {
		return nil, err
	}
	items := []Staff{}
	idx := map[int64]int{}
	for rows.Next() {
		s, err := scanStaff(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		idx[s.ID] = len(items)
		items = append(items, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = r.q.QueryContext(ctx,
		`SELECT staff_id, lang_code, name, description FROM staff_translations ORDER BY staff_id, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var t StaffTranslation
		if err := rows.Scan(&id, &t.LangCode, &t.Name, &t.Description); err != nil {
			return nil, err
		}
		if i, ok := idx[id]; ok {
			items[i].Translations = append(items[i].Translations, t)
		}
	}
	return items, rows.Err()
}

// GetStaff returns one staff profile with translations, or ErrNotFound.
func (r *Repository) GetStaff(ctx context.Context, id int64) (*Staff, error) {
	s, err := scanStaff(r.q.QueryRowContext(ctx, `SELECT `+staffCols+` FROM staff WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := r.q.QueryContext(ctx,
		`SELECT lang_code, name, description FROM staff_translations WHERE staff_id = ? ORDER BY rowid`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t StaffTranslation
		if err := rows.Scan(&t.LangCode, &t.Name, &t.Description); err != nil {
			return nil, err
		}
		s.Translations = append(s.Translations, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &s, nil
}

// StaffByCalendar returns every staff profile keyed by its calendar id.
func (r *Repository) StaffByCalendar(ctx context.Context) (map[int64]Staff, error) {
	items, err := r.ListStaff(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]Staff, len(items))
	for _, s := range items {
		out[s.CalendarID] = s
	}
	return out, nil
}

// CreateStaff inserts a staff profile and its translations. A calendar that
// already has a profile gives ErrDuplicate.
func (r *Repository) CreateStaff(ctx context.Context, s Staff) (int64, error) {
	var result int64
	err := r.InTx(ctx, func(t *Repository) error {
		tx := t.q
		res, err := tx.ExecContext(ctx,
			`INSERT INTO staff (calendar_id, active, image, sort) VALUES (?, ?, ?, ?)`,
			s.CalendarID, boolToInt(s.Active), s.Image, s.Sort)
		if err != nil {
			return mapStaffErr(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if err := writeStaffTranslations(ctx, tx, id, s.Translations); err != nil {
			return err
		}
		result = id
		return nil
	})
	return result, err
}

// UpdateStaff overwrites a staff profile and replaces its translations.
// ErrNotFound when absent, ErrDuplicate when the calendar has another profile.
func (r *Repository) UpdateStaff(ctx context.Context, s Staff) error {
	return r.InTx(ctx, func(t *Repository) error {
		tx := t.q
		res, err := tx.ExecContext(ctx, `
			UPDATE staff SET calendar_id=?, active=?, image=?, sort=?, updated_at=CURRENT_TIMESTAMP
			WHERE id=?`,
			s.CalendarID, boolToInt(s.Active), s.Image, s.Sort, s.ID)
		if err != nil {
			return mapStaffErr(err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM staff_translations WHERE staff_id = ?`, s.ID); err != nil {
			return err
		}
		if err := writeStaffTranslations(ctx, tx, s.ID, s.Translations); err != nil {
			return err
		}
		return nil
	})
}

func writeStaffTranslations(ctx context.Context, tx DBTX, id int64, ts []StaffTranslation) error {
	for _, t := range ts {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO staff_translations (staff_id, lang_code, name, description) VALUES (?, ?, ?, ?)
			ON CONFLICT(staff_id, lang_code) DO UPDATE SET name=excluded.name, description=excluded.description`,
			id, t.LangCode, t.Name, t.Description); err != nil {
			return fmt.Errorf("upsert staff translation %s: %w", t.LangCode, err)
		}
	}
	return nil
}

// DeleteStaff removes a staff profile (translations cascade), or ErrNotFound.
func (r *Repository) DeleteStaff(ctx context.Context, id int64) error {
	res, err := r.q.ExecContext(ctx, `DELETE FROM staff WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListPublicStaff returns the active staff profiles in lang, by sort then id.
// A blank name or description falls back to fallbackLang; the image is
// resolved from media_files like product images, nil when there is none.
func (r *Repository) ListPublicStaff(ctx context.Context, lang, fallbackLang string) ([]PublicStaff, error) {
	rows, err := r.q.QueryContext(ctx, `
		SELECT s.id, s.calendar_id,
		       COALESCE(NULLIF(t.name, ''), f.name, ''),
		       COALESCE(NULLIF(t.description, ''), f.description, ''),
		       s.image,
		       COALESCE(m.thumb_filename, ''), COALESCE(m.og_filename, ''), COALESCE(m.width, 0), COALESCE(m.height, 0)
		FROM staff s
		LEFT JOIN staff_translations t ON t.staff_id = s.id AND t.lang_code = ?
		LEFT JOIN staff_translations f ON f.staff_id = s.id AND f.lang_code = ?
		LEFT JOIN media_files m ON m.id = (
			SELECT id FROM media_files WHERE filename = s.image ORDER BY id DESC LIMIT 1)
		WHERE s.active = 1
		ORDER BY s.sort, s.id`, lang, fallbackLang)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []PublicStaff{}
	for rows.Next() {
		var p PublicStaff
		var img CoverImage
		if err := rows.Scan(&p.ID, &p.CalendarID, &p.Name, &p.Description,
			&img.Src, &img.Thumb, &img.OG, &img.Width, &img.Height); err != nil {
			return nil, err
		}
		if img.Src != "" {
			p.Image = &img
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

// ProductIDsUsingCalendar returns the ids of the products bookable with the
// calendar, ascending.
func (r *Repository) ProductIDsUsingCalendar(ctx context.Context, calendarID int64) ([]int64, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT product_id FROM product_calendars WHERE calendar_id = ? ORDER BY product_id`, calendarID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// CalendarInPersonStepUse reports whether a product with the person step
// (choose_person set, or two or more linked calendars) links the calendar.
func (r *Repository) CalendarInPersonStepUse(ctx context.Context, calendarID int64) (bool, error) {
	var n int
	err := r.q.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM product_calendars pc
		WHERE pc.calendar_id = ?
		  AND (COALESCE((SELECT choose_person FROM product_booking pb WHERE pb.product_id = pc.product_id), 0) = 1
		       OR (SELECT COUNT(*) FROM product_calendars x WHERE x.product_id = pc.product_id) >= 2)`,
		calendarID).Scan(&n)
	return n > 0, err
}

// RestoreStaff puts a staff profile back under its id (created_at kept when
// it exists) and replaces its translations. ErrDuplicate when another
// profile now has the calendar.
func (r *Repository) RestoreStaff(ctx context.Context, s Staff) error {
	return r.InTx(ctx, func(t *Repository) error {
		tx := t.q
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO staff (id, calendar_id, active, image, sort) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				calendar_id=excluded.calendar_id, active=excluded.active, image=excluded.image,
				sort=excluded.sort, updated_at=CURRENT_TIMESTAMP`,
			s.ID, s.CalendarID, boolToInt(s.Active), s.Image, s.Sort); err != nil {
			return mapStaffErr(err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM staff_translations WHERE staff_id = ?`, s.ID); err != nil {
			return err
		}
		return writeStaffTranslations(ctx, tx, s.ID, s.Translations)
	})
}
