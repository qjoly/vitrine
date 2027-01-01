# Canvas: several screens side by side

A canvas is a board the viewer pans and zooms, with every page on it running live. Each screen is its own
HTML file; a [JSON Canvas](https://jsoncanvas.org/spec/1.0/) file (`index.canvas`) says where they sit.

## When

| The user asks for | Publish |
|---|---|
| Mockups or wireframes of several screens | Canvas, a page per screen |
| Options, variants, directions ("show me 3 ways to…") | Canvas, a group per option |
| A user flow or journey | Canvas, screens in a row joined by edges |
| One screen on phone, tablet and desktop | Canvas, the same file at three sizes |
| A redesign, before and after | Canvas, two pages |
| A prototype to click through, a dashboard, a document, a deck | One page (`index.html`), not a canvas |

Don't rebuild a canvas inside one page: no tabs to switch options, no grid of fake phone frames. On a canvas
each screen has its real viewport (`@media`, `vh` and `position: fixed` work), people compare without
clicking, and each comment is pinned to its own screen.

## Publish

One call. **No `index.html` at the root**: it wins over the canvas, which then never shows. To turn an existing
page into a canvas, pass `remove: ["index.html"]`.

```json
{"title": "Checkout: two layouts", "files": [
  {"path": "index.canvas", "content": "…"},
  {"path": "screens/one-page.html", "content": "<!doctype html>…"},
  {"path": "screens/steps.html", "content": "<!doctype html>…"}
]}
```

`index.canvas`:

```json
{"nodes": [
  {"id": "title", "type": "text", "text": "# Checkout\nTwo layouts for the payment step.", "x": 0, "y": 0, "width": 1200, "height": 160},
  {"id": "a", "type": "group", "label": "A · One page", "x": 0, "y": 260, "width": 1910, "height": 980},
  {"id": "a1", "type": "file", "file": "screens/one-page.html", "x": 80, "y": 360, "width": 390, "height": 800},
  {"id": "a2", "type": "file", "file": "screens/one-page.html", "x": 550, "y": 360, "width": 1280, "height": 800},
  {"id": "note", "type": "text", "text": "The total stays visible while scrolling.", "color": "3", "x": 1990, "y": 360, "width": 320, "height": 120}
], "edges": []}
```

The `Design canvas` template (`list_templates`) is a complete one to adapt.

## Layout without the maths

- Sizes: phone 390×800, tablet 820×1100, desktop 1280×800. Taller when the whole page should show.
- Start pages at x 80 and put the next one at x + width + 80. One row per option or per flow.
- Group = its pages plus 80 on each side, 100 above. Next group: 120 below the previous one.
- The same file can sit on the board several times: write one responsive page, show it at each size.

## Nodes and edges

- `file`: `.html`/`.md` pages run live; pictures and videos show as they are. Paths are relative to the
  artifact root. A page's label is its `<title>`, so give each a distinct one.
- `text`: Markdown. Without `color` it is plain text (`#` headings, 72px, for titles); with `color`
  (`"1"`–`"6"` or a hex) it is a sticky note. Body text is 18px: size nodes to fit.
- `group`: a labelled frame around related nodes.
- Edges: `{"id": "e1", "fromNode": "a1", "toNode": "a2", "label": "Pay"}` draws an arrow.
- Several `.canvas` files at the root are tabs: `index.canvas` first, then by name. A leading number
  orders them and is not shown (`1 Home.canvas`, `2 Search.canvas` → tabs "Home", "Search").

## Pages

- Each is a full document: its own `<head>`, `/_kit/kit.css`, scripts. Shared CSS or data can be a file the
  pages load; paths are relative to the page (`../shared.css` from `screens/`).
- Comments, visual editing, full screen and the runtime work in each page as on a single page. PNG export
  saves the page in use; PDF prints a sheet per page.
- To change one screen, `edit_artifact` with its `path`; without `path` you edit the board.
