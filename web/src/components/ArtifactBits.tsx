import { Building, Code, FileText, Globe, Image, LayoutTemplate, Lock, Atom, Files, Frame } from "lucide-react";
import type { Artifact, ArtifactKind, Visibility } from "../api";

export const VISIBILITY: Record<Visibility, { label: string; icon: typeof Lock; hint: string }> = {
  private: { label: "Private", icon: Lock, hint: "Only you and people you share with" },
  org: { label: "Organization", icon: Building, hint: "Everyone signed in to this workspace" },
  public: { label: "Public link", icon: Globe, hint: "Anyone with the link, no sign-in" },
};

export function VisibilityBadge({ v, compact }: { v: Visibility; compact?: boolean }) {
  const { label, icon: I } = VISIBILITY[v] ?? VISIBILITY.private;
  return (
    <span className={`badge ${v === "public" ? "badge-accent" : ""}`} title={label}>
      <I />
      {!compact && label}
    </span>
  );
}

const KIND: Record<ArtifactKind, { label: string; icon: typeof Code }> = {
  html: { label: "HTML", icon: Code },
  react: { label: "React", icon: Atom },
  markdown: { label: "Markdown", icon: FileText },
  svg: { label: "SVG", icon: Image },
  files: { label: "Files", icon: Files },
  canvas: { label: "Canvas", icon: Frame },
};

export function KindBadge({ kind }: { kind: ArtifactKind }) {
  const k = KIND[kind] ?? KIND.html;
  const I = k.icon;
  return (
    <span className="badge">
      <I />
      {k.label}
    </span>
  );
}

export function ArtifactIcon({ a, size = 18 }: { a: Pick<Artifact, "icon" | "kind" | "is_template">; size?: number }) {
  if (a.icon) return <span className="a-emoji" style={{ fontSize: size * 0.95 }}>{a.icon}</span>;
  const I = a.is_template ? LayoutTemplate : (KIND[a.kind] ?? KIND.html).icon;
  return <I className="a-kind-icon" width={size * 0.85} height={size * 0.85} />;
}
