# Pages: how an artifact is built and served

## Entry document (detected per version)

1. `index.html` → served as is (most common, most control).
2. `.canvas` files at the root → a canvas: several pages side by side, one tab per file (see below).
3. `App.jsx`, `App.tsx`, `index.jsx`, `main.tsx` → React: the default export is rendered (see `react`).
4. A `.md` file (`index.md` first) → rendered as a styled document (see `markdown`).
5. A single `.svg` → shown centered on a neutral canvas.

Default to a **single self-contained `index.html`**. Split into files only when it helps
(large data set as `data.json`, shared module, images). Total limit 50 MB, 10 MB per file.

## Canvas: several pages side by side

For screens to compare (phone / tablet / desktop, options A/B/C, the flow of an app), publish each
screen as its own HTML file and lay them out in a [JSON Canvas](https://jsoncanvas.org/spec/1.0/)
file. The viewer draws the board (pan, zoom) and runs every page live at the size you give it, so
`@media` queries, `vh` and `position: fixed` work per page. Comments, visual editing, full screen
and the page's own runtime work in each page as on a single page; PNG export saves the page in use,
PDF prints the canvas with a sheet per page.

```json
{"nodes": [
  {"id": "g1", "type": "group", "label": "Checkout", "x": 0, "y": 0, "width": 2000, "height": 1100},
  {"id": "t1", "type": "text", "text": "# Checkout\nTwo layouts for the payment step.", "x": 80, "y": 80, "width": 1200, "height": 160},
  {"id": "p1", "type": "file", "file": "screens/phone.html", "x": 80, "y": 320, "width": 390, "height": 700},
  {"id": "p2", "type": "file", "file": "screens/desktop.html", "x": 560, "y": 320, "width": 1280, "height": 700},
  {"id": "n1", "type": "text", "text": "The total stays visible while scrolling.", "color": "2", "x": 1880, "y": 320, "width": 320, "height": 120}
], "edges": [{"id": "e1", "fromNode": "p1", "toNode": "p2", "label": "same step"}]}
```

- `file` nodes: `.html`/`.md` pages run live; pictures and videos show as they are. Paths are
  relative to the artifact root. A page's label is its `<title>`.
- `text` nodes: Markdown. Without `color` it is plain text (use `#` headings, 72px, for titles);
  with `color` (`"1"`–`"6"` or a hex) it is a sticky note. Body text is 18px: size nodes to fit.
- `group` nodes: labelled frames around related nodes.
- Several `.canvas` files at the root are tabs: `index.canvas` first, then by name. A leading number
  orders them and is not shown (`1 Home.canvas`, `2 Search.canvas` → tabs "Home", "Search").
- Leave ~40px above each page for its label, and space between pages.
- Each page is a full self-contained document (its own `<head>`, `/_kit/kit.css`, scripts).

## Skeleton

```html
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Q3 Revenue Review</title>
  <link rel="stylesheet" href="/_kit/kit.css">
  <style>
    /* page-specific rules only, always with var(--vt-*) tokens */
  </style>
</head>
<body>
  <main class="vt-page">
    <div class="vt-container vt-stack vt-stack--lg">
      <header class="vt-stack vt-stack--sm">
        <span class="vt-eyebrow">Finance · Q3 2026</span>
        <h1>Revenue grew 12%, driven by enterprise</h1>
        <p class="vt-lead">Self-serve was flat; the two largest deals closed in the last week.</p>
      </header>
      <!-- content -->
    </div>
  </main>
  <script type="module">
    // page logic; window.vitrine is already available
  </script>
</body>
</html>
```

Plain semantic HTML with `<body class="vt">` and a `<main>` also looks good with zero classes
(classless document mode) — ideal for quick notes.

## Paths

- The page is served under a token prefix: `https://content-host/c/<token>/`.
- Reference your own files with **relative** paths: `./data.json`, `img/logo.png`, `fetch("data.json")`.
  A leading slash (`/data.json`) points outside the artifact and fails.
- Kit assets are the exception: `/_kit/kit.css`, `/_kit/fonts/…` are absolute.

## Sandbox (what is different from a normal website)

- The page runs in a sandboxed iframe with an **opaque origin**. No cookies, no access to the app,
  no `window.top` navigation. Links and `target="_blank"` open new tabs. `alert/confirm/prompt` work
  but prefer inline UI.
- `localStorage` works and **persists per user and per artifact** (shimmed by the runtime).
  `sessionStorage` is in-memory. For data shared between viewers use `vitrine.storage` (see `runtime`).
- `window.vitrine` is injected before your scripts run. Theme follows the viewer: the runtime sets
  `data-theme="light|dark"` on `<html>`; kit tokens switch automatically.
- Forms work (`allow-forms`) but there is no server to post to: handle `submit` in JS and save with
  `vitrine.storage`.
- Downloads work (`<a download>` with a Blob URL). Clipboard writes need a user gesture.

## Content Security Policy

- Inline `<script>`/`<style>`, `eval`, `blob:` and `data:` are allowed.
- Scripts, styles and fonts may load from: `cdn.jsdelivr.net`, `unpkg.com`, `cdnjs.cloudflare.com`,
  `esm.sh`, `cdn.tailwindcss.com`, `fonts.googleapis.com`, `fonts.gstatic.com` (plus any host the admin added).
- `fetch` to other hosts may be blocked by the admin policy. Embed data in the page or ship it as a
  file in the artifact. Never depend on an external API without a graceful fallback.
- Images: files in the artifact, `data:` URIs, or `https:` URLs.

## Good defaults

- Pin CDN versions: `https://cdn.jsdelivr.net/npm/chart.js@4.4.6/dist/chart.umd.min.js`.
- Prefer ES modules: `<script type="module">import * as d3 from "https://esm.sh/d3@7";</script>`.
- Keep total page weight low: no huge base64 images; compress data (arrays of rows, not objects of objects).
- Set `<title>` and pass the same `title` to `publish_artifact`.
- Fonts: the kit ships Inter (sans), Instrument Serif (display), JetBrains Mono (code). Don't add others
  unless the brief needs it.
- Test mentally at 375px, 768px, 1440px; in light and dark; and printed.
