package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"folio-commerce/internal/payments"
)

// DefaultCardWindowMinutes is how long a buyer has to pay a card order.
const DefaultCardWindowMinutes = 30

// Why card payment is not ready.
const (
	NotReadyNoProvider          = "no_provider"
	NotReadyInvalidSettings     = "invalid_settings"
	NotReadyNoSecret            = "no_secret"
	NotReadySecretUnreadable    = "secret_unreadable"
	NotReadyCurrencyUnsupported = "currency_unsupported"
	NotReadyMockDisabled        = "mock_disabled"
	NotReadyPublicURL           = "public_url"
)

// CardConfig is the card payment configuration and whether it can be used.
type CardConfig struct {
	Settings         payments.Settings
	WindowMinutes    int
	SecretSet        bool
	SecretUnreadable bool
	Ready            bool
	NotReadyReason   string
}

// PublicURLReachable reports whether u is an https URL whose host a bank
// could reach: not localhost, loopback, private, link-local or unspecified.
func PublicURLReachable(u string) bool {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil || p.Scheme != "https" {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(p.Hostname()), ".")
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() {
			return false
		}
	}
	return true
}

func secretAAD(provider string, mode payments.Mode) string {
	return provider + ":" + string(mode)
}

// cardConfig reads the card configuration through q; currency is the shop's.
func (s *Store) cardConfig(ctx context.Context, q rowsQueryer, currency string) (CardConfig, error) {
	cfg := CardConfig{WindowMinutes: DefaultCardWindowMinutes}
	rows, err := q.QueryContext(ctx, `SELECT key, value FROM settings
		WHERE key IN ('card_provider', 'card_payment_window_minutes')`)
	if err != nil {
		return cfg, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return cfg, err
		}
		switch k {
		case "card_provider":
			if err := json.Unmarshal([]byte(v), &cfg.Settings); err != nil {
				cfg.Settings = payments.Settings{} // unreadable settings count as none
			}
		case "card_payment_window_minutes":
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				cfg.WindowMinutes = n
			}
		}
	}
	if err := rows.Err(); err != nil {
		return cfg, err
	}
	rows.Close()

	var blob []byte
	err = q.QueryRowContext(ctx, `SELECT ciphertext FROM payment_secrets WHERE provider = ? AND mode = ?`,
		cfg.Settings.Provider, string(cfg.Settings.Mode)).Scan(&blob)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return cfg, err
	default:
		cfg.SecretSet = true
		if _, err := s.openSecret(cfg.Settings.Provider, cfg.Settings.Mode, blob); err != nil {
			cfg.SecretUnreadable = true
		}
	}

	prov, ok := payments.Get(cfg.Settings.Provider)
	switch {
	case !ok:
		cfg.NotReadyReason = NotReadyNoProvider
	case prov.ValidateSettings(cfg.Settings) != nil:
		cfg.NotReadyReason = NotReadyInvalidSettings
	case !slices.Contains(prov.Currencies(), currency):
		cfg.NotReadyReason = NotReadyCurrencyUnsupported
	case cfg.Settings.Mode == payments.ModeMock && !s.MockAllowed:
		cfg.NotReadyReason = NotReadyMockDisabled
	case cfg.Settings.Mode == payments.ModeProd && !PublicURLReachable(s.PublicURL):
		cfg.NotReadyReason = NotReadyPublicURL
	case !cfg.SecretSet:
		cfg.NotReadyReason = NotReadyNoSecret
	case cfg.SecretUnreadable:
		cfg.NotReadyReason = NotReadySecretUnreadable
	}
	cfg.Ready = cfg.NotReadyReason == ""
	return cfg, nil
}

func (s *Store) openSecret(provider string, mode payments.Mode, blob []byte) (payments.Secret, error) {
	plain, err := s.Cipher.Open(secretAAD(provider, mode), blob)
	if err != nil {
		return nil, err
	}
	var sec payments.Secret
	if err := json.Unmarshal(plain, &sec); err != nil {
		return nil, payments.ErrUnreadable
	}
	return sec, nil
}

// CardConfig reads the card configuration and its readiness.
func (s *Store) CardConfig(ctx context.Context) (CardConfig, error) {
	cur, err := s.currency(ctx, s.DB)
	if err != nil {
		return CardConfig{}, err
	}
	return s.cardConfig(ctx, s.DB, cur)
}

func (s *Store) currency(ctx context.Context, q rowsQueryer) (string, error) {
	set, err := s.readSettings(ctx, q)
	return set.Currency, err
}

// CardSecret returns the decrypted credentials of a provider and mode. It
// fails with payments.ErrUnreadable when they cannot be decrypted and with
// sql.ErrNoRows when none are stored.
func (s *Store) CardSecret(ctx context.Context, provider string, mode payments.Mode) (payments.Secret, error) {
	var blob []byte
	if err := s.DB.QueryRowContext(ctx, `SELECT ciphertext FROM payment_secrets WHERE provider = ? AND mode = ?`,
		provider, string(mode)).Scan(&blob); err != nil {
		return nil, err
	}
	return s.openSecret(provider, mode, blob)
}

// SaveCardConfig writes the card switch, provider settings and payment
// window. The secret is merged per field into the stored credentials of that
// provider and mode: a missing or blank field keeps its stored value.
func (s *Store) SaveCardConfig(ctx context.Context, enabled bool, set payments.Settings, windowMin int, secret payments.Secret) error {
	raw, err := json.Marshal(set)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range map[string]string{
		"card_enabled":                strconv.FormatBool(enabled),
		"card_provider":               string(raw),
		"card_payment_window_minutes": strconv.Itoa(windowMin),
	} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return err
		}
	}
	changed := payments.Secret{}
	for k, v := range secret {
		if v != "" {
			changed[k] = v
		}
	}
	if len(changed) > 0 && set.Provider != "" {
		// Merge per field: a blank field keeps its stored value. Stored
		// values that can no longer be decrypted are dropped.
		keep := payments.Secret{}
		var blob []byte
		err := tx.QueryRowContext(ctx, `SELECT ciphertext FROM payment_secrets WHERE provider = ? AND mode = ?`,
			set.Provider, string(set.Mode)).Scan(&blob)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil {
			if old, err := s.openSecret(set.Provider, set.Mode, blob); err == nil {
				keep = old
			}
		}
		for k, v := range changed {
			keep[k] = v
		}
		plain, err := json.Marshal(keep)
		if err != nil {
			return err
		}
		sealed, err := s.Cipher.Seal(secretAAD(set.Provider, set.Mode), plain)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO payment_secrets (provider, mode, ciphertext, updated_at)
			VALUES (?, ?, ?, ?) ON CONFLICT(provider, mode) DO UPDATE SET
			ciphertext = excluded.ciphertext, updated_at = excluded.updated_at`,
			set.Provider, string(set.Mode), sealed, time.Now().UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
