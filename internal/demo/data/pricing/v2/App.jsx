import { useEffect, useMemo, useState } from "react";
import { CartesianGrid, Line, LineChart, ReferenceDot, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { Building2, Users, Zap } from "lucide-react";

// Proposal under review: seats keep their price, API requests beyond the included million are billed in tiers.
const SEAT_PRICE = 29;
const INCLUDED = 1; // million requests a month
const TIERS = [
  { from: 1, to: 10, per1k: 0.04 },
  { from: 10, to: 50, per1k: 0.025 },
  { from: 50, to: Infinity, per1k: 0.015 },
];
const ANNUAL_DISCOUNT = 0.2;
const PRESETS = [
  { name: "Northwind Group", requests: 38, seats: 120 },
  { name: "Initech Labs", requests: 6.5, seats: 35 },
  { name: "Small team", requests: 0.8, seats: 8 },
];

const eur = new Intl.NumberFormat("en", { style: "currency", currency: "EUR", maximumFractionDigits: 0 });
const millions = new Intl.NumberFormat("en", { maximumFractionDigits: 1 });
const token = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();

function apiLines(requests) {
  return TIERS.map((t) => {
    const volume = Math.max(0, Math.min(requests, t.to) - t.from);
    return { ...t, volume, cost: volume * 1000 * t.per1k };
  });
}

function bill(requests, seats, annual) {
  const seatsCost = seats * SEAT_PRICE;
  const api = apiLines(requests).reduce((s, l) => s + l.cost, 0);
  const subtotal = seatsCost + api;
  const discount = annual ? subtotal * ANNUAL_DISCOUNT : 0;
  return { seatsCost, api, discount, total: subtotal - discount, today: seatsCost - (annual ? seatsCost * ANNUAL_DISCOUNT : 0) };
}

function useTheme() {
  const [theme, setTheme] = useState(window.vitrine?.theme ?? "light");
  useEffect(() => { window.vitrine?.onTheme(setTheme); }, []);
  return theme;
}

export default function App() {
  const [requests, setRequests] = useState(PRESETS[0].requests);
  const [seats, setSeats] = useState(PRESETS[0].seats);
  const [annual, setAnnual] = useState(false);
  const theme = useTheme();
  const b = bill(requests, seats, annual);
  const change = b.today ? (b.total - b.today) / b.today : 0;
  const preset = PRESETS.find((p) => p.requests === requests && p.seats === seats);

  return (
    <main className="vt-page">
      <div className="vt-container vt-container--wide vt-stack vt-stack--lg">
        <header className="vt-stack vt-stack--sm">
          <span className="vt-eyebrow">Pricing · API plan proposal</span>
          <h1 className="vt-h1">What would a customer pay with usage-based API pricing?</h1>
          <p className="vt-lead">Seats stay at €{SEAT_PRICE}. The first {INCLUDED} million API requests each month are included; beyond that, requests are billed in three tiers.</p>
        </header>

        <section className="grid gap-6 lg:grid-cols-[minmax(0,5fr)_minmax(0,7fr)] items-start">
          <div className="vt-card vt-stack" id="inputs">
            <div className="vt-card__header">
              <div><h2 className="vt-card__title">Customer</h2><p className="vt-card__meta">Start from an account or set your own numbers</p></div>
            </div>
            <div className="vt-segmented" role="group" aria-label="Example customers">
              {PRESETS.map((p) => (
                <button key={p.name} type="button" aria-pressed={preset === p} onClick={() => { setRequests(p.requests); setSeats(p.seats); }}>{p.name}</button>
              ))}
            </div>
            <Slider id="requests" icon={<Zap />} label="API requests per month" value={requests} min={0} max={60} step={0.1}
              display={`${millions.format(requests)}M`} onChange={setRequests} />
            <Slider id="seats" icon={<Users />} label="Seats" value={seats} min={1} max={300} step={1} display={seats} onChange={setSeats} />
            <label className="vt-check">
              <input className="vt-switch" type="checkbox" checked={annual} onChange={(e) => setAnnual(e.target.checked)} />
              Billed annually <span className="vt-muted">(−{Math.round(ANNUAL_DISCOUNT * 100)}%)</span>
            </label>
          </div>

          <div className="vt-stack">
            <div className="vt-card" id="result">
              <div className="flex flex-wrap items-end justify-between gap-4">
                <div className="vt-stat">
                  <span className="vt-stat__label">Monthly bill{preset ? ` · ${preset.name}` : ""}</span>
                  <span className="vt-stat__value vt-stat__value--lg">{eur.format(b.total)}</span>
                  <span className="vt-stat__meta">
                    <span className={`vt-delta ${change > 0.001 ? "vt-delta--up" : change < -0.001 ? "vt-delta--down" : "vt-delta--flat"}`}>{Math.abs(Math.round(change * 100))}%</span>
                    vs {eur.format(b.today)} on today's seat plan
                  </span>
                </div>
                <span className="vt-badge"><Building2 size={12} /> {seats} seats · {millions.format(requests)}M requests</span>
              </div>
              <div className="vt-table-wrap vt-mt-4">
                <table className="vt-table vt-table--compact">
                  <tbody>
                    <tr><td>Seats</td><td className="vt-muted">{seats} × €{SEAT_PRICE}</td><td className="vt-num">{eur.format(b.seatsCost)}</td></tr>
                    {apiLines(requests).map((l) => (
                      <tr key={l.from}>
                        <td>{l.to === Infinity ? `API over ${l.from}M` : `API ${l.from}–${l.to}M`}</td>
                        <td className="vt-muted">{millions.format(l.volume)}M × €{l.per1k} / 1k</td>
                        <td className="vt-num">{eur.format(l.cost)}</td>
                      </tr>
                    ))}
                    {annual && <tr><td>Annual billing</td><td className="vt-muted">−{Math.round(ANNUAL_DISCOUNT * 100)}%</td><td className="vt-num">−{eur.format(b.discount)}</td></tr>}
                  </tbody>
                  <tfoot><tr><td>Total per month</td><td /><td className="vt-num">{eur.format(b.total)}</td></tr></tfoot>
                </table>
              </div>
            </div>

            <div className="vt-card" id="curve">
              <div className="vt-card__header">
                <div><h2 className="vt-card__title">Bill by API volume</h2><p className="vt-card__meta">€ per month for {seats} seats · the dot is this customer</p></div>
              </div>
              <Curve seats={seats} requests={requests} annual={annual} total={b.total} theme={theme} />
            </div>
          </div>
        </section>

        <p className="vt-text-xs vt-muted">Prices are the proposal in the pricing decision doc, not final. Fictional customers and figures.</p>
      </div>
    </main>
  );
}

function Slider({ id, icon, label, value, min, max, step, display, onChange }) {
  return (
    <div className="vt-field">
      <div className="flex items-center justify-between gap-3">
        <label className="vt-label flex items-center gap-2" htmlFor={id}><span className="text-[var(--vt-muted)] [&>svg]:size-4">{icon}</span>{label}</label>
        <span className="vt-num text-sm font-semibold">{display}</span>
      </div>
      <input id={id} className="vt-range" type="range" min={min} max={max} step={step} value={value} onChange={(e) => onChange(Number(e.target.value))} />
    </div>
  );
}

function Curve({ seats, requests, annual, total, theme }) {
  const c = useMemo(() => ({ usage: token("--vt-chart-1"), today: token("--vt-chart-8"), grid: token("--vt-chart-grid"), label: token("--vt-chart-label"),
    surface: token("--vt-surface"), border: token("--vt-border") }), [theme]);
  const rows = useMemo(() => Array.from({ length: 61 }, (_, m) => {
    const b = bill(m, seats, annual);
    return { m, usage: Math.round(b.total), today: Math.round(b.today) };
  }), [seats, annual]);
  return (
    <div className="vt-chart" key={theme}>
      <ResponsiveContainer width="100%" height="100%">
        <LineChart data={rows} margin={{ top: 8, right: 12, left: 4, bottom: 0 }}>
          <CartesianGrid stroke={c.grid} vertical={false} />
          <XAxis dataKey="m" type="number" domain={[0, 60]} ticks={[0, 10, 20, 30, 40, 50, 60]} tickFormatter={(v) => `${v}M`}
            tick={{ fill: c.label, fontSize: 12 }} axisLine={false} tickLine={false} />
          <YAxis tickFormatter={(v) => eur.format(v)} width={72} tick={{ fill: c.label, fontSize: 12 }} axisLine={false} tickLine={false} />
          <Tooltip formatter={(v, n) => [eur.format(v), n === "usage" ? "Usage-based" : "Today"]} labelFormatter={(m) => `${m}M requests`}
            contentStyle={{ background: c.surface, border: `1px solid ${c.border}`, borderRadius: 10, fontSize: 12 }} />
          <Line type="monotone" dataKey="today" stroke={c.today} strokeDasharray="4 4" strokeWidth={1.5} dot={false} isAnimationActive={false} />
          <Line type="monotone" dataKey="usage" stroke={c.usage} strokeWidth={2.5} dot={false} isAnimationActive={false} />
          <ReferenceDot x={requests} y={total} r={5} fill={c.usage} stroke={c.surface} strokeWidth={2} />
        </LineChart>
      </ResponsiveContainer>
    </div>
  );
}
