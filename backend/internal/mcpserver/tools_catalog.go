package mcpserver

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"folio/internal/actor"
	"folio/internal/models"
	"folio/internal/services"
)

func addCatalogTools(s *mcp.Server, d Deps, scopes actor.ScopeSet) {
	// Products.
	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name:        "list_products",
		Description: "List products newest first, 20 per page, drafts included, each in full (translations, images, options, variants, category_ids, booking). category_id keeps one category's products. Link to a product from a block or a nav item with the reference folio:product/<id>.",
		Annotations: readOnly,
	}, func(ctx context.Context, in listProductsIn) (listProductsOut, error) { return listProducts(ctx, d, in) })

	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name:        "get_product",
		Description: "One product in full, and its version. Its shape is what create_product and update_product take, so edit it and send it back to update_product with base_version set to this version.",
		Annotations: readOnly,
	}, func(ctx context.Context, in productIDIn) (productResult, error) { return getProduct(ctx, d, in) })

	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name: "create_product",
		Description: "Create a product (or, with booking, a bookable service). Each translation needs a slug and title; prices are integer minor units and VAT is basis points. " +
			"A simple product has one variant and no options; with options, add one variant per combination, each picking one value key per option in value_keys. " +
			"Without published_at it is a draft. Upload images first with upload_media and pass their urls. The shop is updated as for admin saves. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in createProductIn) (productResult, error) { return createProduct(ctx, d, in) })

	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name: "update_product",
		Description: "Replace a product with the full product you send (fields you leave out are cleared, so start from get_product). " +
			"base_version is required: the version get_product (or your last write of this product) returned. When the product changed since (e.g. the owner edited it in the admin), the write is refused; get_product again, redo your change on its current state and retry. " +
			"Keep each variant's id to update it; a variant without id is added, and stored variants you leave out are deleted. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in updateProductIn) (productResult, error) { return updateProduct(ctx, d, in) })

	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name:        "delete_product",
		Description: "Delete a product and remove it from the shop. Pass change_set_id from begin_change; undo_change brings it back.",
	}, func(ctx context.Context, in deleteProductIn) (deletedOut, error) { return deleteProduct(ctx, d, in) })

	// Categories.
	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name:        "list_categories",
		Description: "List the product categories in display order, with their translations and product counts.",
		Annotations: readOnly,
	}, func(ctx context.Context, in struct{}) (categoriesOut, error) { return listCategories(ctx, d) })

	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name:        "create_category",
		Description: "Create a product category; each translation needs a slug and name. It goes last unless sort is given. Link products to it through their category_ids. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in createCategoryIn) (categoryResult, error) {
		return createCategory(ctx, d, in)
	})

	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name:        "update_category",
		Description: "Replace a category's translations (send every language); sort is kept unless given. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in updateCategoryIn) (categoryResult, error) {
		return updateCategory(ctx, d, in)
	})

	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name:        "reorder_categories",
		Description: "Set the category display order: ids must list every category exactly once (list_categories). Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in reorderCategoriesIn) (categoriesWriteOut, error) {
		return reorderCategories(ctx, d, in)
	})

	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name:        "delete_category",
		Description: "Delete a category; its products stay, without the link. Pass change_set_id from begin_change; undo_change brings it back.",
	}, func(ctx context.Context, in deleteCategoryIn) (deletedOut, error) { return deleteCategory(ctx, d, in) })

	// Staff.
	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name:        "list_staff",
		Description: "List the staff profiles: the public face (name, bio, photo) of each booking calendar, which bookable products show in their person step.",
		Annotations: readOnly,
	}, func(ctx context.Context, in struct{}) (staffListOut, error) { return listStaff(ctx, d) })

	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name: "create_staff",
		Description: "Create a staff profile for a booking calendar (create_calendar first; one profile per calendar). A name in the default language is required. " +
			"Upload the photo first with upload_media and pass its url as image. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in createStaffIn) (staffResult, error) { return createStaff(ctx, d, in) })

	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name:        "update_staff",
		Description: "Replace a staff profile with the fields you send (fields you leave out are cleared, so start from list_staff). Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in updateStaffIn) (staffResult, error) { return updateStaff(ctx, d, in) })

	addTool(s, scopes, actor.Catalog, &mcp.Tool{
		Name:        "delete_staff",
		Description: "Delete a staff profile; refused while a bookable product with a person step offers its calendar. Pass change_set_id from begin_change; undo_change brings it back.",
	}, func(ctx context.Context, in deleteStaffIn) (deletedOut, error) { return deleteStaff(ctx, d, in) })
}

// ── Uploads ───────────────────────────────────────────────────────────────────

// uploadFilename turns an upload reference from upload_media or list_media
// (its url "/uploads/<name>", an absolute url to it, its bare file name, or
// its numeric id) into the stored file name products and staff keep.
func uploadFilename(ctx context.Context, d Deps, ref, path string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil
	}
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		m, err := d.Repo.GetMediaFile(ctx, id)
		if err != nil {
			return "", fmt.Errorf("load media %d: %w", id, err)
		}
		if m == nil {
			e := services.NotFound(fmt.Sprintf("no upload has id %d; list_media shows the uploads", id))
			e.Path = path
			return "", e
		}
		return m.Filename, nil
	}
	name := ref
	if strings.Contains(name, "://") {
		if u, err := url.Parse(name); err == nil {
			name = u.Path
		}
	}
	if i := strings.Index(name, "/uploads/"); i >= 0 {
		name = name[i+len("/uploads/"):]
	}
	if name == "" || strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
		e := services.Invalid(fmt.Sprintf("%q is not an upload: upload the image with upload_media and pass the url it returns", ref))
		e.Path = path
		return "", e
	}
	return name, nil
}

// ── Products ──────────────────────────────────────────────────────────────────

type productTranslationIn struct {
	LangCode        string `json:"lang_code" jsonschema:"Language code, e.g. en"`
	Slug            string `json:"slug" jsonschema:"URL slug, unique among products in this language"`
	Title           string `json:"title"`
	Excerpt         string `json:"excerpt,omitempty" jsonschema:"Short plain-text summary for listings"`
	Description     string `json:"description,omitempty" jsonschema:"The full description as HTML"`
	MetaTitle       string `json:"meta_title,omitempty"`
	MetaDescription string `json:"meta_description,omitempty"`
}

type optionValueIn struct {
	Key    string            `json:"key" jsonschema:"Stable key, unique across the whole product, e.g. size-m; variants pick it in value_keys"`
	Sort   int               `json:"sort,omitempty"`
	Labels map[string]string `json:"labels" jsonschema:"Language code → label, e.g. {\"en\": \"Medium\"}"`
}

type optionIn struct {
	Key    string            `json:"key" jsonschema:"Stable key, e.g. size"`
	Sort   int               `json:"sort,omitempty"`
	Names  map[string]string `json:"names" jsonschema:"Language code → option name, e.g. {\"en\": \"Size\"}"`
	Values []optionValueIn   `json:"values" jsonschema:"At least one value"`
}

type variantIn struct {
	ID             int64    `json:"id,omitempty" jsonschema:"The stored variant's id (from get_product) to update it; omit to add a variant"`
	SKU            string   `json:"sku" jsonschema:"Stock keeping unit, unique across all products"`
	PriceMinor     int64    `json:"price_minor" jsonschema:"Price in integer minor units of the shop currency: 1999 is 19.99"`
	SalePriceMinor *int64   `json:"sale_price_minor,omitempty" jsonschema:"Sale price in minor units, lower than price_minor; null or omitted means not on sale"`
	VATRateBP      int      `json:"vat_rate_bp,omitempty" jsonschema:"VAT rate in basis points, 0 to 10000: 1800 is 18%"`
	Enabled        bool     `json:"enabled" jsonschema:"Whether buyers can order this variant; a published product needs at least one"`
	Sort           int      `json:"sort,omitempty"`
	ValueKeys      []string `json:"value_keys,omitempty" jsonschema:"Exactly one value key of every option, e.g. [\"size-m\", \"color-red\"]; omit for a product without options"`
}

type calendarLinkIn struct {
	CalendarID int64 `json:"calendar_id" jsonschema:"A booking calendar id (list_calendars)"`
	FeeMinor   int64 `json:"fee_minor,omitempty" jsonschema:"Fee in minor units added to the price when the buyer books this calendar"`
}

type bookingIn struct {
	DurationMin    int              `json:"duration_min" jsonschema:"Appointment length in minutes, 1 to 1440"`
	IntervalMin    int              `json:"interval_min" jsonschema:"Minutes between possible start times, 5 to 1440"`
	BufferAfterMin int              `json:"buffer_after_min,omitempty" jsonschema:"Minutes kept free after each appointment, 0 to 240"`
	ChoosePerson   bool             `json:"choose_person,omitempty" jsonschema:"Let the buyer pick the person (always on with two or more calendars); every calendar then needs a staff profile"`
	Calendars      []calendarLinkIn `json:"calendars" jsonschema:"The calendars that offer the service, in display order; at least one"`
}

// productIn is a product as create_product and update_product take it: the
// shape get_product returns. id, created_at and updated_at are accepted (so
// a get_product result can be sent back) and ignored.
type productIn struct {
	ID           int64                  `json:"id,omitempty" jsonschema:"Ignored"`
	CreatedAt    *string                `json:"created_at,omitempty" jsonschema:"Ignored"`
	UpdatedAt    *string                `json:"updated_at,omitempty" jsonschema:"Ignored; update_product checks for concurrent edits with base_version"`
	IsFeatured   bool                   `json:"is_featured,omitempty"`
	PublishedAt  *string                `json:"published_at,omitempty" jsonschema:"Publish date (RFC 3339, or now); null or omitted for a draft"`
	Translations []productTranslationIn `json:"translations" jsonschema:"One entry per language"`
	Images       []string               `json:"images,omitempty" jsonschema:"Upload urls from upload_media (or their ids or file names), in display order; the first is the main image"`
	CategoryIDs  []int64                `json:"category_ids,omitempty" jsonschema:"Category ids (list_categories)"`
	Options      []optionIn             `json:"options,omitempty" jsonschema:"Choices such as size or colour; omit for a simple product"`
	Variants     []variantIn            `json:"variants" jsonschema:"At least one; one per combination of option values"`
	Booking      *bookingIn             `json:"booking,omitempty" jsonschema:"Makes the product a bookable appointment service (exactly one variant, no options); null or omitted for an ordinary product"`
}

// toProduct converts in to a product, resolving its image references.
func (in productIn) toProduct(ctx context.Context, d Deps) (models.Product, error) {
	p := models.Product{IsFeatured: in.IsFeatured, CategoryIDs: in.CategoryIDs}
	if in.PublishedAt != nil && strings.TrimSpace(*in.PublishedAt) != "" {
		t, err := parsePublishedAt(*in.PublishedAt)
		if err != nil {
			return p, err
		}
		p.PublishedAt = t
	}
	for _, t := range in.Translations {
		p.Translations = append(p.Translations, models.ProductTranslation{
			LangCode: strings.TrimSpace(t.LangCode), Slug: strings.TrimSpace(t.Slug), Title: strings.TrimSpace(t.Title),
			Excerpt: t.Excerpt, Description: t.Description, MetaTitle: t.MetaTitle, MetaDescription: t.MetaDescription,
		})
	}
	for i, ref := range in.Images {
		name, err := uploadFilename(ctx, d, ref, fmt.Sprintf("product.images[%d]", i))
		if err != nil {
			return p, err
		}
		if name != "" {
			p.Images = append(p.Images, name)
		}
	}
	for _, o := range in.Options {
		opt := models.ProductOption{Key: strings.TrimSpace(o.Key), Sort: o.Sort, Names: o.Names}
		for _, v := range o.Values {
			opt.Values = append(opt.Values, models.ProductOptionValue{Key: strings.TrimSpace(v.Key), Sort: v.Sort, Labels: v.Labels})
		}
		p.Options = append(p.Options, opt)
	}
	for _, v := range in.Variants {
		p.Variants = append(p.Variants, models.ProductVariant{
			ID: v.ID, SKU: strings.TrimSpace(v.SKU), PriceMinor: v.PriceMinor, SalePriceMinor: v.SalePriceMinor,
			VATRateBP: v.VATRateBP, Enabled: v.Enabled, Sort: v.Sort, ValueKeys: v.ValueKeys,
		})
	}
	if b := in.Booking; b != nil {
		pb := &models.ProductBooking{DurationMin: b.DurationMin, IntervalMin: b.IntervalMin,
			BufferAfterMin: b.BufferAfterMin, ChoosePerson: b.ChoosePerson, Calendars: []models.ProductCalendar{}}
		for _, c := range b.Calendars {
			pb.Calendars = append(pb.Calendars, models.ProductCalendar{CalendarID: c.CalendarID, FeeMinor: c.FeeMinor})
		}
		p.Booking = pb
	}
	return p, nil
}

type listProductsIn struct {
	CategoryID int64 `json:"category_id,omitempty" jsonschema:"Only this category's products"`
	Page       int   `json:"page,omitempty" jsonschema:"Page number, from 1 (default 1)"`
}

type listProductsOut struct {
	Products []models.Product `json:"products"`
	Total    int              `json:"total"`
	Page     int              `json:"page"`
}

const productsPerPage = 20

func listProducts(ctx context.Context, d Deps, in listProductsIn) (listProductsOut, error) {
	limit, offset, page := pageWindow(in.Page, productsPerPage)
	items, total, err := d.Core.ListProducts(ctx, limit, offset, in.CategoryID)
	if err != nil {
		return listProductsOut{}, err
	}
	return listProductsOut{Products: items, Total: total, Page: page}, nil
}

type productIDIn struct {
	ProductID int64 `json:"product_id" jsonschema:"The product id (list_products)"`
}

type productResult struct {
	WriteMeta
	Product *models.Product `json:"product"`
	Version string          `json:"version" jsonschema:"The product's version: pass it as update_product's base_version"`
}

func productOut(meta WriteMeta, p *models.Product) productResult {
	return productResult{WriteMeta: meta, Product: p, Version: services.ProductVersion(p)}
}

func getProduct(ctx context.Context, d Deps, in productIDIn) (productResult, error) {
	p, err := d.Core.GetProduct(ctx, in.ProductID)
	if err != nil {
		return productResult{}, err
	}
	return productOut(WriteMeta{}, p), nil
}

type createProductIn struct {
	ChangeArg
	Product productIn `json:"product"`
}

func createProduct(ctx context.Context, d Deps, in createProductIn) (productResult, error) {
	p, err := in.Product.toProduct(ctx, d)
	if err != nil {
		return productResult{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "create_product")
	if err != nil {
		return productResult{}, err
	}
	defer done()
	created, res, err := d.Core.CreateProduct(ctx, p)
	if err != nil {
		return productResult{}, err
	}
	return productOut(writeMeta(res), created), nil
}

type updateProductIn struct {
	ChangeArg
	ProductID   int64     `json:"product_id"`
	BaseVersion string    `json:"base_version" jsonschema:"Required: the version get_product (or your last write of this product) returned; the write is refused when the product changed since"`
	Product     productIn `json:"product" jsonschema:"The whole product, as get_product returns it, with your changes"`
}

func updateProduct(ctx context.Context, d Deps, in updateProductIn) (productResult, error) {
	base, err := requireBaseVersion(in.BaseVersion, "get_product")
	if err != nil {
		return productResult{}, err
	}
	if _, err := d.Core.GetProduct(ctx, in.ProductID); err != nil {
		return productResult{}, err
	}
	p, err := in.Product.toProduct(ctx, d)
	if err != nil {
		return productResult{}, err
	}
	p.ID = in.ProductID
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "update_product")
	if err != nil {
		return productResult{}, err
	}
	defer done()
	updated, res, err := d.Core.UpdateProductFrom(ctx, p, base)
	if err != nil {
		return productResult{}, err
	}
	return productOut(writeMeta(res), updated), nil
}

type deleteProductIn struct {
	ChangeArg
	ProductID int64 `json:"product_id"`
}

func deleteProduct(ctx context.Context, d Deps, in deleteProductIn) (deletedOut, error) {
	if _, err := d.Core.GetProduct(ctx, in.ProductID); err != nil {
		return deletedOut{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "delete_product")
	if err != nil {
		return deletedOut{}, err
	}
	defer done()
	res, err := d.Core.DeleteProduct(ctx, in.ProductID)
	if err != nil {
		return deletedOut{}, err
	}
	return deletedOut{WriteMeta: writeMeta(res), Deleted: in.ProductID}, nil
}

// ── Categories ────────────────────────────────────────────────────────────────

type categoryTranslationIn struct {
	LangCode string `json:"lang_code" jsonschema:"Language code, e.g. en"`
	Slug     string `json:"slug" jsonschema:"URL slug, unique among categories in this language"`
	Name     string `json:"name"`
}

func toCategoryTranslations(in []categoryTranslationIn) []models.ProductCategoryTranslation {
	out := make([]models.ProductCategoryTranslation, 0, len(in))
	for _, t := range in {
		out = append(out, models.ProductCategoryTranslation{LangCode: strings.TrimSpace(t.LangCode),
			Slug: strings.TrimSpace(t.Slug), Name: strings.TrimSpace(t.Name)})
	}
	return out
}

type categoriesOut struct {
	Categories []models.ProductCategory `json:"categories"`
}

func listCategories(ctx context.Context, d Deps) (categoriesOut, error) {
	cats, err := d.Core.ListCategories(ctx)
	if err != nil {
		return categoriesOut{}, err
	}
	return categoriesOut{Categories: cats}, nil
}

// findCategory returns the stored category id, or a not-found error.
func findCategory(ctx context.Context, d Deps, id int64) (*models.ProductCategory, error) {
	cats, err := d.Core.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	for i := range cats {
		if cats[i].ID == id {
			return &cats[i], nil
		}
	}
	return nil, services.NotFound(fmt.Sprintf("category %d not found; list_categories shows them", id))
}

type categoryResult struct {
	WriteMeta
	Category *models.ProductCategory `json:"category"`
}

type createCategoryIn struct {
	ChangeArg
	Translations []categoryTranslationIn `json:"translations" jsonschema:"One entry per language"`
	Sort         int                     `json:"sort,omitempty" jsonschema:"Display position; omit to add it last"`
}

func createCategory(ctx context.Context, d Deps, in createCategoryIn) (categoryResult, error) {
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "create_category")
	if err != nil {
		return categoryResult{}, err
	}
	defer done()
	cat, res, err := d.Core.CreateCategory(ctx, models.ProductCategory{Sort: in.Sort, Translations: toCategoryTranslations(in.Translations)})
	if err != nil {
		return categoryResult{}, err
	}
	return categoryResult{WriteMeta: writeMeta(res), Category: cat}, nil
}

type updateCategoryIn struct {
	ChangeArg
	CategoryID   int64                   `json:"category_id"`
	Translations []categoryTranslationIn `json:"translations" jsonschema:"Every language; this replaces the stored translations"`
	Sort         *int                    `json:"sort,omitempty" jsonschema:"Display position; omit to keep it"`
}

func updateCategory(ctx context.Context, d Deps, in updateCategoryIn) (categoryResult, error) {
	current, err := findCategory(ctx, d, in.CategoryID)
	if err != nil {
		return categoryResult{}, err
	}
	cat := models.ProductCategory{ID: in.CategoryID, Sort: current.Sort, Translations: toCategoryTranslations(in.Translations)}
	if in.Sort != nil {
		cat.Sort = *in.Sort
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "update_category")
	if err != nil {
		return categoryResult{}, err
	}
	defer done()
	updated, res, err := d.Core.UpdateCategory(ctx, cat)
	if err != nil {
		return categoryResult{}, err
	}
	updated.ProductCount = current.ProductCount
	return categoryResult{WriteMeta: writeMeta(res), Category: updated}, nil
}

type reorderCategoriesIn struct {
	ChangeArg
	IDs []int64 `json:"ids" jsonschema:"Every category id, in the new display order"`
}

type categoriesWriteOut struct {
	WriteMeta
	Categories []models.ProductCategory `json:"categories"`
}

func reorderCategories(ctx context.Context, d Deps, in reorderCategoriesIn) (categoriesWriteOut, error) {
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "reorder_categories")
	if err != nil {
		return categoriesWriteOut{}, err
	}
	defer done()
	res, err := d.Core.ReorderCategories(ctx, in.IDs)
	if err != nil {
		return categoriesWriteOut{}, err
	}
	cats, err := d.Core.ListCategories(ctx)
	if err != nil {
		return categoriesWriteOut{}, err
	}
	return categoriesWriteOut{WriteMeta: writeMeta(res), Categories: cats}, nil
}

type deleteCategoryIn struct {
	ChangeArg
	CategoryID int64 `json:"category_id"`
}

func deleteCategory(ctx context.Context, d Deps, in deleteCategoryIn) (deletedOut, error) {
	if _, err := findCategory(ctx, d, in.CategoryID); err != nil {
		return deletedOut{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "delete_category")
	if err != nil {
		return deletedOut{}, err
	}
	defer done()
	res, err := d.Core.DeleteCategory(ctx, in.CategoryID)
	if err != nil {
		return deletedOut{}, err
	}
	return deletedOut{WriteMeta: writeMeta(res), Deleted: in.CategoryID}, nil
}

// ── Staff ─────────────────────────────────────────────────────────────────────

type staffTranslationIn struct {
	LangCode    string `json:"lang_code" jsonschema:"Language code, e.g. en"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty" jsonschema:"A short public bio"`
}

// StaffFields are the staff profile fields create_staff and update_staff take.
type StaffFields struct {
	CalendarID   int64                `json:"calendar_id" jsonschema:"The booking calendar this person works from (list_calendars or create_calendar); one profile per calendar"`
	Active       bool                 `json:"active" jsonschema:"Whether buyers can book this person"`
	Image        string               `json:"image,omitempty" jsonschema:"A photo: an upload url from upload_media (or its id or file name); omit for none"`
	Sort         int                  `json:"sort,omitempty" jsonschema:"Display position"`
	Translations []staffTranslationIn `json:"translations" jsonschema:"One entry per language; the default language needs a name"`
}

func (f StaffFields) toStaff(ctx context.Context, d Deps) (models.Staff, error) {
	img, err := uploadFilename(ctx, d, f.Image, "image")
	if err != nil {
		return models.Staff{}, err
	}
	s := models.Staff{CalendarID: f.CalendarID, Active: f.Active, Image: img, Sort: f.Sort, Translations: []models.StaffTranslation{}}
	for _, t := range f.Translations {
		s.Translations = append(s.Translations, models.StaffTranslation{LangCode: strings.TrimSpace(t.LangCode),
			Name: t.Name, Description: t.Description})
	}
	return s, nil
}

type staffListOut struct {
	Staff []models.Staff `json:"staff"`
}

func listStaff(ctx context.Context, d Deps) (staffListOut, error) {
	items, err := d.Core.ListStaff(ctx)
	if err != nil {
		return staffListOut{}, err
	}
	if items == nil {
		items = []models.Staff{}
	}
	return staffListOut{Staff: items}, nil
}

type staffResult struct {
	WriteMeta
	Staff *models.Staff `json:"staff"`
}

type createStaffIn struct {
	ChangeArg
	StaffFields
}

func createStaff(ctx context.Context, d Deps, in createStaffIn) (staffResult, error) {
	st, err := in.toStaff(ctx, d)
	if err != nil {
		return staffResult{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "create_staff")
	if err != nil {
		return staffResult{}, err
	}
	defer done()
	created, res, err := d.Core.CreateStaff(ctx, st)
	if err != nil {
		return staffResult{}, err
	}
	return staffResult{WriteMeta: writeMeta(res), Staff: created}, nil
}

type updateStaffIn struct {
	ChangeArg
	StaffID int64 `json:"staff_id" jsonschema:"The staff profile id (list_staff)"`
	StaffFields
}

func updateStaff(ctx context.Context, d Deps, in updateStaffIn) (staffResult, error) {
	st, err := in.toStaff(ctx, d)
	if err != nil {
		return staffResult{}, err
	}
	st.ID = in.StaffID
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "update_staff")
	if err != nil {
		return staffResult{}, err
	}
	defer done()
	updated, res, err := d.Core.UpdateStaff(ctx, st)
	if err != nil {
		return staffResult{}, err
	}
	return staffResult{WriteMeta: writeMeta(res), Staff: updated}, nil
}

type deleteStaffIn struct {
	ChangeArg
	StaffID int64 `json:"staff_id"`
}

func deleteStaff(ctx context.Context, d Deps, in deleteStaffIn) (deletedOut, error) {
	if _, err := d.Core.GetStaff(ctx, in.StaffID); err != nil {
		return deletedOut{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "delete_staff")
	if err != nil {
		return deletedOut{}, err
	}
	defer done()
	res, err := d.Core.DeleteStaff(ctx, in.StaffID)
	if err != nil {
		return deletedOut{}, err
	}
	return deletedOut{WriteMeta: writeMeta(res), Deleted: in.StaffID}, nil
}
