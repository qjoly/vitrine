import { useId } from "react";
import { useInstance } from "../lib/instance";

export function LogoMark({ size = 26 }: { size?: number }) {
  // Gradient ids must be unique per mark and valid inside url(#…).
  const id = "lm" + useId().replace(/[^a-zA-Z0-9_-]/g, "");
  return (
    <svg width={size} height={size} viewBox="0 0 64 64" aria-hidden="true" className="logo-mark">
      <defs>
        <linearGradient id={`${id}t`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#2b2825" />
          <stop offset="1" stopColor="#151412" />
        </linearGradient>
        <linearGradient id={`${id}a`} x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" style={{ stopColor: "color-mix(in oklab, var(--accent) 55%, #ffd27a)" }} />
          <stop offset="1" style={{ stopColor: "var(--accent)" }} />
        </linearGradient>
      </defs>
      <rect width="64" height="64" rx="15" fill={`url(#${id}t)`} />
      <rect x=".75" y=".75" width="62.5" height="62.5" rx="14.25" fill="none" stroke="#fff" strokeOpacity=".08" strokeWidth="1.5" />
      <path d="M43.5 15.5 32 48.5" stroke="#fbfaf8" strokeOpacity=".92" strokeWidth="10.5" strokeLinecap="round" />
      <path d="M20.5 15.5 32 48.5" stroke={`url(#${id}a)`} strokeOpacity=".94" strokeWidth="10.5" strokeLinecap="round" />
    </svg>
  );
}

export function Logo({ size = 26, showName = true }: { size?: number; showName?: boolean }) {
  const { instance } = useInstance();
  return (
    <span className="logo">
      {instance.logo_url ? (
        <img src={instance.logo_url} alt="" width={size} height={size} style={{ borderRadius: 7, objectFit: "contain" }} />
      ) : (
        <LogoMark size={size} />
      )}
      {showName && <span className="logo-name">{instance.name || "Vitrine"}</span>}
    </span>
  );
}
