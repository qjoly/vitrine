# Starter snippets

All snippets assume `<link rel="stylesheet" href="/_kit/kit.css">` in `<head>`.

## Dashboard

```html
<main class="vt-page">
  <div class="vt-container vt-container--wide vt-stack vt-stack--lg">
    <header class="vt-cluster vt-cluster--between vt-cluster--start">
      <div class="vt-stack vt-stack--sm">
        <span class="vt-eyebrow">Growth · November 2026</span>
        <h1>Signups up 18%, activation flat</h1>
        <p class="vt-lead">Paid campaigns drove the growth; onboarding is the bottleneck.</p>
      </div>
      <span class="vt-badge vt-badge--warning vt-badge--dot">Sample data</span>
    </header>
    <section class="vt-stat-row">
      <div class="vt-stat"><span class="vt-stat__label">Signups</span><span class="vt-stat__value">8,420</span>
        <span class="vt-stat__meta"><span class="vt-delta vt-delta--up">18%</span> vs October</span></div>
      <!-- 3–4 stats max -->
    </section>
    <section class="vt-grid vt-grid--3">
      <article class="vt-card vt-span-2">
        <div class="vt-card__header"><div><h2 class="vt-card__title">Signups per week</h2><p class="vt-card__meta">Last 12 weeks</p></div></div>
        <div class="vt-chart"><canvas id="c1"></canvas></div>
      </article>
      <article class="vt-card">
        <div class="vt-card__header"><h2 class="vt-card__title">Top channels</h2></div>
        <ul class="vt-bar-list"><li style="--value:100"><span>Paid search</span><b>3,120</b></li><li style="--value:61"><span>Organic</span><b>1,904</b></li></ul>
      </article>
    </section>
  </div>
</main>
```
Charts: see `guide dataviz` for the theme-aware Chart.js setup.

## Document

```html
<main class="vt-page">
  <article class="vt-container vt-container--narrow vt-prose">
    <span class="vt-eyebrow">Decision · Platform</span>
    <h1>Adopt ephemeral CI runners</h1>
    <p>Summary in two sentences: what we decide, why, what it costs.</p>
    <div class="vt-doc-meta"><span class="vt-avatar vt-avatar--sm">QJ</span> Quentin J. · Dec 3, 2026 · <span class="vt-badge vt-badge--accent">Proposed</span></div>
    <h2>Context</h2>
    <p>…</p>
    <div class="vt-callout vt-callout--warning"><p class="vt-callout__title">Risk</p><p>…</p></div>
  </article>
</main>
```

## Deck

```html
<main class="vt-deck">
  <section class="vt-slide"><span class="vt-eyebrow">Q4 review</span><h1>Fewer things, <em>done well</em>.</h1></section>
  <section class="vt-slide"><h2>One idea per slide</h2><ul><li>Short bullets</li></ul></section>
  <section class="vt-slide vt-slide--dark vt-slide--center"><h2>Questions</h2></section>
</main>
```
Keyboard navigation script: `guide slides`.

## Live shared board

```html
<form id="add" class="vt-cluster"><input class="vt-input" name="text" placeholder="Add an idea" required style="flex:1"><button class="vt-btn vt-btn--primary">Add</button></form>
<ul class="vt-list" id="items"></ul>
<script type="module">
  const me = await vitrine.user();
  const esc = (s) => s.replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  async function refresh() {
    const rows = (await vitrine.storage.list("idea:", { shared: true })).map((e) => e.value).sort((a, b) => b.at - a.at);
    items.innerHTML = rows.map((r) => `<li><span>${esc(r.text)}</span><span class="vt-spacer"></span><span class="vt-text-xs vt-muted">${esc(r.by)}</span></li>`).join("")
      || '<li class="vt-muted">No ideas yet.</li>';
  }
  add.addEventListener("submit", async (e) => {
    e.preventDefault();
    const text = new FormData(add).get("text");
    await vitrine.storage.set(`idea:${crypto.randomUUID()}`, { text, by: me?.name ?? "Guest", at: Date.now() }, { shared: true });
    add.reset(); refresh();
  });
  vitrine.storage.subscribe(refresh);
  refresh();
</script>
```

## Form collecting answers

```html
<form id="f" class="vt-card vt-stack">
  <div class="vt-field"><label class="vt-label" for="q1">What slowed you down this week?</label><textarea class="vt-textarea" id="q1" name="q1" required></textarea></div>
  <button class="vt-btn vt-btn--primary" style="align-self:flex-end">Send</button>
</form>
<script type="module">
  const me = await vitrine.user();
  f.addEventListener("submit", async (e) => {
    e.preventDefault();
    await vitrine.storage.set(`response:${me?.id ?? crypto.randomUUID()}`, { ...Object.fromEntries(new FormData(f)), at: new Date().toISOString() }, { shared: true });
    f.outerHTML = '<div class="vt-callout vt-callout--tip"><p class="vt-callout__title">Thanks</p><p>Your answer is saved.</p></div>';
  });
</script>
```
Read the answers later with `data_list {id, scope: "shared", prefix: "response:"}`.
