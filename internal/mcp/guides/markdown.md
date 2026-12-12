# Markdown artifacts

Publish a `.md` file (`index.md` preferred) without `index.html`. It is rendered with the kit's
document styles (`vt-prose`): serif title, 68ch measure, light/dark, print-ready. Fastest way to ship a
clean document — no HTML to write.

````markdown
---
title: Move CI to ephemeral runners
---

# Move CI to ephemeral runners

Static runners drift and cost us ~6 engineer-hours a week. We propose autoscaled, disposable runners.

> [!NOTE]
> Costs are from the February invoice; traffic assumptions in the appendix.

## Options

| Option | Cost / month | Cold start |
|---|--:|--:|
| Static + nightly reset | €4,100 | 0 s |
| Pods + shared cache | €2,700 | 12 s |

- [x] Cost estimate validated
- [ ] Security review

```mermaid
flowchart LR
  PR[Pull request] --> Q[Job queue] --> R[Ephemeral runner] --> C[(Build cache)]
```

Decision due March 12.[^1]

[^1]: Steering committee.
````

## Supported

- Front matter `title:` (else the first `# heading` is the title).
- GitHub Flavored Markdown: tables (with alignment), task lists, strikethrough, autolinks, footnotes.
- Callouts: `> [!NOTE]`, `> [!TIP]`, `> [!IMPORTANT]`, `> [!WARNING]`, `> [!CAUTION]`.
- ` ```mermaid ` blocks render as diagrams (themed to match the page). Other fenced blocks render as code.
- Images and links relative to the artifact: `![Architecture](img/arch.png)`, `[data](data.csv)`.

## Task lists are interactive

`- [ ]` / `- [x]` checkboxes are clickable for owners and editors: flipping one rewrites the
matching line in the source `.md` and publishes it as a new version, exactly like an edit from
the code panel (the server enforces the role; viewers see disabled checkboxes). The state lives
in the file, not in a database — so re-reading the artifact (here, via `read_artifact`) shows the
persisted `- [x]`. A scheduled agent can tick "delivery received" and act on it on the next run.

Keep task lists at the top level of the document (deeply nested or indented-code lookalikes are
not tracked), and do not duplicate checkbox-looking lines inside code blocks.

## Writing it well

- Title as a statement; first paragraph = the summary a busy reader needs (it is styled as a lead).
- `##` for sections, `###` sparingly. No `####` soup.
- Tables for comparisons (right-align numbers with `--:`), callouts for the 1–2 things that must not be missed.
- Need custom layout, charts or interactivity? Switch to an `index.html` with `vt-prose` (see `editorial`).
