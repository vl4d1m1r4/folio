package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Zone is a shipping zone: a flat rate for a set of countries, free when the
// subtotal reaches FreeOverMinor (if set).
type Zone struct {
	ID            int64    `json:"id"`
	Name          string   `json:"name"`
	Countries     []string `json:"countries"`
	RateMinor     int64    `json:"rate_minor"`
	FreeOverMinor *int64   `json:"free_over_minor"`
	Sort          int      `json:"sort"`
}

// Zones returns every zone ordered by sort, then id.
func (s *Store) Zones(ctx context.Context) ([]Zone, error) {
	return readZones(ctx, s.DB)
}

func readZones(ctx context.Context, q rowsQueryer) ([]Zone, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, name, countries, rate_minor, free_over_minor, sort
		FROM shipping_zones ORDER BY sort, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Zone{}
	for rows.Next() {
		var z Zone
		var countries string
		if err := rows.Scan(&z.ID, &z.Name, &countries, &z.RateMinor, &z.FreeOverMinor, &z.Sort); err != nil {
			return nil, err
		}
		z.Countries = splitCountries(countries)
		out = append(out, z)
	}
	return out, rows.Err()
}

// splitCountries parses the stored "MK,AL" list, trimming blanks.
func splitCountries(s string) []string {
	out := []string{}
	for _, c := range strings.Split(s, ",") {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// ZoneFor returns the first zone (zones are in sort, id order) that contains
// the country.
func ZoneFor(zones []Zone, country string) (Zone, bool) {
	for _, z := range zones {
		for _, c := range z.Countries {
			if c == country {
				return z, true
			}
		}
	}
	return Zone{}, false
}

// ShippingMinor is the zone's charge for a subtotal: free at or above the
// threshold when one is set, else the flat rate.
func (z Zone) ShippingMinor(subtotal int64) int64 {
	if z.FreeOverMinor != nil && subtotal >= *z.FreeOverMinor {
		return 0
	}
	return z.RateMinor
}

// CreateZone inserts a zone (its ID is ignored) and returns it with its id.
func (s *Store) CreateZone(ctx context.Context, z Zone) (Zone, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO shipping_zones (name, countries, rate_minor, free_over_minor, sort)
		VALUES (?, ?, ?, ?, ?)`, z.Name, strings.Join(z.Countries, ","), z.RateMinor, z.FreeOverMinor, z.Sort)
	if err != nil {
		return Zone{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Zone{}, err
	}
	return s.zone(ctx, id)
}

// UpdateZone replaces zone z.ID, or returns ErrNotFound.
func (s *Store) UpdateZone(ctx context.Context, z Zone) (Zone, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE shipping_zones SET name = ?, countries = ?, rate_minor = ?,
		free_over_minor = ?, sort = ? WHERE id = ?`,
		z.Name, strings.Join(z.Countries, ","), z.RateMinor, z.FreeOverMinor, z.Sort, z.ID)
	if err != nil {
		return Zone{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Zone{}, err
	} else if n == 0 {
		return Zone{}, ErrNotFound
	}
	return s.zone(ctx, z.ID)
}

// DeleteZone removes the zone, or returns ErrNotFound. Orders keep the zone
// name they were placed with.
func (s *Store) DeleteZone(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM shipping_zones WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) zone(ctx context.Context, id int64) (Zone, error) {
	var z Zone
	var countries string
	err := s.DB.QueryRowContext(ctx, `SELECT id, name, countries, rate_minor, free_over_minor, sort
		FROM shipping_zones WHERE id = ?`, id).Scan(&z.ID, &z.Name, &countries, &z.RateMinor, &z.FreeOverMinor, &z.Sort)
	if errors.Is(err, sql.ErrNoRows) {
		return Zone{}, ErrNotFound
	}
	if err != nil {
		return Zone{}, err
	}
	z.Countries = splitCountries(countries)
	return z, nil
}
