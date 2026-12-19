package services

import (
	"context"

	"folio/internal/actor"
	"folio/internal/blocks"
	"folio/internal/models"
)

// refExists returns, for an agent, a check of link references
// (folio:page/<id>, …) against r, so a write can't link to something that
// does not exist; nil for the admin, whose editor only picks existing
// targets. A lookup error counts as found: it must not block the write.
func refExists(ctx context.Context, r *models.Repository) func(blocks.LinkRef) bool {
	if !actor.From(ctx).Strict() {
		return nil
	}
	cache := map[blocks.LinkRef]bool{}
	return func(ref blocks.LinkRef) bool {
		if v, ok := cache[ref]; ok {
			return v
		}
		ok, err := r.LinkTargetExists(ctx, ref.Kind, ref.ID)
		found := ok || err != nil
		cache[ref] = found
		return found
	}
}

// checkLinkRefs rejects, for an agent, link references in next (decoded
// JSON; what names it) to missing targets, except values prev already held.
func checkLinkRefs(ctx context.Context, r *models.Repository, what string, next, prev any) error {
	exists := refExists(ctx, r)
	if exists == nil {
		return nil
	}
	var issues []blocks.Issue
	for _, h := range blocks.NewLinkRefs(what, next, prev) {
		if !exists(h.Ref) {
			issues = append(issues, h.Issue())
		}
	}
	if len(issues) == 0 {
		return nil
	}
	return Invalid((&blocks.ValidationError{Issues: issues}).Error())
}
