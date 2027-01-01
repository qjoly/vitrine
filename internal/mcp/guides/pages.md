# Pages: how an artifact is built and served

## Entry document (detected per version)

1. `index.html` → served as is (most common, most control).
2. `.canvas` files at the root → a canvas: several screens side by side, one tab per file (see `canvas`).
3. `App.jsx`, `App.tsx`, `index.jsx`, `main.tsx` → React: the default export is rendered (see `react`).
4. A `.md` file (`index.md` first) → rendered as a styled document (see `markdown`).
5. A single `.svg` → shown centered on a neutral canvas.

Choose by what the user wants to see:

- One page, document, dashboard or app → a **single self-contained `index.html`**.
- Several screens, options or variants, a flow, or one screen at several sizes → a **canvas**: one HTML file
  per screen plus `index.canvas`, and no root `index.html`. Read `canvas` first.

Otherwise split into files only when it helps (large data set as `data.json`, shared module, images). Total limit 50 MB, 10 MB per file.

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
