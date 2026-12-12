# Slides

```html
<body>
  <main class="vt-deck" id="deck">
    <section class="vt-slide">
      <span class="vt-eyebrow">Platform · Q3 review</span>
      <h1>Fewer things, <em>done well</em>.</h1>
      <p class="vt-slide__footer">Quentin J. · October 2026</p>
    </section>
    <section class="vt-slide">
      <h2>Three numbers that matter</h2>
      <div class="vt-grid vt-grid--3">
        <div class="vt-stat"><span class="vt-stat__value">−56%</span><span class="vt-stat__label">p95 latency</span></div>
        …
      </div>
    </section>
    <section class="vt-slide vt-slide--dark vt-slide--center"><h2>Questions</h2></section>
  </main>
  <script>
    const deck = document.getElementById("deck");
    const slides = [...deck.querySelectorAll(".vt-slide")];
    const current = () => slides.findIndex((s) => Math.abs(s.getBoundingClientRect().top) < innerHeight / 2);
    const go = (i) => slides[Math.max(0, Math.min(slides.length - 1, i))]?.scrollIntoView({ behavior: "smooth" });
    addEventListener("keydown", (e) => {
      if (["ArrowDown", "ArrowRight", "PageDown", " "].includes(e.key)) { e.preventDefault(); go(current() + 1); }
      if (["ArrowUp", "ArrowLeft", "PageUp"].includes(e.key)) { e.preventDefault(); go(current() - 1); }
      if (e.key === "Home") go(0);
      if (e.key === "End") go(slides.length - 1);
    });
  </script>
</body>
```

- Each `vt-slide` fills the viewport, snaps on scroll, numbers itself, and prints as one 16:9 page
  (the viewer's "Download as PDF…" gives a clean deck; "Download as PNG" stacks every slide).
- Variants: `vt-slide--center` (title, section break), `--dark` (contrast moment), `--accent` (one per deck max).
- One idea per slide; the slide title states the takeaway. ≤ 5 bullets, ≤ 8 words each.
- Big numbers with `vt-stat__value` (scales on slides); charts in `vt-chart vt-chart--lg`.
- Type scales with the slide width (container units): don't set pixel font sizes.
- Rhythm: title → agenda (optional) → 1 slide per point → summary/ask → questions.
