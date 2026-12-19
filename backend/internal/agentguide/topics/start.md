# Start here

Folio is a self-hosted, multilingual website. The public site is static: every
change you make through these tools triggers a site build, and the live site
shows it once that build has finished.

This topic is a placeholder; the full guide is written in a later step. Until
then:

- Call `get_site_overview` to see the languages, pages, sections and theme.
- Call `list_block_types` and `get_block_schema` before building block trees.
- Open one change set per developer request with `begin_change`, pass its
  `change_set_id` to every write, and close it with `end_change`.
- Every write returns a `build_id`: call `wait_for_build` before you check the
  live site.
