# Runtime: `window.vitrine`

Injected into every HTML page before your scripts. Everything async returns a Promise.
Calls fail (reject) when the viewer has no right to do the operation: always `try/catch` writes.

```js
vitrine.artifact            // { id, title, version, role }  version = number viewed; role = "owner" | "editor" | "viewer"
await vitrine.user()        // { id, name, email, avatar_url, guest } or null for anonymous public viewers
```

## People (`vitrine.user.*`, same as `await claude.use("user")`)

Store **ids only**; resolve names every time you render (they change, and differ per viewer).
Guests (`guest: true`) are outside accounts that only see what is shared with them; they get no emails.

```js
const u = vitrine.user;
await u.isOwner(); await u.canEdit();           // booleans
await u.can("data.write");                      // "data.write" | "files.write" | "assets.write" | "people.add"; null when signed out
const me = await u.me();                        // { id, name, avatarUrl, color, email, isOwner, canEdit }, never null
const ps = await u.profiles(idsOnScreen);       // { [id]: { id, name, avatarUrl, color, guest, isMe } }
cell.textContent = ps[id].name || "Someone";    // "" when unknown: use ||, never ??
const hits = await u.search(input.value);       // up to 8 people, for pickers; [] for guests and anonymous
```
Names are other people's input: set them with `textContent`.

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

## Database (`vitrine.db`, same as `await claude.use("db")`)

Documents for anything with rows, owners or access rules: tasks, sign-ups, votes, per-person state.
Paths alternate collection and document: `tasks` is a collection, `tasks/t1` a document,
`tasks/t1/notes` a collection again. `null` for anonymous viewers.

```js
const db = vitrine.db;                                    // or await claude.use("db")
const ref = await db.collection("tasks").add({ title, done: false, by: db.uid });
await db.doc("tasks/" + ref.id).update({ done: true });   // merge; set() replaces; set(d, { merge: true })
await db.doc("tasks/t1").update({ note: db.deleteField() });
const snap = await db.collection("tasks").where("done", "==", false).orderBy("title").limit(50).get();
snap.docs.forEach((d) => render(d.id, d.data()));        // data() is frozen: copy before editing
const off = db.collection("tasks").onSnapshot((s) => render(s.docs), (e) => showError(e));
await db.batch().set(db.doc("a/1"), x).delete(db.doc("a/2")).commit();   // all or none
const lease = await db.doc("docs/d1").acquire({ holder: tabId, ttlMs: 20000 });   // { acquired, version, expiresAt, holder }
```

- `where` ops: `==`, `!=`, `<`, `<=`, `>`, `>=`, `in`, `not-in`, `array-contains`, on top-level fields.
  `orderBy` drops documents without the field. Each document is at most 256 KB.
- `snap.exists` is a boolean; `version` increments on every write. Pass `{ ifVersion }` to `set`,
  `update` or `delete` to refuse the write if someone changed the document since you read it.
- A viewer's private items go in `db.collection("data/users/" + db.uid)`: only that person reads or
  writes them, not even the owner.
- Subscribe once per query (never in render) and patch rows in place. Never seed data on load:
  seed with the `db_write` tool after publishing, and render an empty database gracefully.
- `snap.docChanges()` lists `{type: "added" | "modified" | "removed", doc, oldIndex, newIndex}` since the
  listener's last snapshot (the first is all `added`). Applied in order with `splice`, they turn the old `docs`
  into the new ones. A `removed` doc carries its last body. Unchanged documents keep the same snapshot object
  (`===`), and a listener is not called when nothing changed.
- `ref.acquire({ holder, ttlMs?, data? })` takes a short lease (one editor at a time, a turn, a run-once job)
  unless someone else holds it. Busy returns `{ acquired: false, expiresAt }`, never who holds it. The same
  `holder` renews it; it expires on its own (default 30 s, 1 s to 10 min). `data` merges into the document on
  each grant. It needs the right to write the path, and coordinates only callers that acquire: plain writes
  still go through.

**Rules** (editors): by default every viewer reads and writes. A rule sets the minimum
level for a path and everything under it; per level, the longest matching rule wins. Levels:
`viewer` < `editor` < `owner`, and `self`, which nobody holds. `{self}` matches the caller's id.

```js
// All read, each writes their own vote, the owner tidies:
[{ path: "votes", read: "viewer", write: "owner" }, { path: "votes/{self}", write: "viewer" }]
// Sign-offs nobody else can change, the owner included:
[{ path: "signoffs", read: "viewer", write: "self" }, { path: "signoffs/{self}", write: "viewer" }]
```

Rules belong to versions: pass `db_rules` to `publish_artifact` or `edit_artifact` with the code that relies on
them (omitted keeps the live version's, `[]` restores the defaults). `db_rules_set` changes the live version's
rules in place. A page runs with the rules of the version it serves, or the live version's when that one has
none, and never gets more than the live rules allow. Restoring a version brings its rules back; forks copy the
live ones. Shared data comes from other viewers: treat it as untrusted text (`textContent`, never `innerHTML`).

## Room (live, nothing persists)

Reaches whoever has the page open right now: cursors, "who is here", live reactions, multiplayer moves.
Messages are dropped for late joiners and on slow connections: send absolute state, and keep anything
that must last in `storage`. Everything you hear comes from other viewers: treat it as untrusted text.

```js
const room = vitrine.room;                       // or vitrine.room.join("table-3") for a separate group
room.onPeers((peers) => render(peers));           // [{ id, user: { name, avatar_url, guest }, state, you }]
room.presence({ cursor: [x, y] });                // merged into YOUR state, seen by everyone
const off = room.on("reaction", (data, from) => burst(data.emoji, from.user.name));
await room.emit("reaction", { emoji: "🎉" });     // to the others only; signed-in viewers only
```
Anonymous visitors join as guests (`user.guest: true`): they receive messages and share presence but
cannot `emit`. Limits: 32 KB per message, 8 KB of presence, 60 calls per second, 200 people per room.

## Files (`vitrine.assets`)

Uploads kept with the artifact, outside its versions (photos for a gallery, attachments, avatars).
Signed-in viewers can upload; editors see and delete every file, others only their own.

```js
input.onchange = async () => {
  try {
    const { id, url } = await vitrine.assets.upload(input.files[0]);   // { id, url, name, contentType, sizeBytes }
    await vitrine.storage.set(`photo:${id}`, { id, caption }, { shared: true });  // store the id, not the url
  } catch (err) { show(err.message); }                                 // err.code: unsupported_type, too_large…
};
img.src = vitrine.assets.url(photo.id);           // rebuild the url from the id on every visit
const { assets, usage } = await vitrine.assets.list();
await vitrine.assets.delete(id);                  // only on a deliberate action
```
Accepted: images (SVG ≤ 2 MB), video, audio, PDF, fonts, text/CSV/Markdown/JSON; CSS and JavaScript
for editors only. 32 MB per file, 200 MB per artifact, 50 MB per viewer. Hide upload UI when
`vitrine.assets.available` is false (anonymous visitor). Never inject an uploaded file as HTML.
Forks and pages made from a template get a copy of the files with the same ids, so stored ids keep working.
To reuse files in another artifact, copy them there (`copy_asset`, or "Copy to…" in the Files panel).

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

## Comments (`vitrine.comments`, same as `await claude.use("comments")`)

The page writes comments as the viewer; the viewer's Comments panel shows every thread, so never build a list.
Only inside the Vitrine viewer and for signed-in viewers (`claude.use("comments")` resolves `null` elsewhere).
The viewer is asked once per artifact before the first write. Call writes from a click, never on load.

```js
const c = vitrine.comments;
await c.openComposer({ element: card });         // opens the panel's composer pinned to it; no consent needed
const anchor = await c.anchorFor(card);
const { threadId } = await c.create({ anchor, text: "Typo here" }); // plain text, ≤ 4 KB
await c.reply(threadId, "Fixed");
await c.resolve(threadId, true);
await c.delete(threadId);                        // author or owner only
```
Rejections carry `code`: `consent_required` (keep the draft), `forbidden`, `invalid`, `not_found`,
`rate_limited`, `unavailable`. `sendToClaude` rejects with `claude_unavailable`; `canSendToClaude()` is `"off"`.

## Viewer controls (`vitrine.ui`, same as `await claude.use("ui")`)

An app can draw the viewer's Share, Comment and People (who else is viewing) buttons in its own header;
the viewer then hides its own (Share stays in its ⋯ menu). Tags need no script and stay hidden outside the viewer:
```html
<claude-header><h1>Kanban</h1></claude-header>          <!-- your row, then Share/Comment at the end -->
<claude-comment></claude-comment>                       <!-- one control, drawn as a button -->
<claude-share hidden><button class="btn">Invite</button></claude-share> <!-- drives your own button -->
```
Style the drawn buttons with `--claude-color`, `--claude-background`, `--claude-radius`, `--claude-height`,
`--claude-font-family`. From script:
```js
const ui = await claude.use("ui");               // null outside the viewer
const share = await ui.share({ at: btn, change: (s) => { btn.hidden = !s; } });
btn.onclick = () => share.set({ open: true });   // comment: s = { label, count, open, mode, list }
```
`people` state is `{ faces: [{ name, initials, color, photo? }], total, label, open }`, or `null` while nobody
else is here (and for anonymous visitors). `<meta name="vitrine-ui" content="all">` hides the viewer's buttons
without drawing any.

## Voice (`await claude.use("dictation")`, `await claude.use("tts")`)

The viewer holds the microphone and the voice (the browser's speech engine); the page only sends and gets
words. Both are `null` outside the viewer, for anonymous visitors, and in browsers without speech support
(dictation needs Chrome or Edge): hide the mic or speaker and keep the text on screen.
```js
const d = await claude.use("dictation");
mic.onclick = () => (d.active() ? d.stop() : d.start().catch((e) => note(e.code))); // start() straight from the click
d.onPartial(({ text }) => (draft.textContent = text));        // live guess, replaces the last
d.onFinal(({ text }) => (field.value += text));               // settled piece, already joined with a space
d.onState(({ state, reason }) => (mic.ariaPressed = state !== "idle"));
```
The first `start()` asks the viewer once per artifact; `not_granted` or `dismissed` → keep typing. Errors carry
`code`: `no_gesture`, `not_granted`, `dismissed`, `stopped`, `unavailable`, `upstream_error`.
```js
const t = await claude.use("tts");
await t.speak("Plain text, up to 2,000 characters");           // after the viewer clicked or typed in the page
await t.speak([{ text: "Hi", voice: "airy", id: "q1" }, { text: "Hello", voice: "glassy" }], { rate: 1.1 });
t.add(lines); t.stop(); t.pause(); t.resume(); t.setRate(1.2);  // a new speak() replaces the reading
t.onState(({ state, reason }) => …); t.onLine(({ line, id }) => …); t.onPosition(({ ms, line }) => …);
```
Voices `buttery`, `airy`, `glassy`, `rounded` map to the browser's voices for the language; none named uses the
viewer's default. While listening or reading, the viewer shows its own Stop (Escape works too).

## Downloads (`vitrine.downloads`, same as `await claude.use("downloads")`)

The page hands a file it generated to the viewer, which shows the final name and size and saves it only if the
visitor accepts. `null` outside the viewer and for anonymous visitors: hide the button.
```js
const dl = await claude.use("downloads");
btn.hidden = !dl;
btn.onclick = () => dl.save({ filename: "report.csv", data: csv }).catch((e) => e.code !== "declined" && note(e.code));
```
`data` is a non-empty string (UTF-8), Blob, ArrayBuffer or typed array. Extensions follow Claude's list (csv,
json, txt, md, html, svg, ics, pdf, png, jpg, gif, webp, zip, docx, xlsx, pptx, mp3, mp4, webm, fonts, 3D files…);
others fail with `rejected_extension`. Other codes: `declined` (never retry on your own), `rate_limited` (a prompt
is open, or three declines in a minute), `bad_request`, `unavailable`.

## Theme

```js
vitrine.theme                      // "light" | "dark"
vitrine.onTheme((t) => redraw(t)); // re-render charts/canvas with fresh token colors
```
The runtime also sets `<html data-theme>`, so kit tokens update by themselves; only JS-drawn things need this.

## Export

The viewer's menu offers "Download as PDF…" (the page prints itself, on light paper) and "Download as PNG"
(the whole page at 2×, web fonts and CORS images included). Keep content in the document flow or in one main
scrolling element; `vt-no-print` keeps interactive chrome out of the PDF. A dark page switches to light a
second before printing, so `onTheme` redraws have time to finish.

## Compatibility & persistence

- `localStorage` is persisted **per user, per artifact** (synchronous API, works like normal).
  Good for small UI state. Use `vitrine.storage` for anything shared or larger.
- `window.storage` (Claude artifact storage API), `window.claude.complete(prompt)` and
  `await window.claude.use("sample" | "room" | "db" | "assets" | "user" | "comments" | "ui" | "dictation" | "tts" | "downloads")` are provided so pages written for Claude.ai
  work unchanged. Prefer `vitrine.*` in new pages.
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
