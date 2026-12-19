package models

import (
	"encoding/json"
	"errors"
	"time"
)

// ErrStaleWrite is returned when an update is rejected because the record was
// modified by another request since the client loaded it.
var ErrStaleWrite = errors.New("stale write: record was modified by another request")

// AdminUser is an authenticated admin account.
type AdminUser struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`

	TOTPSecret         string     `json:"-"`
	TOTPEnabled        bool       `json:"totp_enabled"`
	TOTPLastStep       int64      `json:"-"`
	SessionsValidAfter *time.Time `json:"-"`
}

// ArticleTranslation holds the language-specific content of a single article.
type ArticleTranslation struct {
	ArticleID       int64  `json:"article_id"`
	LangCode        string `json:"lang_code"`
	Slug            string `json:"slug"`
	Title           string `json:"title"`
	Excerpt         string `json:"excerpt"`
	Body            string `json:"body"`
	Tag             string `json:"tag"`
	MetaTitle       string `json:"meta_title"`
	MetaDescription string `json:"meta_description"`
}

// Article is the language-independent article record, plus its translations.
// In admin API responses all translations are included.
// In public API responses the matching translation's fields are merged flat (see PublicArticle).
type Article struct {
	ID             int64      `json:"id"`
	IsFeatured     bool       `json:"is_featured"`
	CoverImagePath string     `json:"cover_image_path"`
	PublishedAt    *time.Time `json:"published_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	// ContentUpdatedAt is set when reader-visible content changes while the
	// article is live; nil when it never has (or since it last went live).
	ContentUpdatedAt *time.Time           `json:"content_updated_at"`
	Translations     []ArticleTranslation `json:"translations"`
}

// PublicArticle is the flattened, single-language representation returned by
// public (unauthenticated) article endpoints. It merges the shared article
// fields with one translation's fields.
type PublicArticle struct {
	ID               int64      `json:"id"`
	IsFeatured       bool       `json:"is_featured"`
	CoverImagePath   string     `json:"cover_image_path"`
	PublishedAt      *time.Time `json:"published_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	ContentUpdatedAt *time.Time `json:"content_updated_at"`
	// Translation fields
	LangCode        string `json:"lang_code"`
	Slug            string `json:"slug"`
	Title           string `json:"title"`
	Excerpt         string `json:"excerpt"`
	Body            string `json:"body"`
	Tag             string `json:"tag"`
	MetaTitle       string `json:"meta_title"`
	MetaDescription string `json:"meta_description"`
	// CoverImage carries the cover's generated variants, resolved from media_files.
	CoverImage CoverImage `json:"cover_image"`
}

// CoverImage describes an article cover and its generated variants. Src always
// equals the article's cover_image_path; the other fields are empty/0 when the
// cover has no matching media row or no variants.
type CoverImage struct {
	Src    string `json:"src"`
	Thumb  string `json:"thumb"`
	OG     string `json:"og"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// ContactSubmission is a single contact form entry.
type ContactSubmission struct {
	ID            int64     `json:"id"`
	FirstName     string    `json:"first_name"`
	LastName      string    `json:"last_name"`
	Company       string    `json:"company"`
	Email         string    `json:"email"`
	Phone         string    `json:"phone"`
	Message       string    `json:"message"`
	PrivacyAgreed bool      `json:"privacy_agreed"`
	IPHash        string    `json:"ip_hash"`
	CreatedAt     time.Time `json:"created_at"`
}

// NewsletterSubscriber is an email that has subscribed to the newsletter.
type NewsletterSubscriber struct {
	ID             int64      `json:"id"`
	Email          string     `json:"email"`
	IPHash         string     `json:"ip_hash"`
	SubscribedAt   time.Time  `json:"subscribed_at"`
	UnsubscribedAt *time.Time `json:"unsubscribed_at"`
}

// MediaFile is an uploaded file record.
type MediaFile struct {
	ID           int64     `json:"id"`
	Filename     string    `json:"filename"`
	OriginalName string    `json:"original_name"`
	MimeType     string    `json:"mime_type"`
	SizeBytes    int64     `json:"size_bytes"`
	UploadedAt   time.Time `json:"uploaded_at"`
	// Dimensions of the stored main file (0 when not a raster image).
	Width  int `json:"width"`
	Height int `json:"height"`
	// Generated variants in the upload dir ('' when none).
	ThumbFilename string `json:"thumb_filename"`
	OGFilename    string `json:"og_filename"`
	// SourceKey identifies an agent upload's source ("url:<url>" or
	// "sha256:<hex>") so a repeat returns this row; '' for admin uploads.
	SourceKey string `json:"-"`
}

// ── Custom Pages ─────────────────────────────────────────────────────────────

// PageTranslation holds per-language content for a custom page.
type PageTranslation struct {
	PageID          int64           `json:"page_id"`
	LangCode        string          `json:"lang_code"`
	Slug            string          `json:"slug"`
	Title           string          `json:"title"`
	Body            string          `json:"body"`
	Sections        json.RawMessage `json:"sections"`
	MetaTitle       string          `json:"meta_title"`
	MetaDescription string          `json:"meta_description"`
}

// Page is the language-independent page record, with all translations attached.
type Page struct {
	ID           int64             `json:"id"`
	IsPublished  bool              `json:"is_published"`
	CreatedAt    time.Time         `json:"created_at"`
	UpdatedAt    time.Time         `json:"updated_at"`
	Translations []PageTranslation `json:"translations"`
}

// PublicPage is the flattened single-language page for public endpoints.
type PublicPage struct {
	ID              int64           `json:"id"`
	IsPublished     bool            `json:"is_published"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
	LangCode        string          `json:"lang_code"`
	Slug            string          `json:"slug"`
	Title           string          `json:"title"`
	Body            string          `json:"body"`
	Sections        json.RawMessage `json:"sections"`
	MetaTitle       string          `json:"meta_title"`
	MetaDescription string          `json:"meta_description"`
}

// ── Site Settings ─────────────────────────────────────────────────────────────

// SiteSetting is a single key/value settings row.
type SiteSetting struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ── PaginatedResult is a generic pagination wrapper.
type PaginatedResult[T any] struct {
	Items []T `json:"items"`
	Total int `json:"total"`
	Page  int `json:"page"`
	Limit int `json:"limit"`
}

// Concrete paginated types (needed for JSON serialisation).
type PaginatedPublicArticles struct {
	Items []PublicArticle `json:"items"`
	Total int             `json:"total"`
	Page  int             `json:"page"`
	Limit int             `json:"limit"`
}

type PaginatedArticles struct {
	Items []Article `json:"items"`
	Total int       `json:"total"`
	Page  int       `json:"page"`
	Limit int       `json:"limit"`
}

type PaginatedMediaFiles struct {
	Items []MediaFile `json:"items"`
	Total int         `json:"total"`
	Page  int         `json:"page"`
	Limit int         `json:"limit"`
}

type PaginatedContacts struct {
	Items []ContactSubmission `json:"items"`
	Total int                 `json:"total"`
	Page  int                 `json:"page"`
	Limit int                 `json:"limit"`
}

type PaginatedSubscribers struct {
	Items []NewsletterSubscriber `json:"items"`
	Total int                    `json:"total"`
	Page  int                    `json:"page"`
	Limit int                    `json:"limit"`
}

type PaginatedPages struct {
	Items []Page `json:"items"`
	Total int    `json:"total"`
	Page  int    `json:"page"`
	Limit int    `json:"limit"`
}
