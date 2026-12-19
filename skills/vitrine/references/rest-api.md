# Vitrine REST API (fallback when MCP is unavailable)

Base: `{{PUBLIC_URL}}/api`. Auth: `Authorization: Bearer vt_…`. JSON in and out.
Errors: `{"error": {"code": "not_found" | "conflict" | "forbidden" | …, "message": "…"}}`.

```bash
auth=(-H "Authorization: Bearer $VITRINE_TOKEN" -H "Content-Type: application/json")
```

| Action | Request |
|---|---|
| Who am I | `GET /me` |
| List | `GET /artifacts?filter=mine&q=backlog&limit=20` → `{items, next_cursor}` |
| Get (metadata + files) | `GET /artifacts/{id}` → artifact with `version`, `files`, `url` |
| Read a file | `GET /artifacts/{id}/versions/{n}/files/index.html` (`n` = number or version id) |
| Create | `POST /artifacts {title, description?, icon?, tags?, visibility?, files: [{path, content, encoding?}], message?, db_rules?}` |
| New version | `POST /artifacts/{id}/versions {base_version, files?, remove?, mode?: "patch"\|"replace", message?, db_rules?}` |
| Edit (str replace) | `POST /artifacts/{id}/edit {base_version, path?, edits: [{old_text, new_text}], message?, db_rules?}` |
| Versions | `GET /artifacts/{id}/versions` |
| Restore | `POST /artifacts/{id}/versions/{n}/restore` |
| Metadata | `PATCH /artifacts/{id} {title?, description?, icon?, tags?, visibility?}` |
| Share | `POST /artifacts/{id}/shares {type: "user"\|"group", principal: email\|group, role: "viewer"\|"editor"}` |
| Comments | `GET /artifacts/{id}/comments?resolved=true` |
| Reply | `POST /artifacts/{id}/comments {body, parent_id}` |
| Resolve | `PATCH /comments/{comment_id} {resolved: true}` |
| Stored data | `GET /artifacts/{id}/data?scope=shared` → `[{scope, key, value, updated_at, updated_by}]` |
| Download | `GET /artifacts/{id}/download` (zip) |

## Examples

```bash
# Small edit
jq -n --arg base "$BASE" \
  '{base_version: $base, edits: [{old_text: "<h1>Draft</h1>", new_text: "<h1>Backlog is down 40%</h1>"}], message: "Sharper title"}' |
curl -sS -X POST "$VITRINE_URL/api/artifacts/$ID/edit" "${auth[@]}" -d @-

# Multi-file publish (binary files as base64)
jq -n --arg base "$BASE" --rawfile html index.html --arg logo "$(base64 < logo.png)" \
  '{base_version: $base, mode: "patch", files: [
     {path: "index.html", content: $html},
     {path: "img/logo.png", content: $logo, encoding: "base64"}]}' |
curl -sS -X POST "$VITRINE_URL/api/artifacts/$ID/versions" "${auth[@]}" -d @-

# Open comments, then resolve one
curl -sS "$VITRINE_URL/api/artifacts/$ID/comments" "${auth[@]}" | jq '.[] | select(.resolved | not) | {id, body, anchor}'
curl -sS -X PATCH "$VITRINE_URL/api/comments/$CID" "${auth[@]}" -d '{"resolved": true}'
```

A `409 conflict` means someone published after your `base_version`: fetch the artifact again,
re-apply your change to the current content, and retry with the new version id.
