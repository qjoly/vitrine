import { useEffect, useMemo, useState } from "react";
import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { Check, Plus, RotateCcw, Target, Trash2 } from "lucide-react";

// Sample OKRs, replaced by the user's own data after the first edit.
const SAMPLE = [
  {
    id: "o1",
    title: "Make onboarding effortless",
    confidence: "on-track",
    krs: [
      { id: "k1", title: "Time to first value", current: 3, start: 7, target: 2, unit: "days" },
      { id: "k2", title: "Activation rate", current: 54, start: 41, target: 60, unit: "%" },
    ],
  },
  {
    id: "o2",
    title: "Earn trust with reliability",
    confidence: "at-risk",
    krs: [
      { id: "k3", title: "p95 API latency", current: 240, start: 412, target: 180, unit: "ms" },
      { id: "k4", title: "Incidents with customer impact", current: 3, start: 7, target: 1, unit: "" },
      { id: "k5", title: "Availability", current: 99.93, start: 99.8, target: 99.95, unit: "%" },
    ],
  },
];
const SAMPLE_CHECKINS = [
  { date: "2026-10-05", progress: 18 },
  { date: "2026-10-19", progress: 31 },
  { date: "2026-11-02", progress: 44 },
  { date: "2026-11-16", progress: 52 },
];

const CONFIDENCE = {
  "on-track": { label: "On track", badge: "vt-badge--success" },
  "at-risk": { label: "At risk", badge: "vt-badge--warning" },
  "off-track": { label: "Off track", badge: "vt-badge--danger" },
};

const vt = typeof window !== "undefined" ? window.vitrine : undefined;
const css = (name) => getComputedStyle(document.documentElement).getPropertyValue(name).trim();
const uid = () => Math.random().toString(36).slice(2, 10);

// Progress works for both "increase" and "decrease" key results.
function krProgress(kr) {
  const span = kr.target - kr.start;
  if (span === 0) return 100;
  return Math.round(Math.max(0, Math.min(1, (kr.current - kr.start) / span)) * 100);
}
const objectiveProgress = (o) => (o.krs.length ? Math.round(o.krs.reduce((s, k) => s + krProgress(k), 0) / o.krs.length) : 0);

// Per-user persisted state through vitrine.storage (falls back to memory outside Vitrine).
function useStored(key, initial) {
  const [value, setValue] = useState(initial);
  const [ready, setReady] = useState(!vt);
  useEffect(() => {
    if (!vt) return;
    vt.storage.get(key).then((v) => { if (v != null) setValue(v); }).finally(() => setReady(true));
  }, [key]);
  const update = (next) =>
    setValue((prev) => {
      const v = typeof next === "function" ? next(prev) : next;
      vt?.storage.set(key, v).catch(console.error);
      return v;
    });
  return [value, update, ready];
}

function useTheme() {
  const [theme, setTheme] = useState(vt?.theme ?? "light");
  useEffect(() => { vt?.onTheme(setTheme); }, []);
  return theme;
}

export default function App() {
  const [okrs, setOkrs, ready] = useStored("okrs", SAMPLE);
  const [checkins, setCheckins] = useStored("checkins", SAMPLE_CHECKINS);
  const [toast, setToast] = useState("");
  const theme = useTheme();

  const overall = useMemo(() => (okrs.length ? Math.round(okrs.reduce((s, o) => s + objectiveProgress(o), 0) / okrs.length) : 0), [okrs]);
  const counts = useMemo(() => okrs.reduce((acc, o) => ({ ...acc, [o.confidence]: (acc[o.confidence] ?? 0) + 1 }), {}), [okrs]);
  const last = checkins[checkins.length - 1];

  const notify = (text) => { setToast(text); setTimeout(() => setToast(""), 2400); };
  const patchObjective = (id, patch) => setOkrs((list) => list.map((o) => (o.id === id ? { ...o, ...patch } : o)));
  const patchKr = (oid, kid, patch) =>
    setOkrs((list) => list.map((o) => (o.id === oid ? { ...o, krs: o.krs.map((k) => (k.id === kid ? { ...k, ...patch } : k)) } : o)));

  const checkIn = () => {
    const date = new Date().toISOString().slice(0, 10);
    setCheckins((list) => [...list.filter((c) => c.date !== date), { date, progress: overall }]);
    notify(`Checked in at ${overall}%`);
  };

  if (!ready) {
    return (
      <main className="vt-page"><div className="vt-container vt-stack vt-stack--lg">
        <span className="vt-skeleton" style={{ height: 56, width: "50%" }} />
        <span className="vt-skeleton" style={{ height: 120 }} />
        <span className="vt-skeleton" style={{ height: 280 }} />
      </div></main>
    );
  }

  return (
    <main className="vt-page">
      <div className="vt-container vt-stack vt-stack--lg">
        <header className="flex flex-wrap items-end justify-between gap-6">
          <div className="vt-stack vt-stack--sm">
            <span className="vt-eyebrow">My OKRs · Q4 2026</span>
            <h1 className="vt-h1">{overall}% of the way there</h1>
            <p className="vt-lead">Update each key result once a week, then check in to record your progress.</p>
          </div>
          <div className="vt-cluster">
            <button className="vt-btn vt-btn--ghost" onClick={() => { setOkrs(SAMPLE); setCheckins(SAMPLE_CHECKINS); notify("Sample data restored"); }}>
              <RotateCcw /> Reset
            </button>
            <button className="vt-btn vt-btn--primary" onClick={checkIn}><Check /> Check in</button>
          </div>
        </header>

        <section className="vt-stat-row">
          <Stat label="Overall progress" value={`${overall}`} unit="%" />
          <Stat label="On track" value={counts["on-track"] ?? 0} unit={`/ ${okrs.length}`} />
          <Stat label="At risk or off track" value={(counts["at-risk"] ?? 0) + (counts["off-track"] ?? 0)} unit={`/ ${okrs.length}`} />
          <Stat label="Last check-in" value={last ? new Date(last.date).toLocaleDateString("en", { month: "short", day: "numeric" }) : "—"} />
        </section>

        <section className="grid gap-5 lg:grid-cols-3 items-start">
          <div className="vt-stack lg:col-span-2">
            {okrs.map((o) => (
              <Objective key={o.id} objective={o} onPatch={(p) => patchObjective(o.id, p)} onPatchKr={(kid, p) => patchKr(o.id, kid, p)}
                onAddKr={() => patchObjective(o.id, { krs: [...o.krs, { id: uid(), title: "New key result", current: 0, start: 0, target: 100, unit: "%" }] })}
                onRemoveKr={(kid) => patchObjective(o.id, { krs: o.krs.filter((k) => k.id !== kid) })}
                onRemove={() => setOkrs((list) => list.filter((x) => x.id !== o.id))} />
            ))}
            <button className="vt-btn vt-btn--soft self-start"
              onClick={() => setOkrs((list) => [...list, { id: uid(), title: "New objective", confidence: "on-track", krs: [] }])}>
              <Plus /> Add objective
            </button>
          </div>

          <aside className="vt-card lg:sticky lg:top-6">
            <div className="vt-card__header">
              <div><h2 className="vt-card__title">Progress over time</h2><p className="vt-card__meta">Average key result completion at each check-in</p></div>
            </div>
            <ProgressChart data={checkins} theme={theme} />
          </aside>
        </section>
      </div>
      {toast && <div className="vt-toast-region"><div className="vt-toast vt-toast--success">{toast}</div></div>}
    </main>
  );
}

function Stat({ label, value, unit }) {
  return (
    <div className="vt-stat">
      <span className="vt-stat__label">{label}</span>
      <span className="vt-stat__value">{value}{unit && <small>{unit}</small>}</span>
    </div>
  );
}

function Objective({ objective: o, onPatch, onPatchKr, onAddKr, onRemoveKr, onRemove }) {
  const progress = objectiveProgress(o);
  return (
    <article className="vt-card">
      <div className="vt-card__header">
        <div className="flex items-center gap-3 min-w-0 flex-1">
          <span className="vt-avatar" style={{ borderRadius: 10 }}><Target size={16} /></span>
          <input className="vt-title w-full min-w-0 bg-transparent outline-none rounded-md px-1 -mx-1 focus:bg-[var(--vt-surface-2)]"
            value={o.title} onChange={(e) => onPatch({ title: e.target.value })} aria-label="Objective title" />
        </div>
        <select className="vt-select" style={{ width: "auto", minHeight: 30, fontSize: 12 }} value={o.confidence}
          onChange={(e) => onPatch({ confidence: e.target.value })} aria-label="Confidence">
          {Object.entries(CONFIDENCE).map(([k, v]) => <option key={k} value={k}>{v.label}</option>)}
        </select>
      </div>

      <div className="flex items-center gap-3 mb-5">
        <div className="vt-progress flex-1" style={{ "--value": progress }}><span /></div>
        <span className="vt-num text-sm font-semibold w-10 text-right">{progress}%</span>
        <span className={`vt-badge ${CONFIDENCE[o.confidence].badge} vt-badge--dot`}>{CONFIDENCE[o.confidence].label}</span>
      </div>

      <ul className="vt-list">
        {o.krs.map((k) => (
          <li key={k.id} className="flex-wrap">
            <input className="flex-1 min-w-[180px] bg-transparent outline-none text-sm text-[var(--vt-ink)]" value={k.title}
              onChange={(e) => onPatchKr(k.id, { title: e.target.value })} aria-label="Key result title" />
            <div className="flex items-center gap-2 text-xs text-[var(--vt-muted)]">
              <NumberField value={k.current} onChange={(v) => onPatchKr(k.id, { current: v })} label="Current" />
              <span>→</span>
              <NumberField value={k.target} onChange={(v) => onPatchKr(k.id, { target: v })} label="Target" />
              <span className="w-6">{k.unit}</span>
            </div>
            <div className="vt-progress vt-progress--sm w-20" style={{ "--value": krProgress(k) }}><span /></div>
            <button className="vt-btn vt-btn--ghost vt-btn--icon vt-btn--sm" aria-label="Remove key result" onClick={() => onRemoveKr(k.id)}><Trash2 /></button>
          </li>
        ))}
        {o.krs.length === 0 && <li className="text-sm text-[var(--vt-muted)]">No key results yet.</li>}
      </ul>

      <div className="vt-card__footer">
        <button className="vt-btn vt-btn--sm" onClick={onAddKr}><Plus /> Key result</button>
        <span className="vt-spacer" />
        <button className="vt-btn vt-btn--ghost vt-btn--sm" onClick={onRemove}>Delete objective</button>
      </div>
    </article>
  );
}

function NumberField({ value, onChange, label }) {
  return (
    <input type="number" step="any" className="vt-input vt-num text-right" style={{ width: 76, minHeight: 30, padding: "4px 8px", fontSize: 12 }}
      value={value} aria-label={label} onChange={(e) => onChange(e.target.value === "" ? 0 : Number(e.target.value))} />
  );
}

function ProgressChart({ data, theme }) {
  // Colors come from kit tokens; `theme` in the key forces a re-read on theme change.
  const c = useMemo(() => ({ line: css("--vt-chart-1"), grid: css("--vt-chart-grid"), label: css("--vt-chart-label"), surface: css("--vt-surface"), border: css("--vt-border") }), [theme]);
  const rows = data.map((d) => ({ ...d, label: new Date(d.date).toLocaleDateString("en", { month: "short", day: "numeric" }) }));
  if (rows.length < 2) {
    return <div className="vt-empty"><p className="vt-empty__title">Not enough check-ins</p><p>Check in twice to see a trend.</p></div>;
  }
  return (
    <div className="vt-chart" key={theme}>
      <ResponsiveContainer width="100%" height="100%">
        <AreaChart data={rows} margin={{ top: 8, right: 8, left: -16, bottom: 0 }}>
          <defs>
            <linearGradient id="fill" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor={c.line} stopOpacity={0.18} />
              <stop offset="100%" stopColor={c.line} stopOpacity={0} />
            </linearGradient>
          </defs>
          <CartesianGrid stroke={c.grid} vertical={false} />
          <XAxis dataKey="label" tick={{ fill: c.label, fontSize: 12 }} axisLine={false} tickLine={false} />
          <YAxis domain={[0, 100]} tick={{ fill: c.label, fontSize: 12 }} axisLine={false} tickLine={false} tickFormatter={(v) => `${v}%`} />
          <Tooltip formatter={(v) => [`${v}%`, "Progress"]} contentStyle={{ background: c.surface, border: `1px solid ${c.border}`, borderRadius: 10, fontSize: 12 }} />
          <Area type="monotone" dataKey="progress" stroke={c.line} strokeWidth={2} fill="url(#fill)" dot={{ r: 3, fill: c.line }} isAnimationActive={false} />
        </AreaChart>
      </ResponsiveContainer>
    </div>
  );
}
