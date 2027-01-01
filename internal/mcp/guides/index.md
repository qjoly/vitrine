# Vitrine guide

Vitrine publishes web pages ("artifacts") for your company: dashboards, documents, decks,
prototypes, small apps. Each artifact is versioned, shareable, commentable, and can keep data.

## Topics — call `guide` with `topic`

- `pages` — how a page is built, served and sandboxed. **Read before the first publish.**
- `design` — what makes a page look crafted; anti-patterns to avoid. **Read before the first publish.**
- `canvas` — several screens side by side: mockups, design options, flows, one screen at several sizes.
- `kit` — the `/_kit/kit.css` design system: tokens, layout, components, snippets.
- `runtime` — `window.vitrine`: storage (per-user and shared), database with access rules, live updates, AI, theme, user.
- `react` — publishing a React component (`App.jsx`/`App.tsx`), imports, Tailwind.
- `markdown` — publishing a `.md` document: callouts, mermaid, tables, interactive task lists.
- `dataviz` — charts that read well: choosing, Chart.js/Recharts setup with kit colors.
- `diagrams` — inline SVG and Mermaid diagrams that look good.
- `editorial` — documents, reports, decision docs, one-pagers.
- `slides` — decks with `vt-deck`, keyboard navigation, print to PDF.
- `workflow` — the MCP loop: publish, share, comments, edits, data, templates. Full tool reference.

## Golden rules

1. Read `pages` and `design` once per session before the first publish; read `kit` before writing CSS.
2. One page → one self-contained `index.html`. Several screens, options or a flow → a canvas (`canvas` topic),
   never tabs or a grid of mockups in one page. Pages link `/_kit/kit.css`. Use `.vt-*` components and
   `var(--vt-*)` tokens before writing custom CSS. Never hardcode colors: pages must work in light and dark.
3. One purpose per page. Put the answer first (headline number, decision, recommendation), details after.
4. Restraint: warm neutrals + the single accent, the kit type scale only, a 4px spacing rhythm,
   at most one display-serif heading per section. No gradients, no emoji decoration, no centered walls of text.
5. Real content only. No lorem ipsum. If data is illustrative, label it "Sample data" visibly.
6. Responsive (works at 375px), accessible (labels, contrast, focus states), printable.
7. Iterate with `edit_artifact` (exact `old_text`, `base_version` from the last result). Re-publish whole
   files only for large rewrites. On `conflict`, re-read and retry.
8. Always end by giving the user the artifact URL. Before editing a shared page, `read_comments`.
