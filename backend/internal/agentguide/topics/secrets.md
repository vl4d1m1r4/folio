# Secrets and server settings: what the developer must do

Some things no tool can set, because they are secrets, server environment
variables or owner-only admin settings. When a site needs one, tell the
developer exactly what to set and what happens until they do. Don't ask them
to paste a secret to you, and never put keys or passwords in blocks, custom
code or settings: everything there is public on the site.

| What | Where the developer sets it | Until it is set |
|---|---|---|
| Site URL | Admin: Settings → General, the **Url** field, then Save & Rebuild. Agents can't change `site.url`. | The site build falls back to `SITE_URL` (below); with neither, no `sitemap.xml`, no `Sitemap:` line in `robots.txt`, no `og:url` and no absolute `og:image` tags. |
| Agent connection URL (optional) | Environment: `SITE_URL`. The site build uses it while the Url field is empty or the placeholder `https://yourblog.com`. For OAuth and the agent connection it wins over the Url field, so changing that field doesn't disconnect agent apps. | Agent connections and `wait_for_build()`'s `url` use the Url field; with neither set, OAuth clients can't connect and `url` is empty. |
| Email provider | Environment: `EMAIL_PROVIDER` (`msgraph`, the default, or `smtp`), then `MS_GRAPH_TENANT_ID`, `MS_GRAPH_CLIENT_ID`, `MS_GRAPH_CLIENT_SECRET`, `MS_GRAPH_SENDER`, or `SMTP_HOST`, `SMTP_PORT` (587), `SMTP_USER`, `SMTP_PASS`, `SMTP_SENDER`. Restart Folio. | **Every email is skipped** and only noted in the server log: contact form notifications and visitor confirmations, order and booking emails. Contact messages are still saved and listed in the admin (Contacts). |
| Spam protection (Turnstile) | Environment: `TURNSTILE_SITE_KEY` **and** `TURNSTILE_SECRET_KEY` (both, or Turnstile stays off). Restart Folio. | Forms are protected by a hidden honeypot field only. |
| Shop service | Environment: `COMMERCE_ENABLED=true`, `COMMERCE_SECRET` (at least 32 characters) and, when the shop service isn't at the default address, `COMMERCE_URL`. Supported in the Docker image. | No cart, checkout or booking; the booking tools fail with `commerce_disabled`. Products can still be shown. `get_site_overview()` reports `commerce_enabled`. |
| Payments and checkout | Admin, Shop settings: card payments (provider and its keys), cash on delivery, bank transfer, shipping zones. Stock levels: the admin's product list. | Nothing can be bought until at least one payment method is on. Bookings can't be paid cash on delivery (`get_guide("booking")`). |
| Accounts | Admin: users, passwords, two-factor login, agent tokens and OAuth connections. | — |
| Storage limit | Environment: `STORAGE_QUOTA_MB`. | Uploads are refused once the limit is reached. |

## Where contact mail goes

Only the **owner** sets the recipients, in the admin: agents can't change
them, because they carry visitors' and customers' personal details. Ask the
developer to set them:

- Contact form messages go to `site.contactEmail` (Settings → General).
  Without it, they go to the address in the `CONTACT_EMAIL` environment
  variable or `config.yaml`.
- New-order emails go to `shop.owner_email` (Settings → Shop), else to
  `site.contactEmail`.

The same holds for the bank transfer instructions customers pay by
(`ui_strings` `checkout_bank_transfer_instructions`, in every language): the
owner writes them under Settings → Translations. A write that changes any of
these is refused with a 403.

Either way, nothing is sent until the email provider is configured. Tell the
developer so, and ask them to send a test message from the built site
(`get_guide("verification")`). Until then the admin's Contacts page and
dashboard warn that submissions are only saved, and they warn too when no
contact address is set.

- The owner's notification has the visitor's address as **Reply-To**, so the
  owner answers with their mail app's Reply. (An address that isn't a single
  plain one, such as `Name <a@b.c>`, is left out.)
- **Visitor confirmation** is an owner setting, off by default: in the admin
  under Settings → Email, "Send visitors a confirmation". When it is on, the
  visitor gets a short thank-you email in the language of the page they wrote
  from. It holds only the owner's texts and the site name, never anything the
  visitor typed. Agents can't turn it on or off
  (`site.contactConfirmation`); tell the developer if the site needs it. Its
  texts are the `ui_strings` `email_contact_confirmation_subject` (`{site}`) and `email_contact_confirmation_intro`, which you can translate
  (`get_guide("translations")`); English and Macedonian have built-in
  texts.

## Files you can't upload

Agents can upload JPEG, PNG, WebP, GIF and SVG pictures and PDF files only
(`get_guide("media")`).

- A font file: the developer uploads it in the admin's Settings, under the
  theme's Fonts, or you load the font from a font service with an `@import`
  (`get_guide("styling")`).
- Another download (a ZIP, a Word or Excel file): host it elsewhere and link
  to it, or ask the developer to upload it in the admin's Media page and give
  you its url. A PDF you can upload yourself.
- A video: host it on YouTube or Vimeo and use a Video block.

## What to tell the developer

At the end of a build, list every item from the table the site still needs,
for example: "Set the site URL to https://radost.mk in Settings → General
(the Url field) and Save & Rebuild; configure SMTP so contact
messages are emailed to hello@radost.mk; add Turnstile keys."
