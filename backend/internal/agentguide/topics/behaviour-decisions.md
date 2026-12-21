# Behaviour decisions: ask, then say what you chose

Designs show how a site looks, rarely how it behaves. When a design or brief
doesn't say how something behaves, **ask the developer before you build it**.
If you can't ask (the developer told you to work alone), choose the plainest
behaviour and list every such choice in your report, so they can change it.

## Things designs usually leave open

- **Motion**: whether a slideshow autoplays, and how fast; whether an intro
  animation or loader plays on every visit or once per session; entrance
  animations on scroll; parallax. Default to no autoplay, no intro, and
  respecting `prefers-reduced-motion`.
- **Navigation**: whether the header sticks to the top; how the mobile menu
  opens; which pages go in the header and which in the footer; the order of
  the languages.
- **Links**: whether cards are clickable as a whole or only through their
  title; whether outside links open in a new tab (Folio's Navigation,
  Sub-navigation and Nav Item blocks always open external links in a new tab,
  see `get_guide("limitations")`).
- **Hover and focus states**, on dark sections too.
- **Empty states**: what a grid shows with no items, what a page shows before
  the owner adds content.
- **Language fallbacks**: whether a page that exists in one language only is
  linked from the others.
- **Formats**: dates, prices ("100 ден" or "MKD 100"), phone numbers.
- **Forms**: which form goes where and who receives it
  (`get_guide("secrets")`).
- **Shop and booking**: whether prices show VAT, how many people a service
  can be booked with, how far ahead customers can book.

## How to ask

Ask in one batch, early, with your proposed answer for each question, e.g.
"Slideshow: autoplay every 6 s, pausing on hover, off for reduced motion. OK?"
The developer can then confirm most of them at once.

## In your report

List each decision you made without an answer, where it lives (the custom
JS, the block's settings, a theme value) and how to change it. Decisions
coded in custom JS should be constants at the top of the script, named
plainly (`AUTOPLAY_MS = 6000`).
