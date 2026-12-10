# React artifacts

Publish `App.jsx` (or `App.tsx`, `index.jsx`, `main.tsx`) **without** an `index.html`.
Vitrine compiles it (esbuild), renders the **default export** full page, and loads `kit.css` and
Tailwind (v4 browser build) for you. Don't call `createRoot` yourself.

```jsx
// App.jsx
import { useEffect, useState } from "react";
import { LineChart, Line, XAxis, YAxis, Tooltip, ResponsiveContainer } from "recharts";
import { Check } from "lucide-react";

export default function App() {
  const [done, setDone] = useState(false);
  return (
    <main className="vt-page">
      <div className="vt-container vt-stack vt-stack--lg">
        <h1 className="vt-h1">Onboarding is 3 days faster</h1>
        <button className="vt-btn vt-btn--primary" onClick={() => setDone(true)}>
          <Check /> Mark reviewed
        </button>
      </div>
    </main>
  );
}
```

## Imports

- Bare imports load from esm.sh automatically: `react`, `react-dom`, `recharts`, `lucide-react`,
  `framer-motion`, `d3`, `date-fns`, `zod`, `papaparse`, `marked`… One React instance is shared.
  Pin a major version when it matters: `import { motion } from "framer-motion@11"`.
- Relative imports between your files work: `import Chart from "./Chart.jsx"`, `import data from "./data.json"` is **not**
  supported — export data from a module (`data.js`) or `fetch("data.json")`.
- No Node APIs, no `process.env`, no server components, no CSS imports. Put custom CSS in a
  `<style>` element rendered by `App`, using kit tokens.

## Styling

- Prefer kit classes for components: `vt-card`, `vt-btn`, `vt-badge`, `vt-table`, `vt-stat`, `vt-input`…
- Tailwind for layout and small adjustments: `flex`, `grid`, `gap-4`, `md:grid-cols-3`, `p-6`, `truncate`.
- Colors through tokens so dark mode and branding work: `text-[var(--vt-muted)]`,
  `bg-[var(--vt-surface)]`, `border-[var(--vt-border)]`. Avoid `bg-white`, `text-gray-500`, `bg-blue-600`.
- Tailwind's reset is active: bare `h1`/`h2`, lists and links lose their kit look. Use classes:
  `vt-h1`, `vt-h2`, `vt-h3`, `vt-title`, `vt-display`, `vt-eyebrow`, `vt-lead`, `vt-prose` for long text.
- Fonts are already wired: Tailwind `font-sans` = Inter, `font-serif` = Instrument Serif, `font-mono` = JetBrains Mono.

## State that persists

```jsx
// Per-user persisted state (survives reloads), shared with { shared: true }.
function useStored(key, initial, opts) {
  const [value, setValue] = useState(initial);
  const [ready, setReady] = useState(false);
  useEffect(() => {
    window.vitrine?.storage.get(key, opts).then((v) => { if (v != null) setValue(v); setReady(true); });
  }, [key]);
  const update = (next) => {
    setValue((prev) => {
      const v = typeof next === "function" ? next(prev) : next;
      window.vitrine?.storage.set(key, v, opts).catch(console.error);
      return v;
    });
  };
  return [value, update, ready];
}
```
For live shared data, subscribe in an effect: `useEffect(() => vitrine.storage.subscribe(reload), [])`
(`subscribe` returns the unsubscribe function).

## Charts in React

Recharts + kit colors (re-read on theme change):
```jsx
const token = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const [theme, setTheme] = useState(window.vitrine?.theme);
useEffect(() => { window.vitrine?.onTheme(setTheme); }, []);
// <Line stroke={token("--vt-chart-1")} strokeWidth={2} dot={false} />
// <CartesianGrid stroke={token("--vt-chart-grid")} vertical={false} />
// <XAxis tick={{ fill: token("--vt-chart-label"), fontSize: 12 }} axisLine={false} tickLine={false} />
```
Wrap `ResponsiveContainer` in a sized parent (`<div className="vt-chart">`).

## When to choose React

Interactive tools with real state (trackers, calculators, editors, multi-step forms). For a static
report or a dashboard with a few charts, plain `index.html` is lighter and faster.
