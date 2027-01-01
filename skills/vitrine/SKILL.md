---
name: vitrine
description: Create, update and share web pages on the company's Vitrine instance ({{PUBLIC_URL}}) — dashboards, reports, decision docs, slide decks, mockups, design options and user flows side by side, prototypes, forms and small team apps. Use when the user asks for a page, artifact, dashboard, report, one-pager, deck, mockup, wireframe, design variants, visual explainer or interactive tool to view or share, or wants to update, share, or read comments/data on an existing Vitrine artifact.
---

# Vitrine

Vitrine hosts versioned, shareable web pages ("artifacts") for the company at {{PUBLIC_URL}}.
Every publish creates a version, people comment on pages, and pages can store data
(polls, forms, boards). Your job: produce pages that look crafted, and keep the user in the loop with the URL.

## Use it when

- The answer is better **seen or used** than read in chat: dashboard, report, comparison, timeline,
  architecture diagram, deck, mockups, design options, prototype, calculator, form.
- The work is **for other people** (team, manager, meeting, channel): publish, give the link.
- The user names Vitrine, an artifact, or pastes a `{{PUBLIC_URL}}/a/<id>` link.

Don't publish short answers, code meant for a repository, or anything the user asked to keep local.

## Tools

MCP server `vitrine` ({{MCP_URL}}). Tools: `guide`, `whoami`, `list_artifacts`, `get_artifact`, `read_artifact`,
`list_files`, `read_file`, `follow_artifact`, `favorite_artifact`,
`publish_artifact`, `edit_artifact`, `restore_version`, `delete_artifact`, `share_artifact`, `list_versions`,
`read_comments`, `read_all_comments`, `reply_comment`, `resolve_comment`, `data_list`, `data_get`, `data_set`, `data_delete`,
`db_get`, `db_list`, `db_query`, `db_write`, `db_str_replace`, `db_rules_get`, `db_rules_set`, `db_whoami`,
`db_usage`, `db_profiles`, `list_assets`, `upload_asset`, `read_asset`, `delete_asset`, `copy_asset`, `copy_file`, `list_templates`, `create_from_template`,
`list_spaces`.

If these tools are missing, see **Fallback without MCP** below.

## Workflow

1. **Read the guide once per session** before the first publish:
   `guide {topic: "pages"}` and `guide {topic: "design"}`. Then the topic for what you build:
   `canvas` (several screens side by side), `kit` (CSS components), `dataviz`, `editorial`, `slides`, `react`, `markdown`, `diagrams`, `runtime` (storage/AI).
2. **Check for existing work** when the request sounds like an update: `list_artifacts {query}`.
   Templates: `list_templates`, then `create_from_template` and edit.
3. **Build** the shape that fits:
   - one page, document or app → one self-contained `index.html` that links `/_kit/kit.css` (or `App.jsx` for
     a React app, or `index.md` for a plain document);
   - several screens, design options, a flow, or one screen at several sizes → a canvas: `index.canvas` + one
     HTML file per screen, no root `index.html` (`guide {topic: "canvas"}`). Not tabs or a grid in one page.
4. **Publish**: `publish_artifact {title, content | files, description, icon, tags, message}`.
   Keep the returned `id` and `version.id`.
5. **Tell the user**: one line of what it shows + the `url`. New artifacts are private; offer sharing,
   don't do it unasked. For a team page, the user may name a space: `list_spaces`, then
   `publish_artifact {…, space: "<id>"}` (its members get access).
6. **Iterate**:
   - small change → `edit_artifact {id, base_version, edits: [{old_text, new_text}], message}`;
     `old_text` must match exactly once (copy it from `read_artifact`).
   - big change → `publish_artifact {id, base_version, content | files, mode: "patch", message}`.
   - always pass the latest `base_version`; on `conflict`, `read_artifact` again and redo the change.
7. **Feedback loop**: `read_comments {id}` (or `read_all_comments` across artifacts) → fix → `reply_comment {id, parent_id, session, body: "Fixed in v5: …"}`
   → `resolve_comment {comment_id}`. Comments may anchor to an element (`anchor.selector`, `anchor.text`).
   If you can subscribe to MCP events, `comment.created {id, session}` wakes you on new comments
   (`session`: 8+ random characters, the same as in `reply_comment`, so your own replies don't).
8. **Collected data**: `data_list {id, scope: "shared"}` returns what a page stored (survey answers, votes…).

## Design essentials (details in `guide design` and `guide kit`)

- Answer first: the `h1` is a statement ("Churn fell for 3 straight months"), a `vt-eyebrow` gives context,
  a `vt-lead` paragraph summarizes. Details below.
- Use kit components (`vt-card`, `vt-stat-row`, `vt-table`, `vt-callout`, `vt-badge`, `vt-btn`, `vt-tabs`…)
  and tokens (`var(--vt-muted)`, `var(--vt-chart-1)`). Never hardcode colors: pages switch light/dark and
  follow the company accent.
- Restraint: warm neutrals + one accent; the kit type scale; 4px spacing rhythm; no gradients, no emoji
  decoration, no lorem ipsum. Label illustrative numbers "Sample data".
- Responsive at 375px, accessible (labels, contrast, focus), printable.

Minimal page:

```html
<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Support backlog is down 40%</title>
  <link rel="stylesheet" href="/_kit/kit.css">
</head>
<body>
  <main class="vt-page">
    <div class="vt-container vt-stack vt-stack--lg">
      <header class="vt-stack vt-stack--sm">
        <span class="vt-eyebrow">Support · Week 49</span>
        <h1>Backlog is down 40% since the triage change</h1>
        <p class="vt-lead">Median first response is now 3 h. Enterprise tickets still wait longest.</p>
      </header>
      <div class="vt-stat-row">
        <div class="vt-stat"><span class="vt-stat__label">Open tickets</span><span class="vt-stat__value">412</span>
          <span class="vt-stat__meta"><span class="vt-delta vt-delta--down vt-delta--good">40%</span> vs week 45</span></div>
      </div>
    </div>
  </main>
</body>
</html>
```

More skeletons (dashboard, document, deck, live board, form): `references/snippets.md`.

## Page rules that bite

- Relative paths for your own files (`./data.json`), absolute only for `/_kit/…`.
- Sandbox: no cookies; `localStorage` works (persisted per user). Shared data → `window.vitrine.storage`
  with `{shared: true}`; live updates via `vitrine.storage.subscribe`. Presence and live messages
  between current viewers → `vitrine.room`; uploads → `vitrine.assets`; people → `vitrine.user.*`; comments
  from the page → `vitrine.comments`; Share/Comment buttons in the page → `<claude-header>`; speech to text and
  reading aloud → `claude.use("dictation")` / `claude.use("tts")`; a generated file for the visitor to save →
  `vitrine.downloads.save` (see the `runtime` guide).
- External scripts only from jsDelivr, unpkg, cdnjs, esm.sh (pin versions). External `fetch` may be blocked:
  embed data in the page.
- React artifacts: default-export a component in `App.jsx`; bare imports come from esm.sh; Tailwind v4 and the
  kit are preloaded; use `vt-h1`/`vt-h2` classes on headings.

## Etiquette

- Always give the URL after publishing or editing ("Published v3 — <url>").
- One artifact per deliverable; new versions instead of new artifacts, so links stay stable.
- Write a short `message` for each version.
- Never change sharing/visibility or delete without an explicit request.
- Read comments before reworking a page other people already reviewed.

## Fallback without MCP

Use the REST API with a personal token (user creates it in {{PUBLIC_URL}}/settings → API tokens) and
`curl` + `jq`. Ask the user for the token; never print it back.

```bash
export VITRINE_URL="{{PUBLIC_URL}}" VITRINE_TOKEN="vt_…"

# Create
jq -n --arg title "Support backlog" --rawfile html index.html \
  '{title: $title, files: [{path: "index.html", content: $html}], message: "First version"}' |
curl -sS -X POST "$VITRINE_URL/api/artifacts" \
  -H "Authorization: Bearer $VITRINE_TOKEN" -H "Content-Type: application/json" -d @- |
jq '{id, version: .version.id, number: .version.number, url}'

# New version (base_version = version id from the previous response)
jq -n --arg base "$BASE" --rawfile html index.html \
  '{base_version: $base, files: [{path: "index.html", content: $html}], mode: "patch", message: "Fix mobile table"}' |
curl -sS -X POST "$VITRINE_URL/api/artifacts/$ID/versions" \
  -H "Authorization: Bearer $VITRINE_TOKEN" -H "Content-Type: application/json" -d @-
```

Edits, comments, data, sharing: `references/rest-api.md`.
