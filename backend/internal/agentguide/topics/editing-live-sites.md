# Editing a live site

Once a person has edited a site in the admin, treat every tree, setting and
item as theirs. Change only what the request is about.

## Rules

- **Open one change set per request** (`begin_change()` … `end_change()`) and
  tell the developer its id. `undo_change()` then takes the whole request
  back, as long as nobody has changed the same things since; otherwise the
  undo is refused and restores nothing. Only the connection that made a set
  can undo it, so a new connection can't undo an older one's sets. If the
  shop service fails during an undo, the undo is partial (`undo_partial`): it
  lists what was restored and what wasn't. Report that list to the developer
  word for word.
- **Read before you write.** Call `get_tree()` and find the blocks by `name`
  and `id`. Call `list_pages()`, `list_articles()` or `list_products()` to
  find items instead of guessing ids.
- **Edit blocks one by one** with `update_block()`, `insert_block()`,
  `move_block()` and `delete_block()`. They change one block and leave the
  rest of the tree as the owner left it. **Don't call `replace_tree()`** on a
  tree someone has edited: it writes your copy over theirs.
- **Never re-run a full build** (your script or plan for the first build)
  over a live site. It overwrites the owner's texts, and its create calls make
  second copies of pages, articles, products and categories.
- **In section trees, change every language.** A language with its own entry
  in `translations` doesn't see a change to `config`
  (`get_guide("translations")`). Change the same text in each language's page
  tree too.
- **Know which writes replace a whole value:**
  - `update_product()`, `update_staff()` and `update_category()` replace the
    item with what you send. Start from `get_product()`, `list_staff()` or
    `list_categories()`.
  - `set_links()` replaces the whole list. Start from `get_links()`.
  - `set_custom_code()` replaces each field you send (`css`, `js`,
    `site_html`) as a whole. Start from `get_custom_code()` and keep the rules
    you weren't asked to change.
  - `set_theme()`, `update_settings()` and `set_ui_strings()` merge your patch
    into what is stored. `apply_theme_preset()` discards the whole theme.
- **Pass back the version you read.** `get_product()`, `get_article()`,
  `get_tree()`, `get_links()`, `get_custom_code()`, `get_settings()` and
  `get_theme()` return a `version` (`get_settings()`: one per key in
  `versions`), and every write returns the new one. `update_product()`,
  `update_article()`, `replace_tree()`, `set_links()`, `set_custom_code()`
  and an `update_settings()` patch that replaces the value (an array or a
  string) require it as `base_version`. If the owner changed the record since
  your read, the write is refused with "This record changed since you read
  it" and nothing is stored. Then read it again, redo your change on the
  current state (keep the owner's edit) and retry with the new version. Never
  retry with the old copy.
- **Site-wide changes reach every page.** The theme, the custom CSS and JS,
  the header and footer trees, and the link lists affect the whole site.
  Change them only when asked, and check several pages afterwards.
- To change a saved pattern, find it with `list_block_patterns()` and replace
  it with `save_block_pattern()` and its `id`. Blocks inserted from it
  earlier don't change.

## When the owner is editing at the same time

Your writes and the admin share the same data. If the owner has a page,
builder or settings screen open from before your write, their next save there
is refused as "modified by someone else" and they must reload, which loses
their unsaved edits. Before you edit, ask the developer to have open admin
screens saved and closed. After your edits, they should reload before working
on.

## Report

Tell the developer what you changed (pages, trees and block names), the
change set id, and anything you noticed but didn't change.
