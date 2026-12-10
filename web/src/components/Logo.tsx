import { useInstance } from "../lib/instance";

export function LogoMark({ size = 26 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 32 32" aria-hidden="true" className="logo-mark">
      <rect width="32" height="32" rx="8" fill="var(--ink)" />
      <path d="M9 25V14.5a7 7 0 0 1 14 0V25Z" fill="var(--accent)" />
      <path d="M12.5 19.5l4-4M12.5 23l6.5-6.5" stroke="#fff" strokeOpacity=".75" strokeWidth="1.6" strokeLinecap="round" />
      <rect x="6.5" y="25" width="19" height="2" rx="1" fill="var(--canvas)" />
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
