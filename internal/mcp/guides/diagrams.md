# Diagrams

## Choose

- **Mermaid** — flows, sequences, state machines, Gantt, ER. Fast, consistent, editable. Default choice.
- **Inline SVG** — architecture overviews, bespoke illustrations, anything where layout matters.
- Never a screenshot of a diagram, never ASCII art in a page.

## Mermaid in an HTML page

```html
<pre class="mermaid vt-diagram">
flowchart LR
  user([Employee]) --> app[Vitrine app]
  app --> db[(Postgres)]
  app -. sandboxed iframe .-> content[Content origin]
</pre>
<script type="module">
  import mermaid from "https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs";
  const css = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
  mermaid.initialize({
    startOnLoad: true,
    theme: "base",
    fontFamily: css("--vt-font-sans"),
    themeVariables: {
      fontSize: "14px",
      background: css("--vt-surface"),
      primaryColor: css("--vt-surface"),
      primaryTextColor: css("--vt-ink"),
      primaryBorderColor: css("--vt-border-strong"),
      lineColor: css("--vt-muted"),
      secondaryColor: css("--vt-surface-2"),
      tertiaryColor: css("--vt-bg-subtle"),
      clusterBkg: css("--vt-bg-subtle"),
      clusterBorder: css("--vt-border"),
      edgeLabelBackground: css("--vt-surface"),
    },
  });
</script>
```
(In Markdown artifacts, just write a ` ```mermaid ` block — theming is automatic.)

Mermaid rules: left-to-right (`LR`) for pipelines, top-down (`TD`) for hierarchies; ≤ 12 nodes per
diagram (split otherwise); short labels (2–4 words); use `subgraph` for boundaries (VPC, team, cluster);
dotted edges (`-.->`) for async/optional; shapes carry meaning: `[( )]` data store, `([ ])` actor, `{ }` decision.
Highlight one critical path with `classDef key stroke:#E2553A,stroke-width:2px` (the only hex allowed —
or set it from `css("--vt-accent")` in JS).

## Inline SVG that looks designed

```html
<figure>
  <svg viewBox="0 0 720 220" role="img" aria-labelledby="t" class="arch">
    <title id="t">Request flow from browser to database</title>
    <defs>
      <marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
        <path d="M0 0 10 5 0 10z" class="arrowhead"/>
      </marker>
    </defs>
    <g class="node"><rect x="16" y="80" width="160" height="60" rx="10"/><text x="96" y="115">Browser</text></g>
    <g class="node key"><rect x="280" y="80" width="160" height="60" rx="10"/><text x="360" y="115">API gateway</text></g>
    <g class="node"><rect x="544" y="80" width="160" height="60" rx="10"/><text x="624" y="115">Postgres</text></g>
    <path d="M176 110H276" class="edge" marker-end="url(#arrow)"/>
    <path d="M440 110H540" class="edge" marker-end="url(#arrow)"/>
    <text x="226" y="100" class="label">HTTPS</text>
  </svg>
  <figcaption>All traffic enters through the gateway; the database is never exposed.</figcaption>
</figure>
<style>
  .arch { width: 100%; height: auto; font-family: var(--vt-font-sans); }
  .arch .node rect { fill: var(--vt-surface); stroke: var(--vt-border-strong); stroke-width: 1.5; }
  .arch .node.key rect { fill: var(--vt-accent-soft); stroke: var(--vt-accent); }
  .arch text { fill: var(--vt-ink); font-size: 14px; font-weight: 500; text-anchor: middle; }
  .arch .label { fill: var(--vt-muted); font-size: 12px; font-weight: 400; }
  .arch .edge { fill: none; stroke: var(--vt-muted); stroke-width: 1.5; }
  .arch .arrowhead { fill: var(--vt-muted); }
</style>
```

SVG rules: always `viewBox` + `width:100%`; style through CSS classes with tokens (dark mode for free);
align everything on an 8px grid; equal box sizes per tier; 1.5px strokes; radius 8–10; 14px labels,
12px annotations; one accent element max; `<title>` for accessibility; leave 16px padding inside the viewBox.
