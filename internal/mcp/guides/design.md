# Design: pages that look crafted

People judge a page in two seconds. Aim for "a good designer made this in an afternoon":
calm, confident, obvious hierarchy, nothing decorative that doesn't carry meaning.

## Before writing code, decide

1. **Reader and job**: who opens this, and what must they know or do after 10 seconds?
2. **The one thing**: the headline number, decision or action. It goes first, biggest.
3. **Shape**: dashboard (scan) · document (read) · deck (present) · tool (do) ·
   canvas (compare screens, options, a flow: see `canvas`). Pick one; don't mix.
4. **Density**: executives → fewer, bigger numbers; operators → dense tables, compact cards.

## Hierarchy

- One `h1` per page, written as a statement ("Revenue grew 12%, driven by enterprise"),
  not a label ("Revenue Dashboard"). Put the label in a `vt-eyebrow` above it.
- Three levels of emphasis are enough: primary (ink, bigger/semibold), secondary (`--vt-ink-2`),
  tertiary (`--vt-muted`, smaller). Emphasize with size, weight and position before color.
- Group with whitespace first, borders second, background third. Never all three on the same box.
- Left-align text. Center only short hero lines and empty states.

## Type

- Use the kit scale only (`--vt-text-*`). A page needs 4–5 sizes, not 12.
- Display serif (`h1`, `h2`, `vt-display`) for titles and big moments, sans for everything else.
  Never serif for UI labels, buttons, or numbers in tables.
- Body 16px, line length 60–75 characters (`vt-prose` or `--vt-measure`), line-height 1.6.
- Numbers: `vt-num` (tabular), consistent precision, units in small muted text (`€1.42<small>M</small>`).
  Format with `Intl.NumberFormat` (thousands separators, compact notation for big values).
- Sentence case for headings and buttons. No ALL CAPS except `vt-eyebrow` and table headers (kit does it).

## Space and layout

- 4px rhythm: gaps of 8/12/16/24/32/48/64. Related items close (8–12), sections far (48–96).
- Use `vt-container` (1120px). Dashboards may go `--wide`; documents use `vt-prose`.
- Align to a grid: equal card heights in a row, consistent padding (`vt-card` = 24px).
- Generous outer margins, tighter inner spacing. Crowded edges look cheap.

## Color

- Neutrals do 90% of the work. The accent marks the one primary action, the key word, the active state,
  or the highlighted series. If everything is accented, nothing is.
- Status colors only for status (success/warning/danger/info), always paired with a label or icon.
- Always tokens (`var(--vt-…)`), never hex in your CSS: the page must survive dark mode and the
  company's brand accent.
- Tinted backgrounds: `--vt-accent-soft` or status `-soft` tokens, not opacity hacks.

## Depth and shape

- Borders 1px `--vt-border`, shadows from tokens only. Flat is fine; one level of elevation per view.
- Radii from tokens: controls 6–10, cards 14, dialogs 20. Never mix square and pill shapes randomly.

## Motion

- Subtle and fast (`--vt-dur`, `--vt-ease`): hover, focus, reveal. No bouncing, no parallax, no
  autoplaying carousels. Respect `prefers-reduced-motion` (the kit does for its own components).

## Dark mode, responsive, print

- Test both themes mentally: tokens handle it if you never hardcode colors (including SVG fills and chart
  colors — read tokens in JS and re-render on `vitrine.onTheme`).
- 375px: grids collapse (kit does), tables scroll inside `vt-table-wrap`, touch targets ≥ 36px.
- Print: the kit hides toasts/topbars; add `vt-no-print` to interactive chrome.

## Accessibility (non-negotiable)

- Every input has a `<label>`; every icon-only button has `aria-label`.
- Text contrast ≥ 4.5:1: use `--vt-ink`, `--vt-ink-2`, `--vt-muted` on surfaces; `--vt-faint` only for
  placeholders and disabled text.
- Visible focus (kit provides it — don't remove outlines). Semantic elements: `button` for actions,
  `a` for navigation, `table` for tabular data, headings in order.
- Color is never the only signal (add text, icon or pattern).

## States

- Empty: `vt-empty` with a one-line explanation and the next action.
- Loading: `vt-skeleton` blocks shaped like the content, or `vt-spinner` inline. Never a blank page.
- Error: inline `vt-callout--danger` with what happened and what to do.
- Long content: sticky `vt-toc`, collapsible `details`, or tabs.

## Anti-patterns LLMs produce (don't)

- Purple/blue gradients, gradient text, glassmorphism everywhere, neon glows.
- Emoji as decoration in headings, bullets and buttons ("🚀 Launch", "✨ Features").
- Every section in a card with a colored left border; every card with a shadow AND border AND tint.
- Giant centered hero for an internal report. Marketing copy for internal tools ("Unlock the power of…").
- 12 font sizes, 6 font weights, 4 accent colors, random radii.
- Walls of centered text; bullet lists of 15 items; tables without alignment of numbers.
- Fake precision (87.3426%), unlabeled axes, pie charts with 9 slices, 3D charts, dual axes.
- Placeholder content ("Lorem ipsum", "John Doe", "Company Name") left in a published page.
- Fixed pixel widths that overflow on mobile; `height: 100vh` blocks that hide content.
- Re-implementing components the kit already has (buttons, badges, tables, tabs).

## Final checklist

- [ ] The first screen answers "so what?".
- [ ] One accent use per area; status colors only for status.
- [ ] Kit components + tokens; no hardcoded colors; dark mode OK.
- [ ] 375px OK; tables scroll; nothing overflows.
- [ ] Numbers formatted, units shown, sources/dates stated.
- [ ] No placeholder text; sample data labeled.
