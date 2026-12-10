# Editorial: documents people actually read

## Structures

**Decision doc / RFC**
1. Title as the proposal ("Move CI to ephemeral runners") + status badge (Proposed / Accepted / Rejected), owner, date.
2. TL;DR: 2–4 sentences — the decision asked, why now, the cost.
3. Context: the problem with evidence (numbers, incidents). No history lessons.
4. Options: 2–4, same structure each; comparison table (cost, risk, effort, reversibility).
5. Recommendation and why the others lose.
6. Risks & mitigations, open questions, next steps with owners and dates.

**Report / review**: headline finding → 3–5 key numbers (`vt-stat-row`) → sections ordered by importance →
methodology and sources at the end.

**One-pager**: problem, proposal, impact, ask — each one short paragraph or 3 bullets. Fits one printed page.

**Status update**: overall status badge, what changed since last time, risks/blockers, next milestones (`vt-timeline`).

## Tone

- Concrete and active: "We lose 6 engineer-hours a week" beats "Significant time may be lost".
- Numbers with units, baseline and period ("p95 412 ms → 180 ms, last 30 days").
- Headings say something; paragraphs ≤ 4 sentences; bullets ≤ 7, parallel grammar.
- No hype, no filler intros ("In today's fast-paced world"), no emoji.
- Name owners and dates for every action.

## Layout in HTML

```html
<body>
  <main class="vt-page">
    <div class="vt-container vt-sidebar" style="--vt-sidebar-w: 200px">
      <nav class="vt-sticky vt-hide-mobile" aria-label="Contents">
        <ul class="vt-toc"><li><a href="#context">Context</a></li><li><a href="#options">Options</a></li></ul>
      </nav>
      <article class="vt-prose">
        <span class="vt-eyebrow">RFC-042 · Platform</span>
        <h1>Move CI to ephemeral runners</h1>
        <p>Static runners drift and cost us ~6 engineer-hours a week; disposable runners remove the toil for 35% less.</p>
        <div class="vt-doc-meta"><span class="vt-avatar vt-avatar--sm">QJ</span> Quentin J. · March 3, 2026 · <span class="vt-badge vt-badge--accent">Proposed</span></div>
        <h2 id="context">Context</h2>
        <p>…</p>
      </article>
    </div>
  </main>
</body>
```

- Long docs (> 4 sections): sticky `vt-toc`. Short docs: just `vt-container--narrow` + `vt-prose`.
- First paragraph after `h1` is styled as a lead: make it the summary.
- One callout per screen at most; tables for comparisons; `vt-timeline` for plans.
- Pull quotes (`blockquote`) only for a real quote or the core principle.
- Mermaid or SVG diagrams where a picture removes paragraphs (see `diagrams`).
- Consider a Markdown artifact when there is no custom layout (see `markdown`).
