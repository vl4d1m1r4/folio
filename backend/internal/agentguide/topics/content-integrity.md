# Content integrity: no invented facts

The site you build is published under a real business's name. A wrong
address, price or phone number does real harm, and the owner may not notice
it for months.

## Never invent facts

- **Don't make up** addresses, postcodes, map coordinates, opening hours,
  prices, phone numbers, email addresses, names of people, awards, client
  lists, years, statistics or quotes. Use only what the developer gave you or
  what the sources they pointed you to state.
- **When a fact is missing, put a visible placeholder** in square brackets,
  in the site's language: `[address]`, `[адреса]`, `[phone]`, `[price]`. Never
  a plausible-looking value. List every placeholder you left, with the page
  and block name, in your report to the developer.
- **Cross-check** every fact against every source you were given. When two
  sources disagree (an old flyer and the current website), don't pick one
  silently: use a placeholder and ask.
- **Copy text exactly** when the developer gives you final copy, prices or a
  menu. Don't "improve" names, units or spelling. Check the prices on the
  built pages against the source with a script when there are many.
- Translations you write yourself are drafts: say which languages you
  translated, so a native speaker can review them.
- Pictures: use only pictures the developer provided or pointed you to. Don't
  present a stock or generated picture as the business's own premises, staff
  or products; when you use one as a stand-in, name it in your report.

## Keep facts in one place

- **Don't repeat the same contact details in dozens of blocks.** Put the
  address, phone and hours once in the footer (`footer_sections`, shown on
  every page) and, if needed, once on a contact page. Every copy is one more
  place the owner must remember to change.
- **Don't hand-type counts or lists that go stale**, such as "11 projects" or
  a "latest news" list typed as text. Leave the number out, or use a block
  that counts or lists by itself: an Article grid or Latest articles for
  articles, a Product grid for products.
- Dates: write "since 2009" rather than "for 15 years".

## Links

- Phone numbers link as `tel:` with the full international number and no
  spaces: `<a href="tel:+38975123456">075 123 456</a>`. Email as `mailto:`.
- Directions link to Google Maps with the coordinates or the exact address
  the developer gave you:
  `https://www.google.com/maps/dir/?api=1&destination=41.0312,21.3332`.
- Social links come from `set_links({"kind": "social", …})` and are shown by the
  Social links blocks; don't repeat the URLs in Text blocks.
- Check that every link you wrote leads somewhere on the built site
  (`get_guide("verification")`).
