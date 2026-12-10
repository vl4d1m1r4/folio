package models

import (
	"errors"
	"time"
)

// ErrDuplicateSKU is returned when a variant SKU is already used.
var ErrDuplicateSKU = errors.New("duplicate SKU")

type ProductTranslation struct {
	LangCode        string `json:"lang_code"`
	Slug            string `json:"slug"`
	Title           string `json:"title"`
	Excerpt         string `json:"excerpt"`
	Description     string `json:"description"`
	MetaTitle       string `json:"meta_title"`
	MetaDescription string `json:"meta_description"`
}

type ProductOptionValue struct {
	Key    string            `json:"key"` // client-generated, stable, unique within product
	Sort   int               `json:"sort"`
	Labels map[string]string `json:"labels"` // lang → label
}

type ProductOption struct {
	Key    string               `json:"key"`
	Sort   int                  `json:"sort"`
	Names  map[string]string    `json:"names"` // lang → name
	Values []ProductOptionValue `json:"values"`
}

type ProductVariant struct {
	ID             int64    `json:"id"` // 0 = new
	SKU            string   `json:"sku"`
	PriceMinor     int64    `json:"price_minor"`
	SalePriceMinor *int64   `json:"sale_price_minor"` // nil = not on sale
	VATRateBP      int      `json:"vat_rate_bp"`
	Enabled        bool     `json:"enabled"`
	Sort           int      `json:"sort"`
	ValueKeys      []string `json:"value_keys"` // one key per option; empty for a simple product
}

type Product struct {
	ID           int64                `json:"id"`
	IsFeatured   bool                 `json:"is_featured"`
	PublishedAt  *time.Time           `json:"published_at"`
	CreatedAt    time.Time            `json:"created_at"`
	UpdatedAt    time.Time            `json:"updated_at"`
	Translations []ProductTranslation `json:"translations"`
	Images       []string             `json:"images"` // media filenames, in display order
	CategoryIDs  []int64              `json:"category_ids"`
	Options      []ProductOption      `json:"options"`
	Variants     []ProductVariant     `json:"variants"`
}

type PaginatedProducts struct {
	Items []Product `json:"items"`
	Total int       `json:"total"`
	Page  int       `json:"page"`
	Limit int       `json:"limit"`
}

type ProductCategoryTranslation struct {
	LangCode string `json:"lang_code"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
}

type ProductCategory struct {
	ID           int64                        `json:"id"`
	Sort         int                          `json:"sort"`
	Translations []ProductCategoryTranslation `json:"translations"`
	// ProductCount is the number of products in the category (drafts
	// included); filled by ListProductCategories, ignored on writes.
	ProductCount int `json:"product_count"`
}

type PublicProductCategory struct {
	ID   int64  `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type PublicOptionValue struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type PublicOption struct {
	Key    string              `json:"key"`
	Name   string              `json:"name"`
	Values []PublicOptionValue `json:"values"`
}

type PublicVariant struct {
	ID             int64    `json:"id"`
	SKU            string   `json:"sku"`
	PriceMinor     int64    `json:"price_minor"`
	SalePriceMinor *int64   `json:"sale_price_minor"`
	VATRateBP      int      `json:"vat_rate_bp"`
	ValueKeys      []string `json:"value_keys"`
}

// PublicProduct is the single-language representation returned by public
// product endpoints.
type PublicProduct struct {
	ID          int64      `json:"id"`
	IsFeatured  bool       `json:"is_featured"`
	PublishedAt *time.Time `json:"published_at"`
	UpdatedAt   time.Time  `json:"updated_at"`

	LangCode        string `json:"lang_code"`
	Slug            string `json:"slug"`
	Title           string `json:"title"`
	Excerpt         string `json:"excerpt"`
	Description     string `json:"description"`
	MetaTitle       string `json:"meta_title"`
	MetaDescription string `json:"meta_description"`

	Images     []CoverImage            `json:"images"` // Src = filename; variants resolved from media_files
	Categories []PublicProductCategory `json:"categories"`
	Options    []PublicOption          `json:"options"`
	Variants   []PublicVariant         `json:"variants"` // enabled only, sort order

	PriceMinMinor   int64 `json:"price_min_minor"` // effective price (sale if set) over enabled variants
	PriceMaxMinor   int64 `json:"price_max_minor"`
	RegularMinMinor int64 `json:"regular_min_minor"` // min regular price over enabled variants
	OnSale          bool  `json:"on_sale"`           // any enabled variant has a sale price
}

type PaginatedPublicProducts struct {
	Items []PublicProduct `json:"items"`
	Total int             `json:"total"`
	Page  int             `json:"page"`
	Limit int             `json:"limit"`
}
