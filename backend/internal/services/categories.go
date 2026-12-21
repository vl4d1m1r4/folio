package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"folio/internal/actor"
	"folio/internal/changes"
	"folio/internal/models"
)

// ── Category entity ───────────────────────────────────────────────────────────

// categoryState is a category as change sets snapshot it. It includes the
// linked products, which deleting the category removes (the links cascade),
// so an undo brings them back; product writes that change links track the
// categories involved.
type categoryState struct {
	ID           int64                               `json:"id"`
	Sort         int                                 `json:"sort"`
	Translations []models.ProductCategoryTranslation `json:"translations"`
	ProductIDs   []int64                             `json:"product_ids"`
}

func categoryRef(id int64) changes.Ref {
	return changes.Ref{Type: changes.Category, Key: strconv.FormatInt(id, 10)}
}

func (c *Core) registerCategories() {
	c.register(changes.Category, entityKind{
		state: func(ctx context.Context, r *models.Repository, key string) ([]byte, bool, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return nil, false, err
			}
			cat, err := r.GetProductCategory(ctx, id)
			if err != nil || cat == nil {
				return nil, false, err
			}
			pids, err := r.ProductIDsInCategory(ctx, id)
			if err != nil {
				return nil, false, err
			}
			b, err := json.Marshal(categoryState{ID: cat.ID, Sort: cat.Sort, Translations: cat.Translations, ProductIDs: pids})
			return b, err == nil, err
		},
		restore: func(ctx context.Context, r *models.Repository, key string, before []byte, exists bool) (string, error) {
			id, err := parseEntityID(key)
			if err != nil {
				return "", err
			}
			if !exists {
				return "", r.DeleteProductCategory(ctx, id)
			}
			var s categoryState
			if err := json.Unmarshal(before, &s); err != nil {
				return "", fmt.Errorf("category %d snapshot: %w", id, err)
			}
			return "", r.RestoreCategory(ctx, models.ProductCategory{ID: id, Sort: s.Sort, Translations: s.Translations}, s.ProductIDs)
		},
	})
}

// ── Categories ────────────────────────────────────────────────────────────────

func validateCategory(cat models.ProductCategory) error {
	if len(cat.Translations) == 0 {
		return Invalid("at least one translation is required")
	}
	for _, t := range cat.Translations {
		if t.Slug == "" || t.Name == "" {
			return Invalid(fmt.Sprintf("translation %q requires slug and name", t.LangCode))
		}
	}
	return nil
}

func checkCategorySlugs(ctx context.Context, r *models.Repository, cat models.ProductCategory) error {
	for _, t := range cat.Translations {
		conflict, err := r.ProductCategorySlugConflictExists(ctx, t.Slug, t.LangCode, cat.ID)
		if err != nil {
			return internalError("failed to check slug uniqueness", err)
		}
		if conflict {
			return Conflict(fmt.Sprintf("slug %q already used in language %q", t.Slug, t.LangCode))
		}
	}
	return nil
}

// ListCategories returns every category in display order with its product
// count.
func (c *Core) ListCategories(ctx context.Context) ([]models.ProductCategory, error) {
	items, err := c.repo.ListProductCategories(ctx)
	if err != nil {
		return nil, internalError("failed to load categories", err)
	}
	if items == nil {
		items = []models.ProductCategory{}
	}
	return items, nil
}

// CreateCategory stores a new category; a zero Sort puts it last. It returns
// cat with its new id. REST rebuilds the site itself; agents get a build here.
func (c *Core) CreateCategory(ctx context.Context, cat models.ProductCategory) (*models.ProductCategory, WriteResult, error) {
	if err := validateCategory(cat); err != nil {
		return nil, WriteResult{}, err
	}
	cat.ID = 0
	res, err := c.write(ctx, func(w *Writer) error {
		if err := checkCategorySlugs(ctx, w.Repo, cat); err != nil {
			return err
		}
		id, err := w.Repo.CreateProductCategory(ctx, cat)
		if err != nil {
			return internalError("failed to create category", err)
		}
		cat.ID = id
		return w.Created(categoryRef(id))
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	c.startBuild(ctx, &res, false)
	return &cat, res, nil
}

// UpdateCategory replaces a category's position and translations.
func (c *Core) UpdateCategory(ctx context.Context, cat models.ProductCategory) (*models.ProductCategory, WriteResult, error) {
	if err := validateCategory(cat); err != nil {
		return nil, WriteResult{}, err
	}
	res, err := c.write(ctx, func(w *Writer) error {
		// REST has always answered a missing category with the 500 below;
		// agents get a clear 404.
		if actor.From(ctx).Kind == actor.Agent {
			existing, err := w.Repo.GetProductCategory(ctx, cat.ID)
			if err != nil {
				return internalError("failed to load category", err)
			}
			if existing == nil {
				return NotFound("category not found")
			}
		}
		if err := checkCategorySlugs(ctx, w.Repo, cat); err != nil {
			return err
		}
		if err := w.Track(categoryRef(cat.ID)); err != nil {
			return err
		}
		if err := w.Repo.UpdateProductCategory(ctx, cat); err != nil {
			return internalError("failed to update category", err)
		}
		return nil
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	c.startBuild(ctx, &res, false)
	return &cat, res, nil
}

const categoryOrderStaleMessage = "the categories changed meanwhile; reload and try again"

// ReorderCategories sets the display order: ids must list every category
// exactly once (409 otherwise). Every category is tracked.
func (c *Core) ReorderCategories(ctx context.Context, ids []int64) (WriteResult, error) {
	res, err := c.write(ctx, func(w *Writer) error {
		cats, err := w.Repo.ListProductCategories(ctx)
		if err != nil {
			return internalError("failed to reorder categories", err)
		}
		for _, cat := range cats {
			if err := w.Track(categoryRef(cat.ID)); err != nil {
				return err
			}
		}
		if err := w.Repo.ReorderProductCategories(ctx, ids); err != nil {
			if errors.Is(err, models.ErrCategoryOrderStale) {
				return Conflict(categoryOrderStaleMessage)
			}
			return internalError("failed to reorder categories", err)
		}
		return nil
	})
	if err != nil {
		return WriteResult{}, err
	}
	c.startBuild(ctx, &res, false)
	return res, nil
}

// DeleteCategory removes a category (a missing one is not an error); its
// products stay, unlinked, and are tracked since their links change.
func (c *Core) DeleteCategory(ctx context.Context, id int64) (WriteResult, error) {
	res, err := c.write(ctx, func(w *Writer) error {
		if err := w.Track(categoryRef(id)); err != nil {
			return err
		}
		pids, err := w.Repo.ProductIDsInCategory(ctx, id)
		if err != nil {
			return internalError("failed to delete category", err)
		}
		for _, pid := range pids {
			if err := w.Track(productRef(pid)); err != nil {
				return err
			}
		}
		if err := w.Repo.DeleteProductCategory(ctx, id); err != nil {
			return internalError("failed to delete category", err)
		}
		return nil
	})
	if err != nil {
		return WriteResult{}, err
	}
	c.startBuild(ctx, &res, false)
	return res, nil
}
