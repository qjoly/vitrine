import type { ReactNode } from "react";

export function Switch({ checked, onChange, label, disabled }: { checked: boolean; onChange: (v: boolean) => void; label?: string; disabled?: boolean }) {
  return (
    <button
      type="button"
      role="switch"
      className="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={() => onChange(!checked)}
    />
  );
}

export function Segmented<T extends string>({
  value,
  onChange,
  options,
  block,
  iconOnly,
  label,
}: {
  value: T;
  onChange: (v: T) => void;
  options: { value: T; label: ReactNode; icon?: ReactNode; title?: string }[];
  block?: boolean;
  iconOnly?: boolean;
  label?: string;
}) {
  return (
    <div className={`segmented ${block ? "block" : ""} ${iconOnly ? "icon-only" : ""}`} role="group" aria-label={label}>
      {options.map((o) => (
        <button key={o.value} type="button" aria-pressed={o.value === value} onClick={() => onChange(o.value)} title={o.title} aria-label={typeof o.label === "string" ? o.label : o.title}>
          {o.icon}
          {!iconOnly && o.label}
        </button>
      ))}
    </div>
  );
}

export function Skeleton({ w, h = 14, r, style }: { w?: number | string; h?: number | string; r?: number; style?: React.CSSProperties }) {
  return <div className="skeleton" style={{ width: w ?? "100%", height: h, borderRadius: r, ...style }} />;
}

export function Spinner({ size = 16 }: { size?: number }) {
  return <span className="spinner" style={{ width: size, height: size, display: "inline-block" }} aria-label="Loading" />;
}
