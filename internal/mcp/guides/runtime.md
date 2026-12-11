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

`vitrine.sample` (same as `await claude.use("sample")` in Claude-style pages) asks the model.
It is `null` when AI is not configured or the viewer is signed out: hide the feature then.

```js
const sample = vitrine.sample;
if (sample) {
  const { text, truncated } = await sample("Summarize these notes in 3 bullets:\n" + notes, {
    system: "You are concise.",
    maxTokens: 400,
    modelTier: "quick",                         // quick | default | complex
    onText: ({ text }) => (out.textContent = text), // streaming, text = whole answer so far
    signal: controller.signal,                  // AbortController
  });
}
await sample([{ role: "user", content: "Hi" }, { role: "assistant", content: "Hello" }, { role: "user", content: "…" }]);
const data = await sample.json("Return {title, tags[]} for: " + text); // parsed JSON value
const { images, maxImages, maxImageBytes } = await sample.limits();
if (images) await sample("What is in this photo?", { images: [file] }); // Blobs, JPEG/PNG/GIF/WebP
```

Tools run in the page; the model calls them and continues with their results:
```js
await sample("What is 12 × 7?", { tools: [{
  name: "multiply", description: "Multiply two numbers",
  inputSchema: { type: "object", properties: { a: { type: "number" }, b: { type: "number" } }, required: ["a", "b"] },
  execute: ({ a, b }) => a * b,   // may be async; return a string or JSON-able value
}] });
```

- Memoryless: send the whole conversation each time.
- Rejections carry `{code, message, text?}` (`text` = partial answer). Codes: `not_configured`,
  `rate_limited`, `ai_error`, `aborted`, `invalid_json`, `images_unsupported`, `invalid_input`.
- Limits: rate-limited per user; at most 5 images of 5 MB, 1 MB of text, 10 tool round trips.
- Show a spinner or stream the text while waiting.
- `vitrine.ai.complete(input, {system, max_tokens})` → `Promise<string>` still works.

## Theme

```js
vitrine.theme                      // "light" | "dark"
vitrine.onTheme((t) => redraw(t)); // re-render charts/canvas with fresh token colors
```
The runtime also sets `<html data-theme>`, so kit tokens update by themselves; only JS-drawn things need this.

## Compatibility & persistence

- `localStorage` is persisted **per user, per artifact** (synchronous API, works like normal).
  Good for small UI state. Use `vitrine.storage` for anything shared or larger.
- `window.storage` (Claude artifact storage API), `window.claude.complete(prompt)` and
  `window.claude.use("sample")` are provided so pages written for Claude.ai work unchanged.
  Prefer `vitrine.*` in new pages.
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
btn.hidden = !vitrine.sample;
btn.onclick = async () => {
  btn.disabled = true; out.innerHTML = '<span class="vt-spinner"></span>';
  try { await vitrine.sample(prompt(input.value), { maxTokens: 500, onText: ({ text }) => (out.textContent = text) }); }
  catch (err) { out.innerHTML = `<div class="vt-callout vt-callout--danger">${err.message}</div>`; }
  finally { btn.disabled = false; }
};
```
