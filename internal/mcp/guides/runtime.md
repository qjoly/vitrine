# Runtime: `window.vitrine`

Injected into every HTML page before your scripts. Everything async returns a Promise.
Calls fail (reject) when the viewer has no right to do the operation: always `try/catch` writes.

```js
vitrine.artifact            // { id, title, version, role }  version = number viewed; role = "owner" | "editor" | "viewer"
await vitrine.user()        // { id, name, email } or null for anonymous public viewers
```

## Storage

Two scopes per artifact:
- **user** (default): private to the current viewer. Drafts, preferences, personal progress.
- **shared** (`{ shared: true }`): one store for everyone who can open the artifact. Polls, boards,
  form responses, team checklists. Anonymous viewers can read but may not be allowed to write.

Values are any JSON. Keep each value small (< 100 KB); prefer one key per record over one huge array
when several people write concurrently (no lost updates).

```js
await vitrine.storage.set("draft", { text, savedAt: Date.now() });          // user scope
const draft = await vitrine.storage.get("draft");                            // value or null
await vitrine.storage.delete("draft");

await vitrine.storage.set(`vote:${me.id}`, "option-b", { shared: true });    // one key per voter
const votes = await vitrine.storage.list("vote:", { shared: true });         // [{ key, value, updated_at }]

const off = vitrine.storage.subscribe(() => refresh());                      // shared changes, live
// call off() to stop
```

`subscribe` fires when any viewer changes shared data. Treat the callback as "something changed":
re-read with `list`/`get` (debounce if writes are frequent).

## AI

```js
if (vitrine.ai.available) {
  const text = await vitrine.ai.complete("Summarize these notes in 3 bullets:\n" + notes, {
    system: "You are concise. Answer in English.",
    max_tokens: 400,
  });
}
// or a conversation:
await vitrine.ai.complete([{ role: "user", content: "Hi" }, { role: "assistant", content: "Hello" }, { role: "user", content: "…" }]);
```
Only when the admin configured a model. Rate-limited per user. Always design a fallback when
`vitrine.ai.available` is false (hide the button, show a hint) and show a spinner while waiting.

## Theme

```js
vitrine.theme                      // "light" | "dark"
vitrine.onTheme((t) => redraw(t)); // re-render charts/canvas with fresh token colors
```
The runtime also sets `<html data-theme>`, so kit tokens update by themselves; only JS-drawn things need this.

## Compatibility & persistence

- `localStorage` is persisted **per user, per artifact** (synchronous API, works like normal).
  Good for small UI state. Use `vitrine.storage` for anything shared or larger.
- `window.storage` (Claude artifact storage API) and `window.claude.complete(prompt)` are provided so
  pages written for Claude.ai work unchanged. Prefer `vitrine.*` in new pages.
- Outside Vitrine (file opened locally) `window.vitrine` may be missing: guard with
  `const vt = window.vitrine;` and degrade gracefully when you want the page to work standalone.

## Patterns

### Live shared board (poll, retro, checklist)

```js
const me = await vitrine.user();
async function refresh() {
  const items = await vitrine.storage.list("card:", { shared: true });
  render(items.map((e) => e.value).sort((a, b) => a.createdAt - b.createdAt));
}
async function addCard(text, column) {
  const id = crypto.randomUUID();
  await vitrine.storage.set(`card:${id}`, { id, text, column, author: me?.name ?? "Guest", createdAt: Date.now() }, { shared: true });
}
vitrine.storage.subscribe(refresh);
refresh();
```

### Per-user drafts with autosave

```js
const box = document.querySelector("textarea");
box.value = (await vitrine.storage.get("draft")) ?? "";
let t; box.addEventListener("input", () => { clearTimeout(t); t = setTimeout(() => vitrine.storage.set("draft", box.value), 400); });
```

### Form responses (owner reads them later with `data_list`)

Show aggregated results only to `vitrine.artifact.role` `owner`/`editor` when answers are sensitive.


```js
form.addEventListener("submit", async (e) => {
  e.preventDefault();
  const me = await vitrine.user();
  const data = Object.fromEntries(new FormData(form));
  await vitrine.storage.set(`response:${me?.id ?? crypto.randomUUID()}`, { ...data, at: new Date().toISOString(), by: me?.name ?? null }, { shared: true });
  showThanks();
});
```
Keying by user id makes a resubmission replace the previous answer.

### AI tool with fallback

```js
const btn = document.querySelector("#summarize");
btn.hidden = !vitrine.ai.available;
btn.onclick = async () => {
  btn.disabled = true; out.innerHTML = '<span class="vt-spinner"></span>';
  try { out.textContent = await vitrine.ai.complete(prompt(input.value), { max_tokens: 500 }); }
  catch (err) { out.innerHTML = `<div class="vt-callout vt-callout--danger">${err.message}</div>`; }
  finally { btn.disabled = false; }
};
```
