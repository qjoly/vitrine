# Dataviz: charts that read well

## Pick the form from the question

| Question | Chart |
|---|---|
| How did X change over time? | line (≤ 5 series), area only for one cumulative series |
| Which is biggest? ranking | horizontal bar, sorted descending (`vt-bar-list` for ≤ 10 items, no lib) |
| Parts of a whole | stacked bar or a single 100% bar; pie/donut only with ≤ 4 slices |
| Distribution | histogram, box plot, dot strip |
| Relationship | scatter (label the outliers) |
| One number vs target | `vt-stat` + `vt-progress` or a bullet bar — not a gauge |
| Many small trends | small multiples (grid of tiny lines, shared scale) |

If a table answers faster (exact values, < 20 rows), use a `vt-table`.

## Rules

- Title = the takeaway ("Churn fell for 3 straight months"), subtitle = metric, unit, period, source.
- Highlight what matters: the key series in `--vt-accent` or `--vt-chart-1`, the rest in `--vt-chart-8`
  or `--vt-border-strong`. Categorical palette `--vt-chart-1..8` in order; never more than 8 colors.
- Sequential data (heatmaps, choropleths) → `--vt-seq-1..7`; deviations around a midpoint → `--vt-div-1..7`.
- Label directly at line ends instead of a legend when ≤ 4 series. Otherwise `vt-legend` above the chart.
- Light gridlines (`--vt-chart-grid`), horizontal only; no chart borders; axis labels in `--vt-chart-label`, 12px.
- Start bar axes at zero. Don't use dual y-axes. No 3D, no shadows, no gradients on bars.
- Format ticks and tooltips with `Intl.NumberFormat` (compact: 1.2M; currency; percent). Same precision everywhere.
- Annotate events (launch, incident) with a thin vertical rule + short label.
- Always give charts a fixed-height container (`<div class="vt-chart">`) so they don't jump or collapse.
- Mark illustrative numbers "Sample data".

## Chart.js with kit tokens (theme-aware)

```html
<div class="vt-card">
  <div class="vt-card__header"><div><h3 class="vt-card__title">Weekly active users</h3><p class="vt-card__meta">Last 12 weeks · thousands</p></div></div>
  <div class="vt-chart"><canvas id="wau" aria-label="Weekly active users, last 12 weeks" role="img"></canvas></div>
</div>
<script src="https://cdn.jsdelivr.net/npm/chart.js@4.4.6/dist/chart.umd.min.js"></script>
<script>
  const css = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
  const fmt = new Intl.NumberFormat("en", { notation: "compact" });
  let chart;
  function draw() {
    chart?.destroy();
    Chart.defaults.font.family = css("--vt-font-sans");
    Chart.defaults.font.size = 12;
    Chart.defaults.color = css("--vt-chart-label");
    chart = new Chart(document.getElementById("wau"), {
      type: "line",
      data: {
        labels: ["W1","W2","W3","W4","W5","W6","W7","W8","W9","W10","W11","W12"],
        datasets: [
          { label: "This year", data: [12,13,13,14,15,15,16,17,17,18,19,21], borderColor: css("--vt-chart-1"), backgroundColor: css("--vt-chart-1"), borderWidth: 2, pointRadius: 0, tension: 0.3 },
          { label: "Last year", data: [10,10,11,11,11,12,12,12,13,13,13,14], borderColor: css("--vt-chart-8"), borderDash: [4, 4], borderWidth: 1.5, pointRadius: 0, tension: 0.3 },
        ],
      },
      options: {
        responsive: true, maintainAspectRatio: false,
        interaction: { mode: "index", intersect: false },
        plugins: { legend: { align: "end", labels: { boxWidth: 8, boxHeight: 8, useBorderRadius: true, borderRadius: 2 } } },
        scales: {
          x: { grid: { display: false }, border: { display: false } },
          y: { beginAtZero: true, grid: { color: css("--vt-chart-grid") }, border: { display: false }, ticks: { callback: (v) => fmt.format(v) } },
        },
      },
    });
  }
  draw();
  window.vitrine?.onTheme(() => requestAnimationFrame(draw));
</script>
```

Bars: `borderRadius: 4`, `maxBarThickness: 28`, `categoryPercentage: 0.7`. Doughnut: `cutout: "70%"`, center label in HTML.

## Other libraries

- Recharts (React): see `react`. Same token approach.
- D3 (`https://esm.sh/d3@7`): for custom or dense visuals. Use `currentColor` + CSS classes with tokens.
- Mermaid `xychart-beta` / `pie` are fine inside Markdown documents for simple charts.
- Tiny inline sparklines: an `<svg viewBox="0 0 100 24">` with one `polyline`, `stroke="currentColor"`, inside a `vt-muted` span.
