import type { ReactNode } from "react";

// Small illustrated showcase used by empty states.
export function ShowcaseArt() {
  return (
    <svg className="empty-art" viewBox="0 0 120 92" fill="none" aria-hidden="true">
      <rect x="10" y="10" width="100" height="70" rx="10" fill="var(--surface)" stroke="var(--border-strong)" />
      <path d="M10 22h100" stroke="var(--border)" />
      <circle cx="18" cy="16" r="2" fill="var(--border-strong)" />
      <circle cx="25" cy="16" r="2" fill="var(--border-strong)" />
      <circle cx="32" cy="16" r="2" fill="var(--border-strong)" />
      <rect x="20" y="31" width="38" height="5" rx="2.5" fill="var(--surface-3)" />
      <rect x="20" y="41" width="56" height="4" rx="2" fill="var(--surface-2)" />
      <rect x="20" y="49" width="48" height="4" rx="2" fill="var(--surface-2)" />
      <rect x="20" y="60" width="16" height="12" rx="3" fill="var(--accent-soft)" />
      <rect x="40" y="56" width="16" height="16" rx="3" fill="var(--accent)" opacity=".75" />
      <rect x="60" y="52" width="16" height="20" rx="3" fill="var(--accent-soft)" />
      <circle cx="92" cy="58" r="11" fill="var(--canvas)" stroke="var(--border-strong)" />
      <path d="M88 58.5l3 3 5.5-6" stroke="var(--accent)" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

export function EmptyState({ title, children, actions, art = <ShowcaseArt /> }: { title: ReactNode; children?: ReactNode; actions?: ReactNode; art?: ReactNode }) {
  return (
    <div className="empty">
      {art}
      <h3>{title}</h3>
      {children && <p>{children}</p>}
      {actions && <div className="row">{actions}</div>}
    </div>
  );
}
