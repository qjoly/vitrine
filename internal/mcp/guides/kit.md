# Kit reference — `/_kit/kit.css`

`<link rel="stylesheet" href="/_kit/kit.css">` (React and Markdown artifacts load it automatically).
The kit lives in cascade layers below your own CSS: a rule in your `<style>` always wins, and so does a
Tailwind v4 utility on the same element (`class="vt-card p-8"` → 32px padding). Components are single
classes prefixed `vt-`. Compose them; don't fight them.
With Tailwind in an HTML page, load v4 (`https://cdn.jsdelivr.net/npm/@tailwindcss/browser@4`), not the v3
`cdn.tailwindcss.com`: v3's unlayered reset wipes kit buttons and inputs.

## Tokens (use them in your CSS: `color: var(--vt-muted)`)

| Group | Tokens |
|---|---|
| Surfaces | `--vt-bg` page · `--vt-bg-subtle` sunken · `--vt-surface` card · `--vt-surface-2` hover/muted · `--vt-surface-3` track/chip |
| Text | `--vt-ink` primary · `--vt-ink-2` body · `--vt-muted` secondary · `--vt-faint` placeholder/disabled |
| Lines | `--vt-border` · `--vt-border-strong` |
| Accent | `--vt-accent` (brand, admin-configurable) · `--vt-accent-solid` button bg · `--vt-accent-hover` · `--vt-accent-text` accent text on surfaces · `--vt-accent-soft` / `--vt-accent-softer` tinted bg · `--vt-accent-border` · `--vt-accent-contrast` text on accent |
| Status | `--vt-success` `--vt-warning` `--vt-danger` `--vt-info`, each with `-soft` (bg) and `-text` (readable text) |
| Type | `--vt-font-sans` · `--vt-font-display` (serif) · `--vt-font-mono` · sizes `--vt-text-xs` 12 · `-sm` 14 · `-base` 16 · `-md` 18 · `-lg` 20 · `-xl` 24 · `-2xl` 32 · `-3xl` 44 · `-4xl` 56 · `-5xl` fluid 48–80 |
| Space | `--vt-space-1` 4px · `-2` 8 · `-3` 12 · `-4` 16 · `-5` 20 · `-6` 24 · `-8` 32 · `-10` 40 · `-12` 48 · `-16` 64 · `-20` 80 · `-24` 96 |
| Shape | `--vt-radius-sm` 6 · `--vt-radius` 10 · `--vt-radius-lg` 14 · `--vt-radius-xl` 20 · `--vt-radius-full` |
| Depth | `--vt-shadow-sm` · `--vt-shadow` · `--vt-shadow-lg` · `--vt-ring` (focus) |
| Motion | `--vt-ease` · `--vt-dur` 180ms · `--vt-dur-slow` 240ms |
| Dataviz | `--vt-chart-1`…`8` categorical · `--vt-seq-1`…`7` sequential · `--vt-div-1`…`7` diverging · `--vt-chart-grid` `--vt-chart-axis` `--vt-chart-label` |

All palette tokens are plain hex, so JS can read them:
`getComputedStyle(document.documentElement).getPropertyValue("--vt-chart-1").trim()`.
Dark mode: `[data-theme="dark"]` on `<html>` (set by the runtime) or `prefers-color-scheme`.

## Typography

`h1`/`h2` use the display serif, `h3`+ the sans. Helpers: `vt-display` (hero size), `vt-h1`, `vt-h2`,
`vt-h3`, `vt-title`, `vt-eyebrow` (small caps label, accent), `vt-lead` (intro paragraph),
`vt-serif`, `vt-mono`, `vt-num` (tabular numbers), `vt-muted`, `vt-faint`, `vt-accent-text`,
`vt-strong`, `vt-text-xs|sm|md|lg|xl`, `vt-truncate`, `vt-clamp-2`, `vt-center`, `vt-right`, `vt-sr-only`.
`<em>` inside `h1`/`h2`/`.vt-display`/`.vt-hero__title` renders italic in the accent — use once, on the key word.

## Layout

| Class | Use |
|---|---|
| `vt-page` | full-height page with vertical padding |
| `vt-container` (+ `--narrow` 760 · `--wide` 1440 · `--prose`) | centered max-width with fluid side padding |
| `vt-section` | vertical rhythm block; consecutive sections get a divider |
| `vt-stack` (+ `--xs` `--sm` `--md` `--lg` `--xl`) | vertical flow with gap; custom: `style="--vt-gap: 12px"` |
| `vt-cluster` (+ `--sm` `--lg` `--between` `--end` `--start`) | horizontal wrap row (toolbars, tag lists) |
| `vt-spacer` | pushes following items to the end inside a cluster/topbar |
| `vt-grid` | auto-fit cards, min width `--vt-min` (240px) |
| `vt-grid--2|3|4|6` + `vt-span-2|3|full` | fixed columns, collapse on tablet/mobile |
| `vt-split` (+ `--top`) | two equal columns, stacks under 820px |
| `vt-sidebar` / `vt-sidebar--right` | 260px side column + content; `vt-sticky` for a sticky nav |
| `vt-topbar` + `vt-topbar__brand` + `vt-nav` | sticky translucent app header; `aria-current="page"` marks active link |

## Components

```html
<!-- Card -->
<article class="vt-card">
  <div class="vt-card__header">
    <div><h3 class="vt-card__title">Pipeline</h3><p class="vt-card__meta">Updated 2h ago</p></div>
    <span class="vt-badge vt-badge--success vt-badge--dot">On track</span>
  </div>
  …
  <div class="vt-card__footer">…</div>
</article>
```
Variants: `vt-card--flat` `--raised` `--sunken` `--accent` (tinted, for the one recommendation)
`--compact` `--flush` (no padding, for tables/media) `--interactive` (hover lift; also `a.vt-card`).
`vt-card__media` = full-bleed top image.

```html
<!-- Buttons -->
<button class="vt-btn vt-btn--primary">Approve</button>
<button class="vt-btn">Secondary</button>
<button class="vt-btn vt-btn--ghost vt-btn--sm">Cancel</button>
```
Variants: `--primary` (one per view) `--soft` `--ghost` `--dark` `--danger` `--link`; sizes `--sm` `--lg`;
`--icon` (square), `--block`. Group: `<div class="vt-btn-group">`. Toggle: `<div class="vt-segmented">`
with `<label><input type="radio" name="v" checked>Week</label>` or `<button aria-pressed="true">`.

```html
<!-- Form field -->
<div class="vt-field">
  <label class="vt-label" for="name">Name <span class="vt-optional">optional</span></label>
  <input class="vt-input" id="name" placeholder="e.g. Atlas">
  <span class="vt-hint">Shown on the dashboard.</span>
</div>
```
Controls: `vt-input`, `vt-select`, `vt-textarea`, `vt-input-group` (icon + borderless input),
`<label class="vt-check"><input type="checkbox"> Label</label>` (also radios),
`<input class="vt-switch" type="checkbox">`, `vt-range`. Error: add `vt-field--error` on the field.

Badges `vt-badge` + `--accent|success|warning|danger|info|solid|outline|dot`.
Tags `vt-tag` (`#` prefix; `vt-tag--plain` without). Keys `vt-kbd`.
Avatars `vt-avatar` (+ `--sm` 24 · default 32 · `--lg` 44 · `--xl` 64) with initials or `<img>`; `vt-avatar-group` overlaps.

```html
<!-- Callout -->
<div class="vt-callout vt-callout--warning">
  <p class="vt-callout__title">Decision needed</p>
  <p>The contract renews automatically on April 1.</p>
</div>
```
Variants: `--note`/`--info`, `--tip`/`--success`, `--warning`/`--caution`, `--danger`, `--accent`.

```html
<!-- Table -->
<div class="vt-table-wrap">
  <table class="vt-table">
    <thead><tr><th>Account</th><th class="vt-num">ARR</th></tr></thead>
    <tbody><tr><td>Northwind</td><td class="vt-num">€284,000</td></tr></tbody>
    <tfoot><tr><td>Total</td><td class="vt-num">€284,000</td></tr></tfoot>
  </table>
</div>
```
Variants: `vt-table--compact`, `vt-table--striped`. Numeric columns: `vt-num` (right-aligned, tabular).

```html
<!-- KPI row -->
<div class="vt-stat-row">
  <div class="vt-stat">
    <span class="vt-stat__label">Revenue</span>
    <span class="vt-stat__value">€1.42<small>M</small></span>
    <span class="vt-stat__meta"><span class="vt-delta vt-delta--up">12.4%</span> vs last quarter</span>
  </div>
</div>
```
`vt-stat` also works alone inside a card. `vt-stat__value--lg` for a hero number.
Deltas: `vt-delta--up` (↑, green), `--down` (↓, red), `--flat`. When "up is bad" (costs, churn, latency) add
`vt-delta--bad` (`vt-delta--up vt-delta--bad` = red ↑); when "down is good" add `vt-delta--good`.

```html
<!-- Tabs, CSS only (up to 6) -->
<div class="vt-tabs">
  <input type="radio" name="t" id="t1" checked><label for="t1">Overview</label>
  <input type="radio" name="t" id="t2"><label for="t2">Details</label>
  <div class="vt-tab-panel">…</div>
  <div class="vt-tab-panel">…</div>
</div>
```
JS tabs: `<div class="vt-tablist" role="tablist"><button role="tab" aria-selected="true">…</button></div>`.

Progress `<div class="vt-progress" style="--value:72"><span></span></div>` (+ `--sm`, `--success|warning|danger`).
Segmented meter `<div class="vt-meter" style="--value:3;--max:5"></div>`.
Bar list (ranking without a chart lib):
`<ul class="vt-bar-list"><li style="--value:82"><span>Qualified</span><b>82</b></li></ul>` (`--value` = % of max; `--vt-bar-c` to recolor).
Charts: wrap canvases in `<div class="vt-chart">` (280px; `--sm` 180, `--lg` 380, or `--vt-chart-h`).
Legend: `<ul class="vt-legend"><li style="--c:var(--vt-chart-1)">Product</li></ul>`. Swatch: `vt-swatch`.

Other: `vt-divider` (`<div class="vt-divider">or</div>`), `vt-empty` (+ `__icon`, `__title`),
`vt-skeleton` (loading block, set height), `vt-spinner`, `vt-list` (+ `--interactive`),
`vt-toast-region` + `vt-toast` (+ `--success|danger`), `<dialog class="vt-dialog">` (+ `__header`, `__title`, `__body`, `__footer`; open with `showModal()`),
`[data-tooltip="Text"]`, `vt-hero` (+ `--center`, `--wash` subtle accent glow; `__title`, `__actions`),
`vt-timeline` (`li.is-done|is-current`, `__date`, `__title`, `__body`), `vt-steps` (`li.is-done|is-current`),
`vt-toc` (sidebar table of contents, `a.is-active`), `vt-doc-meta` (author/date line under a doc title).

## Documents and decks

- `vt-prose`: long-form typography (68ch measure, serif h1/h2, lists, quotes, tables, code, task lists,
  footnotes, `.mermaid`). GitHub-style alerts (`.markdown-alert-note|tip|warning|caution|important`) are styled.
- Decks: `<main class="vt-deck"><section class="vt-slide">…</section></main>`; variants `vt-slide--center`,
  `--dark`, `--accent`; `vt-slide__footer`. Slides number themselves and print one per page (see `slides`).

## Utilities (few on purpose)

`vt-mt-0|2|4|8`, `vt-mb-0`, `vt-w-full`, `vt-rounded`, `vt-border`, `vt-shadow`, `vt-surface`, `vt-subtle`,
`vt-hide-mobile`, `vt-only-mobile`, `vt-no-print`. Everything else: write a small rule with tokens.
