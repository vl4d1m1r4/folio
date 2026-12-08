package store

import (
	"context"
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
