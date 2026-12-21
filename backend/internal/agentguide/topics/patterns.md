# Block patterns: let the owner add more

A block pattern is a saved block (with its children) that the admin's block
palette offers under "Saved". The owner inserts a copy and fills it in. Save a
pattern for **every repeated or editable part** of a design: a card, a team
member, a menu row, a slide, a gallery row, a page heading, a whole section.
Then the owner can add another card or section without you.

```json
{
  "name": "Project card",
  "mode": "page",
  "block": {
    "type": "container",
    "name": "Project card",
    "config": {"direction": "col", "align": "stretch", "paddingTop": 0, "paddingBottom": 0, "paddingLeft": 0, "paddingRight": 0, "gapX": 0, "gapY": 0, "customClass": "x-card"},
    "children": [
      {"type": "image", "name": "Card photo", "config": {"src": "/uploads/3f2b8c1e-0a5d-4f7e-9a41-2c6d8e7b9f10.webp", "alt": "[replace]", "aspectRatio": "3 / 2"}},
      {"type": "text", "name": "Card title", "config": {"tag": "h3", "content": "[replace] Project title"}},
      {"type": "button", "name": "Card link", "config": {"label": "View project", "href": "#", "variant": "ghost", "customClass": "x-card-link"}}
    ]
  }
}
```

Send it with `save_block_pattern()`. `list_block_patterns()` lists the saved
ones; pass `id` to `save_block_pattern()` to replace one.

## Rules

- **`mode` is the builder the pattern is made for**, and the block is validated
  strictly in that mode: `home` (home, header and footer sections; text in
  `translations`, one entry per language), `page` (text in `config`),
  `article` or `product` (those layouts). The admin offers a pattern in every
  builder that can take its blocks. Inserted into a page, a pattern's
  `translations` become `config` text in the language being edited.
- **Neutral content.** Don't save a real item as the pattern: the owner would
  start every new card from House R13's texts. Use placeholders that are
  obviously to be replaced (`[replace]`, `[замени]`), a generic stock or
  studio picture, and `#` links. Build the real items from the same shape.
- **Ids.** The pattern's block ids are replaced with fresh ones when you save
  it, and again on every insert. An `elementId` in a pattern is kept on insert
  only when the tree doesn't use it yet, so don't rely on ids inside patterns.
- **Names.** Name every block in the pattern (`"Card photo"`, `"Card title"`):
  the admin's Layers panel shows these names. Name the inserted copies after
  their content (`"Card — House R13"`).
- **Insert targets.** In the admin, a pattern goes into the selected Container
  (when it may hold it) or at the end of the tree. Tell the developer which
  Container to select for each pattern, e.g. "select Project grid, then insert
  Project card".
- Saving a pattern changes nothing on the site and starts no build.

List the patterns you saved for the developer, with where each one goes.
