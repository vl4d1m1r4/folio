package handlers

import (
	"context"
	"encoding/json"

	"folio/internal/config"
	"folio/internal/emails"
	"folio/internal/models"
)

// siteLanguages are the stored "languages" setting, else those of
// config.yaml (cfg may be nil), else none.
func siteLanguages(ctx context.Context, repo *models.Repository, cfg *config.Config) []config.Language {
	if raw, err := repo.GetSetting(ctx, "languages"); err == nil && raw != "" && raw != "null" {
		var stored []config.Language
		if json.Unmarshal([]byte(raw), &stored) == nil && len(stored) > 0 {
			return stored
		}
	}
	if cfg != nil {
		return cfg.Languages
	}
	return nil
}

// siteDefaultLang is the default of the "languages" setting, else of
// config.yaml (cfg may be nil), else "en".
func siteDefaultLang(ctx context.Context, repo *models.Repository, cfg *config.Config) string {
	if langs := siteLanguages(ctx, repo, cfg); len(langs) > 0 {
		return (&config.Config{Languages: langs}).DefaultLanguage().Code
	}
	return "en"
}

// visitorLang is lang when it is one of the site's languages, else the
// site's default language.
func visitorLang(ctx context.Context, repo *models.Repository, cfg *config.Config, lang string) string {
	for _, l := range siteLanguages(ctx, repo, cfg) {
		if lang != "" && l.Code == lang {
			return lang
		}
	}
	return siteDefaultLang(ctx, repo, cfg)
}

// storedUIStrings returns the stored ui_strings by language; non-string
// values are ignored and a missing or broken setting gives nil (English
// defaults).
func storedUIStrings(ctx context.Context, repo *models.Repository) map[string]map[string]string {
	raw, err := repo.GetSetting(ctx, "ui_strings")
	if err != nil || raw == "" {
		return nil
	}
	var byLang map[string]map[string]any
	if json.Unmarshal([]byte(raw), &byLang) != nil {
		return nil
	}
	out := make(map[string]map[string]string, len(byLang))
	for lang, kv := range byLang {
		m := make(map[string]string, len(kv))
		for k, v := range kv {
			if s, ok := v.(string); ok {
				m[k] = s
			}
		}
		out[lang] = m
	}
	return out
}

// ownerEmailStrings are the email strings in the site's default language,
// the language of the emails sent to the site owner.
func ownerEmailStrings(ctx context.Context, repo *models.Repository, cfg *config.Config) map[string]string {
	lang := siteDefaultLang(ctx, repo, cfg)
	return emails.Strings(lang, lang, storedUIStrings(ctx, repo))
}

// siteInfo is the part of the "site" setting the emails use.
type siteInfo struct {
	Name         string `json:"name"`
	ContactEmail string `json:"contactEmail"`
	// ContactConfirmation: whether a contact form visitor gets a copy of
	// their message (off unless the owner turns it on).
	ContactConfirmation struct {
		Enabled bool `json:"enabled"`
	} `json:"contactConfirmation"`
}

// siteSetting reads the stored "site" setting; a missing or broken one
// gives the zero value.
func siteSetting(ctx context.Context, repo *models.Repository) (s siteInfo) {
	if raw, err := repo.GetSetting(ctx, "site"); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &s)
	}
	return s
}
