package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"folio/internal/actor"
	"folio/internal/models"
	"folio/internal/services"
)

func addContentTools(s *mcp.Server, d Deps, scopes actor.ScopeSet) {
	// Pages.
	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name:        "list_pages",
		Description: "List the custom pages: id, published flag, and per language the slug, title, meta fields and block count. A page's blocks are one tree per language: read them with get_tree({page_id, lang}). Link to a page from a block or a nav item with the reference folio:page/<id>.",
		Annotations: readOnly,
	}, func(ctx context.Context, in listIn) (listPagesOut, error) { return listPages(ctx, d, in) })

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name:        "get_page",
		Description: "One page's metadata: published flag and per language the slug, title, meta fields and block count. Read its blocks with get_tree({page_id, lang}).",
		Annotations: readOnly,
	}, func(ctx context.Context, in pageIDIn) (pageResult, error) { return getPage(ctx, d, in) })

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name: "create_page",
		Description: "Create a custom page with an empty block tree in each given language (the default language needs a slug and title). Then build its tree with insert_block or replace_tree on {page_id, lang}, and copy_page_tree for the other languages. " +
			"Slugs of built-in routes (articles, contact, products, search, …) are refused. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in createPageIn) (pageResult, error) { return createPage(ctx, d, in) })

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name: "update_page_meta",
		Description: "Change a page's published flag and, per language, its slug, title, meta title or meta description. Fields you leave out keep their value; block trees are not touched. " +
			"A language the page lacks is added (give slug and title), which is how you prepare a translation before copy_page_tree. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in updatePageMetaIn) (pageResult, error) { return updatePageMeta(ctx, d, in) })

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name:        "delete_page",
		Description: "Delete a page in every language. Pass change_set_id from begin_change; undo_change brings it back.",
	}, func(ctx context.Context, in deletePageIn) (deletedOut, error) { return deletePage(ctx, d, in) })

	// Articles.
	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name:        "list_articles",
		Description: "List articles newest first, 20 per page: id, publish date, featured flag, cover and per language the slug, title, excerpt and tag (no body; use get_article). Link to an article from a block or a nav item with the reference folio:article/<id>.",
		Annotations: readOnly,
	}, func(ctx context.Context, in listIn) (listArticlesOut, error) { return listArticles(ctx, d, in) })

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name:        "get_article",
		Description: "One article with every translation, including its HTML body, and its version (update_article's base_version).",
		Annotations: readOnly,
	}, func(ctx context.Context, in articleIDIn) (articleResult, error) { return getArticle(ctx, d, in) })

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name: "create_article",
		Description: "Create an article. Each translation needs a slug and title; body is HTML. Without published_at it is a draft. " +
			"Upload the cover first with upload_media and pass its url as cover_image_path. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in createArticleIn) (articleResult, error) { return createArticle(ctx, d, in) })

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name: "update_article",
		Description: "Change an article: fields you leave out keep their value, and each translation is merged over the stored one (a new language needs slug and title). " +
			"base_version is required: the version get_article (or your last write of this article) returned. When the article changed since (e.g. the owner edited it in the admin), the write is refused; get_article again, redo your change on its current text and retry. " +
			"Publish or unpublish with set_article_published. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in updateArticleIn) (articleResult, error) { return updateArticle(ctx, d, in) })

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name:        "set_article_published",
		Description: `Publish an article at published_at (RFC 3339, or "now"), or make it a draft with published_at null. Pass change_set_id from begin_change.`,
	}, func(ctx context.Context, in setPublishedIn) (articleResult, error) {
		return setArticlePublished(ctx, d, in)
	})

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name:        "delete_article",
		Description: "Delete an article in every language. Pass change_set_id from begin_change; undo_change brings it back.",
	}, func(ctx context.Context, in deleteArticleIn) (deletedOut, error) { return deleteArticle(ctx, d, in) })

	// Media.
	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name: "upload_media",
		Description: "Upload an image (JPEG, PNG, WebP, GIF or SVG) or a PDF from a public url or from base64 data: give exactly one. " +
			"The type is judged by the content, never the name; anything else (HTML, ZIP, fonts, video) is refused. " +
			"Repeating the same url or the same bytes returns the first upload (existed: true), so re-running a build creates no duplicates. " +
			"Use the returned url in block configs (image src, background image) and article covers; link a PDF's url from a Button or a Text link for a download. " +
			"For a file on the local disk use request_upload instead (base64 only suits tiny images). Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in uploadMediaIn) (uploadMediaOut, error) { return uploadMedia(ctx, d, in) })

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name:        "list_media",
		Description: "List uploads newest first, 50 per page; query keeps those whose original or stored file name contains it. Check here before uploading an image the site may already have. Link a file (a PDF) by its url (/uploads/<filename>).",
		Annotations: readOnly,
	}, func(ctx context.Context, in listMediaIn) (listMediaOut, error) { return listMedia(ctx, d, in) })
}

// ── Shared ────────────────────────────────────────────────────────────────────

type listIn struct {
	Page int `json:"page,omitempty" jsonschema:"Page number, from 1 (default 1)"`
}

func pageWindow(page, size int) (limit, offset, p int) {
	if page < 1 {
		page = 1
	}
	return size, (page - 1) * size, page
}

type deletedOut struct {
	WriteMeta
	Deleted int64 `json:"deleted"`
}

// checkLangs refuses languages the site does not have.
func checkLangs(ctx context.Context, d Deps, langs []string) error {
	known := d.Core.Languages(ctx)
	for _, l := range langs {
		if !slices.Contains(known, l) {
			return services.Invalid(fmt.Sprintf("unknown language %q (site languages: %s)", l, strings.Join(known, ", ")))
		}
	}
	return nil
}

// ── Pages ─────────────────────────────────────────────────────────────────────

type pageTranslationOut struct {
	Lang            string `json:"lang"`
	Slug            string `json:"slug"`
	Title           string `json:"title"`
	MetaTitle       string `json:"meta_title,omitempty"`
	MetaDescription string `json:"meta_description,omitempty"`
	Blocks          int    `json:"blocks"`
}

type pageOut struct {
	ID           int64                `json:"id"`
	IsPublished  bool                 `json:"is_published"`
	UpdatedAt    time.Time            `json:"updated_at"`
	Translations []pageTranslationOut `json:"translations"`
}

func toPageOut(p *models.Page) pageOut {
	out := pageOut{ID: p.ID, IsPublished: p.IsPublished, UpdatedAt: p.UpdatedAt, Translations: []pageTranslationOut{}}
	for _, t := range p.Translations {
		var tree []json.RawMessage
		_ = json.Unmarshal(t.Sections, &tree)
		out.Translations = append(out.Translations, pageTranslationOut{Lang: t.LangCode, Slug: t.Slug, Title: t.Title,
			MetaTitle: t.MetaTitle, MetaDescription: t.MetaDescription, Blocks: len(tree)})
	}
	return out
}

type listPagesOut struct {
	Pages []pageOut `json:"pages"`
	Total int       `json:"total"`
	Page  int       `json:"page"`
}

const pagesPerPage = 50

func listPages(ctx context.Context, d Deps, in listIn) (listPagesOut, error) {
	limit, offset, page := pageWindow(in.Page, pagesPerPage)
	pages, total, err := d.Core.ListPages(ctx, limit, offset)
	if err != nil {
		return listPagesOut{}, fmt.Errorf("list pages: %w", err)
	}
	out := listPagesOut{Pages: []pageOut{}, Total: total, Page: page}
	for i := range pages {
		out.Pages = append(out.Pages, toPageOut(&pages[i]))
	}
	return out, nil
}

type pageIDIn struct {
	PageID int64 `json:"page_id" jsonschema:"The page id (list_pages)"`
}

type pageResult struct {
	WriteMeta
	Page pageOut `json:"page"`
}

func getPage(ctx context.Context, d Deps, in pageIDIn) (pageResult, error) {
	p, err := d.Core.GetPage(ctx, in.PageID)
	if err != nil {
		return pageResult{}, err
	}
	return pageResult{Page: toPageOut(p)}, nil
}

type newPageTranslation struct {
	Lang            string `json:"lang" jsonschema:"Language code, e.g. en"`
	Slug            string `json:"slug" jsonschema:"URL slug, e.g. about"`
	Title           string `json:"title"`
	MetaTitle       string `json:"meta_title,omitempty"`
	MetaDescription string `json:"meta_description,omitempty"`
}

type createPageIn struct {
	ChangeArg
	Translations []newPageTranslation `json:"translations" jsonschema:"One entry per language; the default language is required"`
	IsPublished  bool                 `json:"is_published,omitempty" jsonschema:"Publish at once (default false: a draft)"`
}

func createPage(ctx context.Context, d Deps, in createPageIn) (pageResult, error) {
	p := models.Page{IsPublished: in.IsPublished}
	var langs []string
	for _, t := range in.Translations {
		t.Lang, t.Slug, t.Title = strings.TrimSpace(t.Lang), strings.TrimSpace(t.Slug), strings.TrimSpace(t.Title)
		if t.Slug == "" || t.Title == "" {
			return pageResult{}, services.Invalid(fmt.Sprintf("translation %q requires slug and title", t.Lang))
		}
		langs = append(langs, t.Lang)
		p.Translations = append(p.Translations, models.PageTranslation{LangCode: t.Lang, Slug: t.Slug, Title: t.Title,
			MetaTitle: t.MetaTitle, MetaDescription: t.MetaDescription, Sections: json.RawMessage(`[]`)})
	}
	if err := checkLangs(ctx, d, langs); err != nil {
		return pageResult{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "create_page")
	if err != nil {
		return pageResult{}, err
	}
	defer done()
	created, res, err := d.Core.CreatePage(ctx, p)
	if err != nil {
		return pageResult{}, err
	}
	// Read it back for the timestamps.
	if stored, err := d.Core.GetPage(ctx, created.ID); err == nil {
		created = stored
	}
	return pageResult{WriteMeta: writeMeta(res), Page: toPageOut(created)}, nil
}

type pageMetaIn struct {
	Lang            string  `json:"lang" jsonschema:"Language code"`
	Slug            *string `json:"slug,omitempty"`
	Title           *string `json:"title,omitempty"`
	MetaTitle       *string `json:"meta_title,omitempty"`
	MetaDescription *string `json:"meta_description,omitempty"`
}

type updatePageMetaIn struct {
	ChangeArg
	PageID       int64        `json:"page_id"`
	IsPublished  *bool        `json:"is_published,omitempty" jsonschema:"Publish (true) or unpublish (false); omit to keep"`
	Translations []pageMetaIn `json:"translations,omitempty" jsonschema:"Per language, the fields to change"`
}

func updatePageMeta(ctx context.Context, d Deps, in updatePageMetaIn) (pageResult, error) {
	metas := make([]services.PageMeta, 0, len(in.Translations))
	for _, t := range in.Translations {
		metas = append(metas, services.PageMeta{Lang: strings.TrimSpace(t.Lang), Slug: t.Slug, Title: t.Title,
			MetaTitle: t.MetaTitle, MetaDescription: t.MetaDescription})
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "update_page_meta")
	if err != nil {
		return pageResult{}, err
	}
	defer done()
	p, res, err := d.Core.UpdatePageMeta(ctx, in.PageID, in.IsPublished, metas)
	if err != nil {
		return pageResult{}, err
	}
	return pageResult{WriteMeta: writeMeta(res), Page: toPageOut(p)}, nil
}

type deletePageIn struct {
	ChangeArg
	PageID int64 `json:"page_id"`
}

func deletePage(ctx context.Context, d Deps, in deletePageIn) (deletedOut, error) {
	if _, err := d.Core.GetPage(ctx, in.PageID); err != nil {
		return deletedOut{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "delete_page")
	if err != nil {
		return deletedOut{}, err
	}
	defer done()
	res, err := d.Core.DeletePage(ctx, in.PageID)
	if err != nil {
		return deletedOut{}, err
	}
	return deletedOut{WriteMeta: writeMeta(res), Deleted: in.PageID}, nil
}

// ── Articles ──────────────────────────────────────────────────────────────────

type articleTranslationOut struct {
	Lang            string `json:"lang"`
	Slug            string `json:"slug"`
	Title           string `json:"title"`
	Excerpt         string `json:"excerpt,omitempty"`
	Body            string `json:"body,omitempty"`
	Tag             string `json:"tag,omitempty"`
	MetaTitle       string `json:"meta_title,omitempty"`
	MetaDescription string `json:"meta_description,omitempty"`
}

type articleOut struct {
	ID             int64                   `json:"id"`
	IsFeatured     bool                    `json:"is_featured"`
	CoverImagePath string                  `json:"cover_image_path,omitempty"`
	PublishedAt    *time.Time              `json:"published_at"`
	UpdatedAt      time.Time               `json:"updated_at"`
	Translations   []articleTranslationOut `json:"translations"`
}

func toArticleOut(a *models.Article, withBody bool) articleOut {
	out := articleOut{ID: a.ID, IsFeatured: a.IsFeatured, CoverImagePath: a.CoverImagePath, PublishedAt: a.PublishedAt,
		UpdatedAt: a.UpdatedAt, Translations: []articleTranslationOut{}}
	for _, t := range a.Translations {
		tr := articleTranslationOut{Lang: t.LangCode, Slug: t.Slug, Title: t.Title, Excerpt: t.Excerpt, Tag: t.Tag,
			MetaTitle: t.MetaTitle, MetaDescription: t.MetaDescription}
		if withBody {
			tr.Body = t.Body
		}
		out.Translations = append(out.Translations, tr)
	}
	return out
}

type listArticlesOut struct {
	Articles []articleOut `json:"articles"`
	Total    int          `json:"total"`
	Page     int          `json:"page"`
}

const articlesPerPage = 20

func listArticles(ctx context.Context, d Deps, in listIn) (listArticlesOut, error) {
	limit, offset, page := pageWindow(in.Page, articlesPerPage)
	list, total, err := d.Core.ListArticles(ctx, limit, offset)
	if err != nil {
		return listArticlesOut{}, fmt.Errorf("list articles: %w", err)
	}
	out := listArticlesOut{Articles: []articleOut{}, Total: total, Page: page}
	for i := range list {
		out.Articles = append(out.Articles, toArticleOut(&list[i], false))
	}
	return out, nil
}

type articleIDIn struct {
	ArticleID int64 `json:"article_id" jsonschema:"The article id (list_articles)"`
}

type articleResult struct {
	WriteMeta
	Article articleOut `json:"article"`
	Version string     `json:"version" jsonschema:"The article's version: pass it as update_article's base_version"`
}

func articleResultOf(meta WriteMeta, a *models.Article) articleResult {
	return articleResult{WriteMeta: meta, Article: toArticleOut(a, true), Version: services.ArticleVersion(a)}
}

func getArticle(ctx context.Context, d Deps, in articleIDIn) (articleResult, error) {
	a, err := d.Core.GetArticle(ctx, in.ArticleID)
	if err != nil {
		return articleResult{}, err
	}
	return articleResultOf(WriteMeta{}, a), nil
}

type articleTranslationIn struct {
	Lang            string  `json:"lang" jsonschema:"Language code"`
	Slug            *string `json:"slug,omitempty"`
	Title           *string `json:"title,omitempty"`
	Excerpt         *string `json:"excerpt,omitempty"`
	Body            *string `json:"body,omitempty" jsonschema:"The article text as HTML"`
	Tag             *string `json:"tag,omitempty"`
	MetaTitle       *string `json:"meta_title,omitempty"`
	MetaDescription *string `json:"meta_description,omitempty"`
}

// ArticleFields are the article fields create_article and update_article
// take; a field left out keeps its value.
type ArticleFields struct {
	CoverImagePath *string                `json:"cover_image_path,omitempty" jsonschema:"An upload's url from upload_media, e.g. /uploads/….webp"`
	IsFeatured     *bool                  `json:"is_featured,omitempty"`
	Translations   []articleTranslationIn `json:"translations,omitempty" jsonschema:"One entry per language"`
}

type createArticleIn struct {
	ChangeArg
	ArticleFields
	PublishedAt string `json:"published_at,omitempty" jsonschema:"Publish date (RFC 3339, or now); omit for a draft"`
}

type updateArticleIn struct {
	ChangeArg
	ArticleID   int64  `json:"article_id"`
	BaseVersion string `json:"base_version" jsonschema:"Required: the version get_article (or your last write of this article) returned; the write is refused when the article changed since"`
	ArticleFields
}

// parsePublishedAt reads an RFC 3339 time or "now".
func parsePublishedAt(s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "now") {
		now := time.Now().UTC()
		return &now, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, services.Invalid(fmt.Sprintf("published_at %q is not an RFC 3339 time such as 2026-01-31T09:00:00Z (or now)", s))
	}
	return &t, nil
}

// mergeArticle applies f over a, translation by translation.
func mergeArticle(ctx context.Context, d Deps, a *models.Article, f ArticleFields) error {
	if f.CoverImagePath != nil {
		a.CoverImagePath = strings.TrimSpace(*f.CoverImagePath)
	}
	if f.IsFeatured != nil {
		a.IsFeatured = *f.IsFeatured
	}
	var langs []string
	for _, in := range f.Translations {
		lang := strings.TrimSpace(in.Lang)
		if slices.Contains(langs, lang) {
			return services.Invalid(fmt.Sprintf("language %q is given twice", lang))
		}
		langs = append(langs, lang)
		i := slices.IndexFunc(a.Translations, func(t models.ArticleTranslation) bool { return t.LangCode == lang })
		if i < 0 {
			a.Translations = append(a.Translations, models.ArticleTranslation{ArticleID: a.ID, LangCode: lang})
			i = len(a.Translations) - 1
		}
		t := &a.Translations[i]
		for _, fl := range []struct {
			dst *string
			src *string
		}{{&t.Slug, in.Slug}, {&t.Title, in.Title}, {&t.Excerpt, in.Excerpt}, {&t.Body, in.Body}, {&t.Tag, in.Tag},
			{&t.MetaTitle, in.MetaTitle}, {&t.MetaDescription, in.MetaDescription}} {
			if fl.src != nil {
				*fl.dst = *fl.src
			}
		}
		t.Slug, t.Title = strings.TrimSpace(t.Slug), strings.TrimSpace(t.Title)
	}
	return checkLangs(ctx, d, langs)
}

func createArticle(ctx context.Context, d Deps, in createArticleIn) (articleResult, error) {
	var a models.Article
	if err := mergeArticle(ctx, d, &a, in.ArticleFields); err != nil {
		return articleResult{}, err
	}
	if in.PublishedAt != "" {
		t, err := parsePublishedAt(in.PublishedAt)
		if err != nil {
			return articleResult{}, err
		}
		a.PublishedAt = t
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "create_article")
	if err != nil {
		return articleResult{}, err
	}
	defer done()
	created, res, err := d.Core.CreateArticle(ctx, a)
	if err != nil {
		return articleResult{}, err
	}
	if stored, err := d.Core.GetArticle(ctx, created.ID); err == nil {
		created = stored
	}
	return articleResultOf(writeMeta(res), created), nil
}

func updateArticle(ctx context.Context, d Deps, in updateArticleIn) (articleResult, error) {
	base, err := requireBaseVersion(in.BaseVersion, "get_article")
	if err != nil {
		return articleResult{}, err
	}
	a, err := d.Core.GetArticle(ctx, in.ArticleID)
	if err != nil {
		return articleResult{}, err
	}
	// The fields are merged over this read; UpdateArticleFrom refuses the
	// write unless the stored article is still the one base_version names,
	// so neither this read nor the agent's is stale.
	if services.ArticleVersion(a) != base {
		return articleResult{}, services.Conflict(services.StaleWriteMessage)
	}
	if err := mergeArticle(ctx, d, a, in.ArticleFields); err != nil {
		return articleResult{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "update_article")
	if err != nil {
		return articleResult{}, err
	}
	defer done()
	updated, res, err := d.Core.UpdateArticleFrom(ctx, *a, base)
	if err != nil {
		return articleResult{}, err
	}
	return articleResultOf(writeMeta(res), updated), nil
}

type setPublishedIn struct {
	ChangeArg
	ArticleID   int64   `json:"article_id"`
	PublishedAt *string `json:"published_at" jsonschema:"Publish date (RFC 3339, or now), or null to make the article a draft"`
}

func setArticlePublished(ctx context.Context, d Deps, in setPublishedIn) (articleResult, error) {
	var at *time.Time
	if in.PublishedAt != nil {
		t, err := parsePublishedAt(*in.PublishedAt)
		if err != nil {
			return articleResult{}, err
		}
		at = t
	}
	a, err := d.Core.GetArticle(ctx, in.ArticleID)
	if err != nil {
		return articleResult{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "set_article_published")
	if err != nil {
		return articleResult{}, err
	}
	defer done()
	updated, res, err := d.Core.SetArticlePublished(ctx, in.ArticleID, at, a.UpdatedAt.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return articleResult{}, err
	}
	return articleResultOf(writeMeta(res), updated), nil
}

type deleteArticleIn struct {
	ChangeArg
	ArticleID int64 `json:"article_id"`
}

func deleteArticle(ctx context.Context, d Deps, in deleteArticleIn) (deletedOut, error) {
	if _, err := d.Core.GetArticle(ctx, in.ArticleID); err != nil {
		return deletedOut{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "delete_article")
	if err != nil {
		return deletedOut{}, err
	}
	defer done()
	res, err := d.Core.DeleteArticle(ctx, in.ArticleID)
	if err != nil {
		return deletedOut{}, err
	}
	return deletedOut{WriteMeta: writeMeta(res), Deleted: in.ArticleID}, nil
}

// ── Media ─────────────────────────────────────────────────────────────────────

type mediaOut struct {
	ID           int64     `json:"id"`
	URL          string    `json:"url"`
	ThumbURL     string    `json:"thumb_url,omitempty"`
	OriginalName string    `json:"original_name"`
	MimeType     string    `json:"mime_type"`
	SizeBytes    int64     `json:"size_bytes"`
	Width        int       `json:"width,omitempty"`
	Height       int       `json:"height,omitempty"`
	UploadedAt   time.Time `json:"uploaded_at"`
}

func toMediaOut(m *models.MediaFile) mediaOut {
	out := mediaOut{ID: m.ID, URL: "/uploads/" + m.Filename, OriginalName: m.OriginalName, MimeType: m.MimeType,
		SizeBytes: m.SizeBytes, Width: m.Width, Height: m.Height, UploadedAt: m.UploadedAt}
	if m.ThumbFilename != "" {
		out.ThumbURL = "/uploads/" + m.ThumbFilename
	}
	return out
}

type uploadMediaIn struct {
	ChangeArg
	URL      string `json:"url,omitempty" jsonschema:"A public http(s) URL of the image; give url or base64, not both"`
	Base64   string `json:"base64,omitempty" jsonschema:"The image bytes as base64 (a data: URL works too); give url or base64, not both"`
	Filename string `json:"filename" jsonschema:"A name for the upload, e.g. team-photo.jpg"`
	Alt      string `json:"alt,omitempty" jsonschema:"Alt text; uploads don't store it, so it is echoed back for the block that shows the image"`
}

type uploadMediaOut struct {
	WriteMeta
	Media   mediaOut `json:"media"`
	Existed bool     `json:"existed"`
	Alt     string   `json:"alt,omitempty"`
}

func uploadMedia(ctx context.Context, d Deps, in uploadMediaIn) (uploadMediaOut, error) {
	url, b64 := strings.TrimSpace(in.URL), strings.TrimSpace(in.Base64)
	if (url == "") == (b64 == "") {
		return uploadMediaOut{}, services.Invalid("give exactly one of url or base64")
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "upload_media")
	if err != nil {
		return uploadMediaOut{}, err
	}
	defer done()
	var (
		m       *models.MediaFile
		existed bool
		res     services.WriteResult
	)
	if url != "" {
		m, existed, res, err = d.Core.UploadMediaFromURL(ctx, url, strings.TrimSpace(in.Filename))
	} else {
		m, existed, res, err = d.Core.UploadMediaBase64(ctx, b64, strings.TrimSpace(in.Filename))
	}
	if err != nil {
		return uploadMediaOut{}, err
	}
	return uploadMediaOut{WriteMeta: writeMeta(res), Media: toMediaOut(m), Existed: existed, Alt: in.Alt}, nil
}

type listMediaIn struct {
	Query string `json:"query,omitempty" jsonschema:"Keep uploads whose original file name contains this"`
	Page  int    `json:"page,omitempty" jsonschema:"Page number, from 1 (default 1)"`
}

type listMediaOut struct {
	Media []mediaOut `json:"media"`
	Total int        `json:"total"`
	Page  int        `json:"page"`
}

const mediaPerPage = 50

func listMedia(ctx context.Context, d Deps, in listMediaIn) (listMediaOut, error) {
	limit, offset, page := pageWindow(in.Page, mediaPerPage)
	list, total, err := d.Core.ListMedia(ctx, in.Query, limit, offset)
	if err != nil {
		return listMediaOut{}, fmt.Errorf("list media: %w", err)
	}
	out := listMediaOut{Media: []mediaOut{}, Total: total, Page: page}
	for i := range list {
		out.Media = append(out.Media, toMediaOut(&list[i]))
	}
	return out, nil
}
